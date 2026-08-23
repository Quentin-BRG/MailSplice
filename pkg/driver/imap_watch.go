package driver

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	imapclient "github.com/emersion/go-imap/client"
)

const imapIdleRestartInterval = 2 * time.Minute

// Watch monitors mailbox using IMAP IDLE, reconnecting automatically on error.
func (d *imapDriver) Watch(ctx context.Context, mailbox string) (<-chan WatchEvent, error) {
	ch := make(chan WatchEvent, 32)
	go func() {
		defer close(ch)
		backoff := 5 * time.Second
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			if err := d.idleOnce(ctx, mailbox, ch); err != nil {
				select {
				case ch <- WatchEvent{Err: fmt.Errorf("watch: %w", err)}:
				case <-ctx.Done():
					return
				}
				select {
				case <-time.After(backoff):
					if backoff < 5*time.Minute {
						backoff *= 2
					}
				case <-ctx.Done():
					return
				}
				continue
			}
			backoff = 5 * time.Second
		}
	}()
	return ch, nil
}

// idleOnce opens one IMAP IDLE session and handles incoming updates until ctx
// is cancelled or the connection drops.
func (d *imapDriver) idleOnce(ctx context.Context, mailbox string, ch chan<- WatchEvent) error {
	sess, err := d.connectFunc()
	if err != nil {
		return err
	}
	defer closeIMAPSession(sess)
	stopCancellation := terminateIMAPSessionOnCancel(ctx, sess)
	defer stopCancellation()

	// We need the real timeout-aware client session for IDLE.
	realSession, ok := sess.(*imapClientSession)
	if !ok {
		// In test contexts the session may be a fake; treat as unsupported.
		<-ctx.Done()
		return nil
	}
	realClient := realSession.Client
	defer func() { _ = realSession.setActivityTimeout(d.activityTimeout) }()

	mbox, err := realClient.Select(mailbox, true)
	if err != nil {
		return err
	}
	knownCount := mbox.Messages

	// Set up the updates channel before entering IDLE.
	updates := make(chan imapclient.Update, 32)
	realClient.Updates = updates

	startIdle := func() (chan struct{}, chan error, error) {
		// IDLE is intentionally longer than ordinary commands, but still bounded.
		// Restarting it periodically both keeps the session alive and guarantees
		// that a half-closed connection cannot wait forever.
		if err := realSession.setActivityTimeout(imapIdleRestartInterval + d.activityTimeout); err != nil {
			return nil, nil, err
		}
		stop := make(chan struct{})
		idleErr := make(chan error, 1)
		go func() {
			idleErr <- realClient.Idle(stop, &imapclient.IdleOptions{
				LogoutTimeout: imapIdleRestartInterval,
			})
		}()
		return stop, idleErr, nil
	}

	stop, idleErr, err := startIdle()
	if err != nil {
		return err
	}
	var stopOnce sync.Once
	doStop := func() { stopOnce.Do(func() { close(stop) }) }

	defer doStop()

	for {
		select {
		case <-ctx.Done():
			doStop()
			_ = realClient.Terminate()
			<-idleErr
			return nil

		case err := <-idleErr:
			return err

		case update, ok := <-updates:
			if !ok {
				return nil
			}
			mu, ok := update.(*imapclient.MailboxUpdate)
			if !ok || mu.Mailbox == nil || mu.Mailbox.Messages <= knownCount {
				continue
			}

			// New messages arrived — exit IDLE to fetch their IDs.
			doStop()
			if err := <-idleErr; err != nil {
				return err
			}
			if err := realSession.setActivityTimeout(d.activityTimeout); err != nil {
				return err
			}

			from := knownCount + 1
			newCount := mu.Mailbox.Messages
			knownCount = newCount

			seqset := new(imap.SeqSet)
			seqset.AddRange(from, newCount)
			msgs := make(chan *imap.Message, int(newCount-from+1))
			fetchDone := make(chan error, 1)
			go func() {
				fetchDone <- realClient.Fetch(seqset, []imap.FetchItem{imap.FetchEnvelope}, msgs)
			}()

			var newIDs []string
			for msg := range msgs {
				if msg == nil {
					continue
				}
				if msg.Envelope != nil && msg.Envelope.MessageId != "" {
					newIDs = append(newIDs, msg.Envelope.MessageId)
				} else {
					newIDs = append(newIDs, fmt.Sprintf("%d", msg.SeqNum))
				}
			}
			if err := <-fetchDone; err != nil {
				return err
			}

			if len(newIDs) > 0 {
				select {
				case ch <- WatchEvent{NewIDs: newIDs}:
				case <-ctx.Done():
					return nil
				}
			}

			// Re-enter IDLE.
			stop, idleErr, err = startIdle()
			if err != nil {
				return err
			}
			stopOnce = sync.Once{}
		}
	}
}

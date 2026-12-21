package driver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/commands"
)

type draftSession interface {
	imapSession
	List(string, string, chan *imap.MailboxInfo) error
	Append(string, []string, time.Time, imap.Literal) error
	UidSearch(*imap.SearchCriteria) ([]uint32, error)
	Support(string) (bool, error)
	expungeDraft(*imap.SeqSet) error
}

type draftExpunge struct{ ids *imap.SeqSet }

func (e draftExpunge) Command() *imap.Command {
	return &imap.Command{Name: "EXPUNGE", Arguments: []interface{}{e.ids}}
}

func (s *imapClientSession) expungeDraft(ids *imap.SeqSet) error {
	status, err := s.Execute(&commands.Uid{Cmd: draftExpunge{ids}}, nil)
	if err != nil {
		return err
	}
	return status.Err()
}

var _ draftSession = (*imapClientSession)(nil)

func draftsFolder(client draftSession, configured string) (string, error) {
	if strings.TrimSpace(configured) != "" {
		if strings.ContainsAny(configured, "\x00\r\n") || strings.EqualFold(configured, "INBOX") {
			return "", errors.New("invalid drafts_mailbox")
		}
		return configured, nil
	}
	boxes := make(chan *imap.MailboxInfo)
	done := make(chan error, 1)
	go func() { done <- client.List("", "*", boxes) }()
	var special, conventional []string
	for box := range boxes {
		if box == nil || box.Name == "" || strings.EqualFold(box.Name, "INBOX") || strings.ContainsAny(box.Name, "\r\n\x00") {
			continue
		}
		has := func(attr string) bool {
			return slices.ContainsFunc(box.Attributes, func(a string) bool { return strings.EqualFold(a, attr) })
		}
		if has(imap.NoSelectAttr) || has(imap.TrashAttr) || has(imap.SentAttr) || has(imap.JunkAttr) {
			continue
		}
		if has(imap.DraftsAttr) {
			special = append(special, box.Name)
			continue
		}
		switch strings.ToLower(box.Name) {
		case "drafts", "brouillons", "inbox.drafts", "inbox.brouillons", "inbox/drafts", "inbox/brouillons":
			conventional = append(conventional, box.Name)
		}
	}
	if err := <-done; err != nil {
		return "", err
	}
	if len(special) == 1 {
		return special[0], nil
	}
	if len(special) == 0 && len(conventional) == 1 {
		return conventional[0], nil
	}
	return "", errors.New("cannot identify one drafts folder; configure drafts_mailbox")
}

func (d *imapDriver) withDraftFolder(ctx context.Context, configured string, fn func(draftSession, string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	session, err := d.connectFunc()
	if err != nil {
		return err
	}
	defer closeIMAPSession(session)
	defer terminateIMAPSessionOnCancel(ctx, session)()
	client, ok := session.(draftSession)
	if !ok {
		return errors.New("IMAP session lacks draft support")
	}
	folder, err := draftsFolder(client, configured)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(client, folder)
}

func (d *imapDriver) SaveDraft(ctx context.Context, configured string, raw []byte) (string, error) {
	var saved string
	err := d.withDraftFolder(ctx, configured, func(client draftSession, folder string) error {
		if err := client.Append(folder, []string{imap.DraftFlag, imap.SeenFlag}, time.Time{}, bytes.NewReader(raw)); err != nil {
			return err
		}
		saved = folder
		return nil
	})
	return saved, err
}

func (d *imapDriver) SendDraft(ctx context.Context, configured string, receipt schema.DraftReceipt) (bool, error) {
	removed := false
	err := d.withDraftFolder(ctx, configured, func(client draftSession, folder string) error {
		if folder != receipt.Mailbox {
			return errors.New("drafts folder changed")
		}
		status, err := client.Select(folder, false)
		if err != nil {
			return err
		}
		criteria := imap.NewSearchCriteria()
		criteria.Header.Add("Message-Id", receipt.MessageID)
		criteria.WithFlags = []string{imap.DraftFlag}
		criteria.WithoutFlags = []string{imap.DeletedFlag}
		ids, err := client.UidSearch(criteria)
		if err != nil {
			return err
		}
		if len(ids) != 1 || ids[0] == 0 {
			return errors.New("draft missing or ambiguous")
		}
		raw, err := fetchMessageBody(ctx, client, true, ids[0], receipt.MessageID)
		if err != nil {
			return err
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil || parsed.Header.Get("Message-ID") != receipt.MessageID || fmt.Sprintf("%x", sha256.Sum256(raw)) != receipt.SHA256 {
			return errors.New("stored draft changed")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.SendRaw(ctx, raw); err != nil {
			return err
		}
		// SMTP accepted the message. Never turn cleanup failure into a retryable send error.
		if status == nil || status.ReadOnly {
			return nil
		}
		if supported, err := client.Support("UIDPLUS"); err != nil || !supported {
			return nil
		}
		set := new(imap.SeqSet)
		set.AddNum(ids[0])
		if err := client.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []interface{}{imap.DeletedFlag}, nil); err == nil {
			removed = client.expungeDraft(set) == nil
		}
		return nil
	})
	return removed, err
}

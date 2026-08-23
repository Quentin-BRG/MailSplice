package driver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/pkg/driver/drivertest"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/emersion/go-imap"
)

func TestNewIMAPDriverUsesBoundedNetworkTimeouts(t *testing.T) {
	raw, err := newIMAPDriver(config.AccountConfig{
		Driver:   "imap",
		Host:     "imap.example.com",
		Port:     993,
		Username: "user@example.com",
		Password: "secret",
		TLS:      true,
	})
	if err != nil {
		t.Fatalf("new IMAP driver: %v", err)
	}

	drv := raw.(*imapDriver)
	if drv.dialTimeout != defaultIMAPDialTimeout {
		t.Fatalf("expected dial timeout %s, got %s", defaultIMAPDialTimeout, drv.dialTimeout)
	}
	if drv.activityTimeout != defaultIMAPActivityTimeout {
		t.Fatalf("expected activity timeout %s, got %s", defaultIMAPActivityTimeout, drv.activityTimeout)
	}
}

func TestIMAPDriverConnectClosesTransportWhenGreetingTimesOut(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	transportClosed := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			transportClosed <- acceptErr
			return
		}
		defer conn.Close()
		buffer := make([]byte, 1)
		_, readErr := conn.Read(buffer)
		transportClosed <- readErr
	}()

	address := listener.Addr().(*net.TCPAddr)
	drv := &imapDriver{
		host:            address.IP.String(),
		port:            address.Port,
		username:        "user@example.com",
		password:        "secret",
		mailbox:         "INBOX",
		authMethod:      "password",
		dialTimeout:     500 * time.Millisecond,
		activityTimeout: 100 * time.Millisecond,
	}

	if _, err := drv.connect(); err == nil {
		t.Fatal("expected the silent greeting to time out")
	}

	select {
	case err := <-transportClosed:
		if err == nil {
			t.Fatal("expected the server-side read to observe the closed transport")
		}
	case <-time.After(time.Second):
		t.Fatal("transport remained open after the greeting timeout")
	}
}

func TestCloseIMAPSessionTerminatesAfterLogoutFailure(t *testing.T) {
	session := &fakeIMAPSession{logoutErr: errors.New("connection already closed")}
	closeIMAPSession(session)
	if session.logoutCount != 1 {
		t.Fatalf("expected one graceful logout attempt, got %d", session.logoutCount)
	}
	if session.terminateCount != 1 {
		t.Fatalf("expected transport termination after logout, got %d", session.terminateCount)
	}
}

func TestIMAPDriverCancellationTerminatesBlockedFetch(t *testing.T) {
	session := &blockingIMAPSession{
		fakeIMAPSession: &fakeIMAPSession{},
		started:         make(chan struct{}),
		terminated:      make(chan struct{}),
	}
	drv := newTestIMAPDriver(session)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := drv.FetchRaw(ctx, "1")
		result <- err
	}()

	select {
	case <-session.started:
	case <-time.After(time.Second):
		t.Fatal("blocked FETCH did not start")
	}
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not terminate the blocked FETCH")
	}
}

func TestIMAPDriverFetchRawTimesOutWhenServerStopsResponding(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	stopServer := make(chan struct{})
	fetchStarted := make(chan struct{})
	serverErr := make(chan error, 1)
	t.Cleanup(func() {
		close(stopServer)
		_ = listener.Close()
	})
	go func() {
		serverErr <- serveTestIMAP(listener, fetchStarted, func(_ net.Conn, _ string) (bool, error) {
			<-stopServer
			return false, nil
		})
	}()

	address := listener.Addr().(*net.TCPAddr)
	drv := &imapDriver{
		host:            address.IP.String(),
		port:            address.Port,
		username:        "user@example.com",
		password:        "secret",
		mailbox:         "INBOX",
		authMethod:      "password",
		dialTimeout:     500 * time.Millisecond,
		activityTimeout: 100 * time.Millisecond,
	}
	drv.connectFunc = drv.connect

	started := time.Now()
	_, err = drv.FetchRaw(context.Background(), "message@example.com")
	elapsed := time.Since(started)
	if err == nil {
		t.Fatal("expected a stalled FETCH command to time out")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("stalled FETCH exceeded its bounded timeout: %s", elapsed)
	}

	select {
	case <-fetchStarted:
	case err := <-serverErr:
		t.Fatalf("server stopped before FETCH: %v", err)
	default:
		t.Fatal("client never reached the deliberately stalled FETCH command")
	}
}

func TestIMAPDriverFetchRawAllowsContinuousProgressPastActivityTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	fetchStarted := make(chan struct{})
	serverErr := make(chan error, 1)
	t.Cleanup(func() { _ = listener.Close() })
	rawMessage := []byte("From: sender@example.com\r\nMessage-ID: <message@example.com>\r\nSubject: slow message\r\n\r\nbody")
	go func() {
		serverErr <- serveTestIMAP(listener, fetchStarted, func(conn net.Conn, tag string) (bool, error) {
			if _, err := fmt.Fprintf(conn, "* 1 FETCH (BODY[] {%d}\r\n", len(rawMessage)); err != nil {
				return false, err
			}
			time.Sleep(40 * time.Millisecond)

			chunkSize := (len(rawMessage) + 3) / 4
			for start := 0; start < len(rawMessage); start += chunkSize {
				end := start + chunkSize
				if end > len(rawMessage) {
					end = len(rawMessage)
				}
				if _, err := conn.Write(rawMessage[start:end]); err != nil {
					return false, err
				}
				time.Sleep(40 * time.Millisecond)
			}
			_, err := fmt.Fprintf(conn, ")\r\n%s OK FETCH completed\r\n", tag)
			return true, err
		})
	}()

	address := listener.Addr().(*net.TCPAddr)
	drv := &imapDriver{
		host:            address.IP.String(),
		port:            address.Port,
		username:        "user@example.com",
		password:        "secret",
		mailbox:         "INBOX",
		authMethod:      "password",
		dialTimeout:     500 * time.Millisecond,
		activityTimeout: 120 * time.Millisecond,
	}
	drv.connectFunc = drv.connect

	started := time.Now()
	raw, err := drv.FetchRaw(context.Background(), "message@example.com")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("continuous FETCH progress should succeed: %v", err)
	}
	if !bytes.Equal(raw, rawMessage) {
		t.Fatalf("unexpected slow FETCH body: %q", raw)
	}
	if elapsed <= drv.activityTimeout {
		t.Fatalf("test did not exceed activity timeout: elapsed=%s timeout=%s", elapsed, drv.activityTimeout)
	}

	select {
	case <-fetchStarted:
	case err := <-serverErr:
		t.Fatalf("server stopped before FETCH: %v", err)
	default:
		t.Fatal("client never reached the fragmented FETCH command")
	}
}

type testIMAPFetchHandler func(net.Conn, string) (bool, error)

func serveTestIMAP(listener net.Listener, fetchStarted chan<- struct{}, handleFetch testIMAPFetchHandler) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := fmt.Fprint(conn, "* OK MailSplice timeout test ready\r\n"); err != nil {
		return err
	}

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		tag := fields[0]
		command := strings.ToUpper(fields[1])
		switch command {
		case "CAPABILITY":
			_, err = fmt.Fprintf(conn, "* CAPABILITY IMAP4rev1\r\n%s OK CAPABILITY completed\r\n", tag)
		case "LOGIN":
			_, err = fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "EXAMINE", "SELECT":
			_, err = fmt.Fprintf(conn, "* FLAGS (\\Seen)\r\n* 1 EXISTS\r\n* 0 RECENT\r\n%s OK [READ-ONLY] mailbox selected\r\n", tag)
		case "SEARCH":
			_, err = fmt.Fprintf(conn, "* SEARCH 1\r\n%s OK SEARCH completed\r\n", tag)
		case "FETCH":
			close(fetchStarted)
			var keepServing bool
			keepServing, err = handleFetch(conn, tag)
			if !keepServing || err != nil {
				return err
			}
		case "LOGOUT":
			_, err = fmt.Fprintf(conn, "* BYE logging out\r\n%s OK LOGOUT completed\r\n", tag)
		default:
			_, err = fmt.Fprintf(conn, "%s BAD unsupported test command\r\n", tag)
		}
		if err != nil {
			return err
		}
	}
	return scanner.Err()
}

func TestResolveFetchTargetUID(t *testing.T) {
	target, err := resolveFetchTarget("imap:uid:42")
	if err != nil {
		t.Fatalf("expected uid target to resolve: %v", err)
	}

	if target.kind != fetchTargetUID {
		t.Fatalf("expected uid target kind")
	}
	if target.value != 42 {
		t.Fatalf("expected uid value 42, got %d", target.value)
	}
}

func TestResolveFetchTargetUIDAlias(t *testing.T) {
	target, err := resolveFetchTarget("uid:42")
	if err != nil {
		t.Fatalf("expected uid alias target to resolve: %v", err)
	}

	if target.kind != fetchTargetUID || target.value != 42 {
		t.Fatalf("expected uid alias to resolve to uid=42")
	}
}

func TestResolveFetchTargetSequenceNumber(t *testing.T) {
	target, err := resolveFetchTarget("42")
	if err != nil {
		t.Fatalf("expected numeric target to resolve: %v", err)
	}

	if target.kind != fetchTargetSequence {
		t.Fatalf("expected sequence target kind")
	}
	if target.value != 42 {
		t.Fatalf("expected sequence value 42, got %d", target.value)
	}
}

func TestResolveFetchTargetMessageID(t *testing.T) {
	target, err := resolveFetchTarget("abc@example.com")
	if err != nil {
		t.Fatalf("expected message-id target to resolve: %v", err)
	}

	if target.kind != fetchTargetMessageID {
		t.Fatalf("expected message-id target kind")
	}
	if target.headerValue != "<abc@example.com>" {
		t.Fatalf("expected normalized message-id, got %q", target.headerValue)
	}
}

func TestIMAPDriverFetchRawSearchesMessageIDAndReturnsBody(t *testing.T) {
	session := &fakeIMAPSession{
		searchResults: []uint32{7},
		raw:           []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: Hello\r\n\r\nBody"),
	}
	drv := newTestIMAPDriver(session)

	raw, err := drv.FetchRaw(context.Background(), "hello@example.com")
	if err != nil {
		t.Fatalf("expected fetch raw to succeed: %v", err)
	}

	if session.selectedMailbox != "INBOX" || !session.selectReadOnly {
		t.Fatalf("expected FetchRaw to select INBOX in readonly mode")
	}
	if session.searchCriteria == nil {
		t.Fatalf("expected message-id search to run")
	}
	if got := session.searchCriteria.Header.Get("Message-Id"); got != "<hello@example.com>" {
		t.Fatalf("expected Message-Id search header, got %q", got)
	}
	if session.fetchSeqSet == nil || !session.fetchSeqSet.Contains(7) {
		t.Fatalf("expected fetch to use searched sequence number")
	}
	if len(session.fetchItems) != 1 || session.fetchItems[0] != imap.FetchItem("BODY.PEEK[]") {
		t.Fatalf("expected BODY.PEEK[] fetch, got %v", session.fetchItems)
	}
	if !bytes.Equal(raw, session.raw) {
		t.Fatalf("expected exact raw bytes to be returned")
	}
}

func TestIMAPDriverFetchRawUsesUIDFetchForExplicitUID(t *testing.T) {
	session := &fakeIMAPSession{
		raw: []byte("raw message"),
	}
	drv := newTestIMAPDriver(session)

	raw, err := drv.FetchRaw(context.Background(), "uid:42")
	if err != nil {
		t.Fatalf("expected uid fetch raw to succeed: %v", err)
	}

	if session.uidFetchSeqSet == nil || !session.uidFetchSeqSet.Contains(42) {
		t.Fatalf("expected uid fetch for explicit uid target")
	}
	if session.searchCriteria != nil {
		t.Fatalf("expected explicit uid fetch not to run header search")
	}
	if !bytes.Equal(raw, session.raw) {
		t.Fatalf("expected exact raw bytes from uid fetch")
	}
}

func TestIMAPDriverFetchRawUsesSequenceFetchForNumericID(t *testing.T) {
	session := &fakeIMAPSession{
		raw: []byte("raw message"),
	}
	drv := newTestIMAPDriver(session)

	raw, err := drv.FetchRaw(context.Background(), "42")
	if err != nil {
		t.Fatalf("expected sequence fetch raw to succeed: %v", err)
	}

	if session.fetchSeqSet == nil || !session.fetchSeqSet.Contains(42) {
		t.Fatalf("expected sequence fetch for numeric target")
	}
	if session.searchCriteria != nil || session.uidFetchSeqSet != nil {
		t.Fatalf("expected numeric target to skip search and uid fetch")
	}
	if !bytes.Equal(raw, session.raw) {
		t.Fatalf("expected exact raw bytes from sequence fetch")
	}
}

func TestIMAPDriverFetchRawReturnsNotFoundForMissingSearchResult(t *testing.T) {
	session := &fakeIMAPSession{}
	drv := newTestIMAPDriver(session)

	_, err := drv.FetchRaw(context.Background(), "missing@example.com")
	if err == nil {
		t.Fatalf("expected missing search result to fail")
	}
	if !strings.Contains(err.Error(), "missing@example.com") {
		t.Fatalf("expected missing id in error, got %v", err)
	}
}

func TestIMAPDriverFetchRawFailsWhenFetchReturnsNoBody(t *testing.T) {
	session := &fakeIMAPSession{
		searchResults: []uint32{7},
		skipMessage:   true,
	}
	drv := newTestIMAPDriver(session)

	_, err := drv.FetchRaw(context.Background(), "empty@example.com")
	if err == nil {
		t.Fatalf("expected empty fetch response to fail")
	}
	if !strings.Contains(err.Error(), "empty@example.com") {
		t.Fatalf("expected requested id in error, got %v", err)
	}
}

func TestIMAPDriverListUsesSessionFetch(t *testing.T) {
	session := &fakeIMAPSession{
		mailboxStatus: &imap.MailboxStatus{Name: "INBOX", Messages: 3},
		messages: []*imap.Message{
			{
				SeqNum: 3,
				Envelope: &imap.Envelope{
					Subject:   "Hello",
					MessageId: "<id-1@example.com>",
					Date:      time.Date(2026, 3, 26, 12, 0, 0, 0, time.UTC),
					From: []*imap.Address{
						{
							PersonalName: "Example Sender",
							MailboxName:  "sender",
							HostName:     "example.com",
						},
					},
				},
			},
		},
	}
	drv := newTestIMAPDriver(session)

	items, err := drv.List(context.Background(), schema.SearchQuery{})
	if err != nil {
		t.Fatalf("expected list to succeed: %v", err)
	}

	if session.selectedMailbox != "INBOX" || !session.selectReadOnly {
		t.Fatalf("expected list to select INBOX in readonly mode")
	}
	if session.fetchSeqSet == nil || !session.fetchSeqSet.Contains(3) {
		t.Fatalf("expected list fetch to target latest message")
	}
	if len(items) != 1 || items[0].ID != "<id-1@example.com>" || items[0].Subject != "Hello" {
		t.Fatalf("expected list to use fetched envelope metadata, got %+v", items)
	}
	if items[0].From != "Example Sender <sender@example.com>" {
		t.Fatalf("expected list to include sender summary, got %+v", items[0])
	}
	if items[0].Date != "2026-03-26T12:00:00Z" {
		t.Fatalf("expected list to include normalized date, got %+v", items[0])
	}
}

func TestIMAPDriverListTreatsZeroLimitAsUnbounded(t *testing.T) {
	messages := make([]*imap.Message, 0, 11)
	for i := 1; i <= 11; i++ {
		messages = append(messages, &imap.Message{
			SeqNum: uint32(i),
			Envelope: &imap.Envelope{
				Subject:   "Message",
				MessageId: "<message-" + string(rune('a'+i-1)) + "@example.com>",
			},
		})
	}
	session := &fakeIMAPSession{
		mailboxStatus: &imap.MailboxStatus{Name: "INBOX", Messages: 11},
		messages:      messages,
	}
	drv := newTestIMAPDriver(session)

	items, err := drv.List(context.Background(), schema.SearchQuery{Limit: 0})
	if err != nil {
		t.Fatalf("expected zero-limit list to succeed: %v", err)
	}

	if session.fetchSeqSet == nil || !session.fetchSeqSet.Contains(1) || !session.fetchSeqSet.Contains(11) {
		t.Fatalf("expected zero-limit list to fetch the full mailbox range, got %+v", session.fetchSeqSet)
	}
	if len(items) != 11 {
		t.Fatalf("expected zero-limit list to return every fetched message, got %d", len(items))
	}
}

func TestIMAPDriverListTreatsNegativeLimitAsBoundedWindow(t *testing.T) {
	messages := make([]*imap.Message, 0, 11)
	for i := 1; i <= 11; i++ {
		messages = append(messages, &imap.Message{
			SeqNum: uint32(i),
			Envelope: &imap.Envelope{
				Subject:   "Message",
				MessageId: "<message-" + string(rune('a'+i-1)) + "@example.com>",
			},
		})
	}
	session := &fakeIMAPSession{
		mailboxStatus: &imap.MailboxStatus{Name: "INBOX", Messages: 11},
		messages:      messages,
	}
	drv := newTestIMAPDriver(session)

	items, err := drv.List(context.Background(), schema.SearchQuery{Limit: -1})
	if err != nil {
		t.Fatalf("expected negative-limit list to succeed with bounded fallback: %v", err)
	}

	if session.fetchSeqSet == nil || session.fetchSeqSet.Contains(1) || !session.fetchSeqSet.Contains(2) || !session.fetchSeqSet.Contains(11) {
		t.Fatalf("expected negative-limit list to use bounded fallback window, got %+v", session.fetchSeqSet)
	}
	if len(items) != 11 {
		t.Fatalf("expected fake fetch stream to stay intact, got %d", len(items))
	}
}

func TestIMAPDriverContractSuite(t *testing.T) {
	restore := smtpSendFunc
	t.Cleanup(func() {
		smtpSendFunc = restore
	})

	drivertest.RunContractSuite(t, drivertest.Harness{
		NewDriver: func(t *testing.T) drivertest.Driver {
			t.Helper()

			section, err := imap.ParseBodySectionName("BODY[]")
			if err != nil {
				t.Fatalf("expected body section to parse: %v", err)
			}

			session := &fakeIMAPSession{
				mailboxStatus: &imap.MailboxStatus{Name: "INBOX", Messages: 1},
				searchResults: []uint32{1},
				messages: []*imap.Message{
					{
						SeqNum: 1,
						Envelope: &imap.Envelope{
							Subject:   "Contract message",
							MessageId: "<contract-1@example.com>",
							Date:      time.Date(2026, 3, 26, 12, 0, 0, 0, time.UTC),
							From: []*imap.Address{
								{
									PersonalName: "Contract Sender",
									MailboxName:  "sender",
									HostName:     "example.com",
								},
							},
						},
						Body: map[*imap.BodySectionName]imap.Literal{
							section: bytes.NewReader([]byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: Contract message\r\n\r\nBody")),
						},
					},
				},
			}

			drv := newTestIMAPDriver(session)
			drv.smtp = smtpConfig{
				host:     "smtp.example.com",
				port:     587,
				username: "user@example.com",
				password: "secret",
			}
			smtpSendFunc = func(cfg smtpConfig, from string, to []string, raw []byte) error {
				return nil
			}
			return drv
		},
		NewMissingDriver: func(t *testing.T) drivertest.Driver {
			t.Helper()
			session := &fakeIMAPSession{}
			return newTestIMAPDriver(session)
		},
		ListQuery:      schema.SearchQuery{Limit: 1},
		MissingFetchID: "missing@example.com",
		NotFoundError:  ErrMessageNotFound,
		SendRaw:        []byte("From: support@example.com\r\nTo: user@example.com\r\nSubject: Contract send\r\n\r\nHello"),
		AssertList: func(t *testing.T, got []schema.MessageMetaSummary) {
			t.Helper()
			if len(got) != 1 {
				t.Fatalf("expected one listed message, got %d", len(got))
			}
			if got[0].ID != "<contract-1@example.com>" {
				t.Fatalf("expected message-id backed list id, got %+v", got[0])
			}
		},
		AssertFetchRaw: func(t *testing.T, listed schema.MessageMetaSummary, raw []byte) {
			t.Helper()
			if !bytes.Contains(raw, []byte("Subject: Contract message")) {
				t.Fatalf("expected fetched raw message content, got %q", raw)
			}
		},
	})
}

func newTestIMAPDriver(session imapSession) *imapDriver {
	account := config.AccountConfig{
		Name:     "work",
		Driver:   "imap",
		Host:     "imap.example.com",
		Port:     993,
		Username: "user@example.com",
		Password: "secret",
		TLS:      true,
		Mailbox:  "INBOX",
	}

	drv, err := newIMAPDriver(account)
	if err != nil {
		panic(err)
	}

	imapDrv := drv.(*imapDriver)
	imapDrv.connectFunc = func() (imapSession, error) {
		return session, nil
	}
	return imapDrv
}

type fakeIMAPSession struct {
	selectedMailbox string
	selectReadOnly  bool
	searchCriteria  *imap.SearchCriteria
	fetchSeqSet     *imap.SeqSet
	uidFetchSeqSet  *imap.SeqSet
	fetchItems      []imap.FetchItem
	uidFetchItems   []imap.FetchItem
	searchResults   []uint32
	raw             []byte
	skipMessage     bool
	mailboxStatus   *imap.MailboxStatus
	messages        []*imap.Message
	logoutErr       error
	logoutCount     int
	terminateCount  int
}

func (f *fakeIMAPSession) Select(name string, readOnly bool) (*imap.MailboxStatus, error) {
	f.selectedMailbox = name
	f.selectReadOnly = readOnly
	if f.mailboxStatus != nil {
		return f.mailboxStatus, nil
	}
	return &imap.MailboxStatus{Name: name}, nil
}

func (f *fakeIMAPSession) Search(criteria *imap.SearchCriteria) ([]uint32, error) {
	f.searchCriteria = criteria
	return append([]uint32(nil), f.searchResults...), nil
}

func (f *fakeIMAPSession) Fetch(seqset *imap.SeqSet, items []imap.FetchItem, ch chan *imap.Message) error {
	f.fetchSeqSet = seqset
	f.fetchItems = append([]imap.FetchItem(nil), items...)
	return f.sendMessage(ch, 0)
}

func (f *fakeIMAPSession) UidFetch(seqset *imap.SeqSet, items []imap.FetchItem, ch chan *imap.Message) error {
	f.uidFetchSeqSet = seqset
	f.uidFetchItems = append([]imap.FetchItem(nil), items...)
	return f.sendMessage(ch, 42)
}

func (f *fakeIMAPSession) Logout() error {
	f.logoutCount++
	return f.logoutErr
}

func (f *fakeIMAPSession) Terminate() error {
	f.terminateCount++
	return nil
}

func (f *fakeIMAPSession) UidStore(_ *imap.SeqSet, _ imap.StoreItem, _ interface{}, _ chan *imap.Message) error {
	return nil
}

func (f *fakeIMAPSession) UidCopy(_ *imap.SeqSet, _ string) error {
	return nil
}

func (f *fakeIMAPSession) Expunge(_ chan uint32) error {
	return nil
}

func (f *fakeIMAPSession) sendMessage(ch chan *imap.Message, uid uint32) error {
	defer close(ch)

	if len(f.messages) > 0 {
		for _, msg := range f.messages {
			ch <- msg
		}
		return nil
	}
	if f.skipMessage {
		return nil
	}

	section, err := imap.ParseBodySectionName("BODY[]")
	if err != nil {
		return err
	}

	ch <- &imap.Message{
		Uid: uid,
		Body: map[*imap.BodySectionName]imap.Literal{
			section: bytes.NewReader(f.raw),
		},
	}
	return nil
}

type blockingIMAPSession struct {
	*fakeIMAPSession
	started    chan struct{}
	terminated chan struct{}
	once       sync.Once
}

func (s *blockingIMAPSession) Fetch(_ *imap.SeqSet, _ []imap.FetchItem, messages chan *imap.Message) error {
	close(s.started)
	<-s.terminated
	close(messages)
	return context.Canceled
}

func (s *blockingIMAPSession) Terminate() error {
	s.once.Do(func() { close(s.terminated) })
	return s.fakeIMAPSession.Terminate()
}

package driver

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-imap/server"
)

const sampleDraft = "From: author@example.org\r\nTo: to@example.org\r\nBcc: hidden@example.org\r\nMessage-ID: <test@example.org>\r\nSubject: Hello\r\n\r\nBonjour\r\n"

func testReceipt() schema.DraftReceipt {
	return schema.DraftReceipt{Mailbox: "Brouillons", MessageID: "<test@example.org>", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(sampleDraft)))}
}

// Exercise the real IMAP wire format, including LIST, flags, UID SEARCH and BODY.PEEK.
func TestDraftRoundTrip(t *testing.T) {
	backend := memory.New()
	user, err := backend.Login(nil, "username", "password")
	if err != nil {
		t.Fatal(err)
	}
	if err := user.CreateMailbox("Brouillons"); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(backend)
	srv.AllowInsecureAuth = true
	go srv.Serve(listener)
	t.Cleanup(func() { srv.Close() })
	d := newTestIMAPDriver(nil)
	d.connectFunc = func() (imapSession, error) {
		c, err := client.Dial(listener.Addr().String())
		if err != nil {
			return nil, err
		}
		if err := c.Login("username", "password"); err != nil {
			c.Terminate()
			return nil, err
		}
		return &imapClientSession{Client: c}, nil
	}
	d.smtp = smtpConfig{host: "smtp.example.org", port: 587, username: "test", password: "test"}
	old := smtpSendFunc
	t.Cleanup(func() { smtpSendFunc = old })
	sends := 0
	smtpSendFunc = func(_ smtpConfig, from string, to []string, raw []byte) error {
		sends++
		if from != "author@example.org" || !slices.Equal(to, []string{"to@example.org", "hidden@example.org"}) || strings.Contains(string(raw), "Bcc:") || !strings.Contains(string(raw), "Bonjour") {
			t.Fatalf("bad SMTP submission: %s %v", raw, to)
		}
		return nil
	}
	name, err := d.SaveDraft(context.Background(), "", []byte(sampleDraft))
	if err != nil || name != "Brouillons" || sends != 0 {
		t.Fatalf("save: %s, %v, sends %d", name, err, sends)
	}
	changed := testReceipt()
	changed.SHA256 = strings.Repeat("0", 64)
	if _, err := d.SendDraft(context.Background(), "", changed); err == nil || sends != 0 {
		t.Fatal("changed draft was sent")
	}
	removed, err := d.SendDraft(context.Background(), "", testReceipt())
	if err != nil || sends != 1 || removed {
		t.Fatalf("send on IMAP without UIDPLUS: %v, sent=%d removed=%t", err, sends, removed)
	}
}

type draftFixture struct {
	*fakeIMAPSession
}

func (s *draftFixture) List(_, _ string, boxes chan *imap.MailboxInfo) error {
	defer close(boxes)
	for _, m := range s.messages {
		boxes <- &imap.MailboxInfo{Name: fmt.Sprintf("folder-%d", m.Uid), Attributes: m.Flags}
	}
	return nil
}
func (s *draftFixture) UidSearch(criteria *imap.SearchCriteria) ([]uint32, error) {
	return s.Search(criteria)
}
func (s *draftFixture) Support(capability string) (bool, error) { return capability == "UIDPLUS", nil }
func (s *draftFixture) expungeDraft(set *imap.SeqSet) error     { s.fetchSeqSet = set; return nil }
func (s *draftFixture) Append(string, []string, time.Time, imap.Literal) error {
	panic("unexpected append")
}

func TestDraftFolderAndTargetedCleanup(t *testing.T) {
	s := &draftFixture{fakeIMAPSession: &fakeIMAPSession{}}
	for n := 0; n < 3; n++ {
		name, err := draftsFolder(s, "")
		if n == 1 && (err != nil || name != "folder-1") || n != 1 && err == nil {
			t.Fatalf("folder selection %d, %s, %v", n, name, err)
		}
		s.messages = append(s.messages, &imap.Message{Uid: uint32(n + 1), Flags: []string{imap.DraftsAttr}})
	}
	s.messages = nil
	s.raw = []byte(sampleDraft)
	d := newTestIMAPDriver(s)
	d.smtp = smtpConfig{host: "smtp.example.org", port: 587, username: "test", password: "test"}
	old := smtpSendFunc
	t.Cleanup(func() { smtpSendFunc = old })
	smtpSendFunc = func(smtpConfig, string, []string, []byte) error { return fmt.Errorf("SMTP unavailable") }
	s.searchResults = []uint32{42}
	send := func() (bool, error) { return d.SendDraft(context.Background(), "Brouillons", testReceipt()) }
	if removed, err := send(); err == nil || removed || s.fetchSeqSet != nil {
		t.Fatal("removed after SMTP failure")
	}
	smtpSendFunc = func(smtpConfig, string, []string, []byte) error { return nil }
	if removed, err := send(); err != nil || !removed || s.fetchSeqSet.String() != "42" {
		t.Fatalf("cleanup: %v %v", removed, err)
	}
	for _, matches := range [][]uint32{nil, {42, 43}} {
		s.searchResults = matches
		if _, err := send(); err == nil {
			t.Fatal("expected unique draft")
		}
	}
}

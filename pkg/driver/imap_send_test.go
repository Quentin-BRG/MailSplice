package driver

import (
	"context"
	"net/smtp"
	"strings"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
)

func TestIMAPDriverSendRawUsesSMTPSettings(t *testing.T) {
	restore := smtpSendFunc
	t.Cleanup(func() {
		smtpSendFunc = restore
	})

	account := config.AccountConfig{
		Name:         "work",
		Driver:       "imap",
		Host:         "imap.example.com",
		Port:         993,
		Username:     "imap-user@example.com",
		Password:     "imap-secret",
		TLS:          true,
		Mailbox:      "INBOX",
		SMTPHost:     "smtp.example.com",
		SMTPPort:     587,
		SMTPUsername: "smtp-user@example.com",
		SMTPPassword: "smtp-secret",
		SMTPTLS:      true,
	}

	drv, err := newIMAPDriver(account)
	if err != nil {
		t.Fatalf("expected imap driver to build: %v", err)
	}

	var called bool
	smtpSendFunc = func(cfg smtpConfig, from string, to []string, raw []byte) error {
		called = true
		if cfg.host != "smtp.example.com" || cfg.port != 587 {
			t.Fatalf("expected smtp settings from config")
		}
		if from != "support@nono.im" {
			t.Fatalf("expected from address from message")
		}
		if len(to) != 1 || to[0] != "user@example.com" {
			t.Fatalf("expected recipient extracted from message")
		}
		if string(raw) != "From: support@nono.im\r\nTo: user@example.com\r\nSubject: Hello\r\n\r\nBody" {
			t.Fatalf("unexpected SMTP message: %q", raw)
		}
		return nil
	}

	raw := []byte("From: support@nono.im\r\nTo: user@example.com\r\nSubject: Hello\r\n\r\nBody")
	if err := drv.SendRaw(context.Background(), raw); err != nil {
		t.Fatalf("expected send raw to succeed: %v", err)
	}
	if !called {
		t.Fatalf("expected smtp sender to be called")
	}
}

func TestIMAPDriverSendRawKeepsBccInEnvelopeOnly(t *testing.T) {
	restore := smtpSendFunc
	t.Cleanup(func() { smtpSendFunc = restore })

	drv, err := newIMAPDriver(config.AccountConfig{
		Name: "work", Driver: "imap", Host: "imap.example.com", Port: 993,
		Username: "sender@example.com", Password: "secret", TLS: true,
		SMTPHost: "smtp.example.com", SMTPPort: 587, SMTPTLS: true,
	})
	if err != nil {
		t.Fatalf("build driver: %v", err)
	}

	smtpSendFunc = func(_ smtpConfig, _ string, recipients []string, raw []byte) error {
		if len(recipients) != 4 || recipients[2] != "blind@example.com" || recipients[3] != "folded@example.com" {
			t.Fatalf("expected Bcc recipient in SMTP envelope, got %#v", recipients)
		}
		message := string(raw)
		if strings.Contains(strings.ToLower(message), "\nbcc:") || strings.HasPrefix(strings.ToLower(message), "bcc:") {
			t.Fatalf("Bcc header leaked into SMTP message: %q", message)
		}
		if !strings.Contains(message, "Subject: Privacy\r\n\r\nBody") {
			t.Fatalf("message content was not preserved: %q", message)
		}
		return nil
	}

	raw := []byte("From: sender@example.com\r\nTo: first@example.com\r\nCc: second@example.com\r\nBcc: blind@example.com\r\n\t, folded@example.com\r\nSubject: Privacy\r\n\r\nBody")
	if err := drv.SendRaw(context.Background(), raw); err != nil {
		t.Fatalf("send raw: %v", err)
	}
}

func TestSendSMTPRoutesTLSModes(t *testing.T) {
	restoreImplicit := smtpSendImplicitTLSFunc
	restoreSTARTTLS := smtpSendSTARTTLSFunc
	restorePlain := smtpSendPlainFunc
	t.Cleanup(func() {
		smtpSendImplicitTLSFunc = restoreImplicit
		smtpSendSTARTTLSFunc = restoreSTARTTLS
		smtpSendPlainFunc = restorePlain
	})

	called := ""
	smtpSendImplicitTLSFunc = func(string, string, smtp.Auth, string, []string, []byte) error { called = "implicit"; return nil }
	smtpSendSTARTTLSFunc = func(string, string, smtp.Auth, string, []string, []byte) error { called = "starttls"; return nil }
	smtpSendPlainFunc = func(string, smtp.Auth, string, []string, []byte) error { called = "plain"; return nil }

	base := smtpConfig{host: "smtp.example.com", username: "sender@example.com", password: "secret", useTLS: true}
	base.port = 587
	if err := sendSMTP(base, "sender@example.com", []string{"user@example.com"}, []byte("message")); err != nil || called != "starttls" {
		t.Fatalf("port 587 with TLS must use STARTTLS, called=%q err=%v", called, err)
	}
	base.port = 465
	if err := sendSMTP(base, "sender@example.com", []string{"user@example.com"}, []byte("message")); err != nil || called != "implicit" {
		t.Fatalf("port 465 with TLS must use implicit TLS, called=%q err=%v", called, err)
	}
	base.port = 25
	base.useTLS = false
	if err := sendSMTP(base, "sender@example.com", []string{"user@example.com"}, []byte("message")); err != nil || called != "plain" {
		t.Fatalf("TLS disabled must use plain SMTP, called=%q err=%v", called, err)
	}
}

func TestIMAPDriverSendRawFailsWithoutSMTPSettings(t *testing.T) {
	account := config.AccountConfig{
		Name:     "work",
		Driver:   "imap",
		Host:     "imap.example.com",
		Port:     993,
		Username: "imap-user@example.com",
		Password: "imap-secret",
		TLS:      true,
	}

	drv, err := newIMAPDriver(account)
	if err != nil {
		t.Fatalf("expected imap driver to build: %v", err)
	}

	raw := []byte("From: support@nono.im\r\nTo: user@example.com\r\nSubject: Hello\r\n\r\nBody")
	if err := drv.SendRaw(context.Background(), raw); err == nil {
		t.Fatalf("expected send raw to fail without smtp settings")
	}
}

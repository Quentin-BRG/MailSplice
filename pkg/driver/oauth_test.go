package driver

import (
	"errors"
	"net/smtp"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
)

func TestNewIMAPDriverRejectsInsecureOAuthTokenURL(t *testing.T) {
	_, err := newIMAPDriver(config.AccountConfig{
		Name: "oauth", Driver: "imap", Host: "imap.example.com", Port: 993,
		Username: "user@example.com", TLS: true, AuthMethod: "oauth2",
		OAuthClientID: "client", OAuthRefreshToken: "refresh",
		OAuthTokenURL: "http://oauth.example.com/token",
	})
	if err == nil || !errors.Is(err, ErrDriverConfigInvalid) {
		t.Fatalf("expected insecure token URL to be rejected, got %v", err)
	}
}

func TestNewIMAPDriverRejectsAuthenticationWithoutTransportTLS(t *testing.T) {
	base := config.AccountConfig{
		Name: "oauth", Driver: "imap", Host: "imap.example.com", Port: 143,
		Username: "user@example.com", AuthMethod: "oauth2",
		OAuthClientID: "client", OAuthRefreshToken: "refresh",
		OAuthTokenURL: "https://oauth.example.com/token",
	}
	if _, err := newIMAPDriver(base); err == nil || !errors.Is(err, ErrDriverConfigInvalid) {
		t.Fatalf("expected plaintext OAuth IMAP to be rejected, got %v", err)
	}
	base.TLS = true
	base.SMTPHost = "smtp.example.com"
	base.SMTPPort = 587
	if _, err := newIMAPDriver(base); err == nil || !errors.Is(err, ErrDriverConfigInvalid) {
		t.Fatalf("expected plaintext OAuth SMTP to be rejected, got %v", err)
	}
	base.SMTPTLS = true
	if _, err := newIMAPDriver(base); err != nil {
		t.Fatalf("OAuth with IMAP and SMTP TLS should be accepted: %v", err)
	}
}

func TestXOAUTH2InitialResponses(t *testing.T) {
	want := "user=user@example.com\x01auth=Bearer token-value\x01\x01"
	mechanism, response, err := (&xoauth2SASLClient{username: "user@example.com", token: "token-value"}).Start()
	if err != nil || mechanism != "XOAUTH2" || string(response) != want {
		t.Fatalf("unexpected IMAP XOAUTH2 response: %q %q %v", mechanism, response, err)
	}
	mechanism, response, err = (&xoauth2SMTPAuth{username: "user@example.com", token: "token-value"}).Start(&smtp.ServerInfo{TLS: true})
	if err != nil || mechanism != "XOAUTH2" || string(response) != want {
		t.Fatalf("unexpected SMTP XOAUTH2 response: %q %q %v", mechanism, response, err)
	}
}

func TestSMTPXOAUTH2RefusesPlaintextConnection(t *testing.T) {
	_, _, err := (&xoauth2SMTPAuth{username: "user@example.com", token: "secret"}).Start(&smtp.ServerInfo{TLS: false})
	if err == nil {
		t.Fatal("OAuth token must never be sent over plaintext SMTP")
	}
}

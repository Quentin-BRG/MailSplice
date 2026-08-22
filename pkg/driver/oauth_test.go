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

func TestSMTPPasswordAuthPrefersPlain(t *testing.T) {
	auth := &passwordSMTPAuth{host: "smtp.example.com", username: "user@example.com", password: "secret"}
	mechanism, response, err := auth.Start(&smtp.ServerInfo{
		Name: "smtp.example.com", TLS: true, Auth: []string{"LOGIN", "PLAIN"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mechanism != "PLAIN" || string(response) != "\x00user@example.com\x00secret" {
		t.Fatalf("unexpected PLAIN negotiation: mechanism=%q response=%q", mechanism, response)
	}
}

func TestSMTPPasswordAuthFallsBackToLogin(t *testing.T) {
	auth := &passwordSMTPAuth{host: "smtp.example.com", username: "domain\\user", password: "secret"}
	mechanism, response, err := auth.Start(&smtp.ServerInfo{
		Name: "smtp.example.com", TLS: true, Auth: []string{"GSSAPI", "NTLM", "LOGIN"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mechanism != "LOGIN" || response != nil {
		t.Fatalf("unexpected LOGIN negotiation: mechanism=%q response=%q", mechanism, response)
	}
	username, err := auth.Next([]byte("Username:"), true)
	if err != nil || string(username) != "domain\\user" {
		t.Fatalf("unexpected LOGIN username response: %q %v", username, err)
	}
	password, err := auth.Next([]byte("Password:"), true)
	if err != nil || string(password) != "secret" {
		t.Fatalf("unexpected LOGIN password response: %q %v", password, err)
	}
	if response, err := auth.Next(nil, false); err != nil || response != nil {
		t.Fatalf("unexpected LOGIN completion: %q %v", response, err)
	}
}

func TestSMTPPasswordAuthFailsClosed(t *testing.T) {
	tests := []struct {
		name   string
		server smtp.ServerInfo
	}{
		{name: "plaintext", server: smtp.ServerInfo{Name: "smtp.example.com", Auth: []string{"PLAIN"}}},
		{name: "wrong host", server: smtp.ServerInfo{Name: "other.example.com", TLS: true, Auth: []string{"LOGIN"}}},
		{name: "unsupported", server: smtp.ServerInfo{Name: "smtp.example.com", TLS: true, Auth: []string{"GSSAPI", "NTLM"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auth := &passwordSMTPAuth{host: "smtp.example.com", username: "user", password: "secret"}
			if _, _, err := auth.Start(&test.server); err == nil {
				t.Fatal("expected password authentication to fail closed")
			}
		})
	}
}

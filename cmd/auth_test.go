package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
)

func TestLoadGoogleDesktopClientFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.json")
	data := []byte(`{"installed":{"client_id":"desktop-id","client_secret":"desktop-secret","auth_uri":"https://accounts.example.test/auth","token_uri":"https://accounts.example.test/token"}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	id, secret, authURL, tokenURL, err := loadGoogleClient(config.AccountConfig{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if id != "desktop-id" || secret != "desktop-secret" || authURL != "https://accounts.example.test/auth" || tokenURL != "https://accounts.example.test/token" {
		t.Fatalf("unexpected desktop client: %q %q %q %q", id, secret, authURL, tokenURL)
	}
}

func TestOAuthEndpointsRequireHTTPS(t *testing.T) {
	if err := requireHTTPS("authorization", "http://accounts.example.test/auth"); err == nil {
		t.Fatal("HTTP OAuth endpoint must be rejected")
	}
	if err := requireHTTPS("authorization", "https://accounts.example.test/auth"); err != nil {
		t.Fatal(err)
	}
}

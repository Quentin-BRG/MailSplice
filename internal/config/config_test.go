package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	cfg := Config{
		CurrentAccount: "local",
		Accounts: []AccountConfig{
			{Name: "local", Provider: "gmail", Driver: "imap", Email: "user@example.com", AuthMethod: "app_password"},
		},
	}

	data, err := Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}

	if got.CurrentAccount != "local" {
		t.Fatalf("expected round-trip config")
	}
	if got.Accounts[0].Provider != "gmail" || got.Accounts[0].Email != "user@example.com" || got.Accounts[0].AuthMethod != "app_password" {
		t.Fatalf("expected provider/email/auth_method to survive round-trip, got %+v", got.Accounts[0])
	}
}

func TestConfigRoundTripPreservesPathField(t *testing.T) {
	cfg := Config{
		CurrentAccount: "fixtures",
		Accounts: []AccountConfig{
			{Name: "fixtures", Driver: "dir", Path: "./testdata/emails"},
		},
	}

	data, err := Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}

	if got.Accounts[0].Path != "./testdata/emails" {
		t.Fatalf("expected path field to survive round-trip, got %q", got.Accounts[0].Path)
	}
}

func TestLoadReadsConfigFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	err := os.WriteFile(path, []byte("current_account: local\naccounts:\n  - name: local\n    driver: imap\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected load to succeed: %v", err)
	}

	if cfg.CurrentAccount != "local" {
		t.Fatalf("expected current account to be loaded")
	}
}

func TestLoadResolvesDirDriverPathRelativeToConfigFile(t *testing.T) {
	dir := t.TempDir()
	fixtureDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fixtureDir, 0o755); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "config.yaml")
	err := os.WriteFile(path, []byte("current_account: fixtures\naccounts:\n  - name: fixtures\n    driver: dir\n    path: ./fixtures\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("expected load to succeed: %v", err)
	}

	if got := cfg.Accounts[0].Path; got != fixtureDir {
		t.Fatalf("expected dir path to resolve relative to config file, got %q want %q", got, fixtureDir)
	}
}

func TestLoadRawPreservesDirDriverRelativePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("current_account: fixtures\naccounts:\n  - name: fixtures\n    driver: dir\n    path: ./fixtures\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Accounts[0].Path; got != "./fixtures" {
		t.Fatalf("LoadRaw rewrote source path to %q", got)
	}
}

func TestResolveAccountUsesOverrideBeforeCurrent(t *testing.T) {
	cfg := Config{
		CurrentAccount: "default",
		Accounts: []AccountConfig{
			{Name: "default", Driver: "imap"},
			{Name: "work", Driver: "imap"},
		},
	}

	account, err := cfg.ResolveAccount("work")
	if err != nil {
		t.Fatalf("expected resolve account to succeed: %v", err)
	}

	if account.Name != "work" {
		t.Fatalf("expected override account")
	}
}

func TestResolveAccountFailsForMissingName(t *testing.T) {
	cfg := Config{
		CurrentAccount: "default",
		Accounts: []AccountConfig{
			{Name: "default", Driver: "imap"},
		},
	}

	_, err := cfg.ResolveAccount("missing")
	if err == nil {
		t.Fatalf("expected missing account to fail")
	}
}

func TestUnmarshalExpandsEnvironmentVariablesForSecretFields(t *testing.T) {
	t.Setenv("MAILSPLICE_IMAP_PASSWORD", "imap-secret")
	t.Setenv("MAILSPLICE_SMTP_PASSWORD", "smtp-secret")

	cfg, err := Unmarshal([]byte(`
current_account: work
accounts:
  - name: work
    driver: imap
    password: ${MAILSPLICE_IMAP_PASSWORD}
    smtp_password: ${MAILSPLICE_SMTP_PASSWORD}
`))
	if err != nil {
		t.Fatalf("expected unmarshal to succeed: %v", err)
	}

	account, err := cfg.ResolveAccount("work")
	if err != nil {
		t.Fatalf("expected account to resolve: %v", err)
	}

	if account.Password != "imap-secret" {
		t.Fatalf("expected imap password expansion, got %q", account.Password)
	}
	if account.SMTPPassword != "smtp-secret" {
		t.Fatalf("expected smtp password expansion, got %q", account.SMTPPassword)
	}
}

func TestUnmarshalRawPreservesSecretEnvironmentReferences(t *testing.T) {
	t.Setenv("MAILSPLICE_IMAP_PASSWORD", "imap-secret")
	t.Setenv("MAILSPLICE_SMTP_PASSWORD", "smtp-secret")

	cfg, err := UnmarshalRaw([]byte(`
current_account: work
accounts:
  - name: work
    driver: imap
    password: ${MAILSPLICE_IMAP_PASSWORD}
    smtp_password: ${MAILSPLICE_SMTP_PASSWORD}
`))
	if err != nil {
		t.Fatalf("expected raw unmarshal to succeed: %v", err)
	}

	account, err := cfg.ResolveAccount("work")
	if err != nil {
		t.Fatalf("expected account to resolve: %v", err)
	}

	if account.Password != "${MAILSPLICE_IMAP_PASSWORD}" {
		t.Fatalf("expected raw imap password reference, got %q", account.Password)
	}
	if account.SMTPPassword != "${MAILSPLICE_SMTP_PASSWORD}" {
		t.Fatalf("expected raw smtp password reference, got %q", account.SMTPPassword)
	}
}

func TestUnmarshalDoesNotExpandEnvironmentVariablesForNonSecretFields(t *testing.T) {
	t.Setenv("MAILSPLICE_ACCOUNT_NAME", "expanded-name")

	cfg, err := Unmarshal([]byte(`
current_account: work
accounts:
  - name: ${MAILSPLICE_ACCOUNT_NAME}
    driver: imap
`))
	if err != nil {
		t.Fatalf("expected unmarshal to succeed: %v", err)
	}

	if cfg.Accounts[0].Name != "${MAILSPLICE_ACCOUNT_NAME}" {
		t.Fatalf("expected non-secret fields to remain literal, got %q", cfg.Accounts[0].Name)
	}
}

func TestLoadResolvesOnlyTheSelectedAccountSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := []byte(`current_account: local
accounts:
  - name: local
    driver: dir
    path: ./mail
  - name: unavailable
    driver: imap
    secret_ref: keyring:accounts/unavailable/imap-password
`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("loading config must not resolve every keyring entry: %v", err)
	}
	account, err := cfg.ResolveAccount("local")
	if err != nil {
		t.Fatalf("an unrelated unavailable secret must not block the selected account: %v", err)
	}
	if account.Name != "local" {
		t.Fatalf("unexpected account: %+v", account)
	}
}

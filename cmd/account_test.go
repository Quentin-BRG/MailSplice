package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
)

func TestAccountAddGmailWritesProviderPresetWithSecretReferences(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "gmail",
		"--email", "user@gmail.com",
		"--account", "personal",
		"--password-env", "MAILSPLICE_GMAIL_APP_PASSWORD",
		"--format", "json",
		"--force",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected account add to succeed: %v\n%s", err, out.String())
	}

	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("expected config to be written: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"current_account: personal",
		"name: personal",
		"driver: imap",
		"email: user@gmail.com",
		"host: imap.gmail.com",
		"port: 993",
		"username: user@gmail.com",
		"password: ${MAILSPLICE_GMAIL_APP_PASSWORD}",
		"smtp_host: smtp.gmail.com",
		"smtp_port: 465",
		"smtp_username: user@gmail.com",
		"smtp_password: ${MAILSPLICE_GMAIL_APP_PASSWORD}",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected config to contain %q, got:\n%s", want, text)
		}
	}
	if strings.Contains(text, "app-password") || strings.Contains(out.String(), "app-password") {
		t.Fatalf("account add must not write or print raw secrets")
	}

	var result accountAddResult
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil {
		t.Fatalf("expected JSON result: %v\n%s", err, out.String())
	}
	if result.Status != "configured" || result.Provider != "gmail" || result.AuthMethod != "app_password" {
		t.Fatalf("unexpected account add result: %+v", result)
	}
	if result.NextSteps[0] == "" {
		t.Fatalf("expected human next steps in result")
	}
}

func TestAccountAddAppendsAccountWithoutOverwritingExistingConfig(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", `
current_account: work
accounts:
  - name: work
    driver: dir
    path: ./fixtures
`)

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "163",
		"--email", "user@163.com",
		"--password-env", "MAILSPLICE_163_AUTH_CODE",
		"--format", "json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected account add to append account: %v\n%s", err, out.String())
	}

	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("expected config to be written: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"current_account: user_163_com",
		"name: work",
		"name: user_163_com",
		"host: imap.163.com",
		"smtp_host: smtp.163.com",
		"password: ${MAILSPLICE_163_AUTH_CODE}",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected appended config to contain %q, got:\n%s", want, text)
		}
	}
}

func TestAccountAddInteractiveQQDoesNotLeakSecret(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(strings.Join([]string{
		"qq",
		"user@qq.com",
		"y",
	}, "\n") + "\n"))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"account", "add", "--config", configPath, "--force"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected interactive account add to succeed: %v\n%s", err, out.String())
	}

	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("expected config to be written: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"name: user_qq_com",
		"host: imap.qq.com",
		"smtp_host: smtp.qq.com",
		"secret_ref: keyring:accounts/user_qq_com/imap-password",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected QQ config to contain %q, got:\n%s", want, text)
		}
	}
	if strings.Contains(out.String(), "授权码内容") || strings.Contains(text, "授权码内容") {
		t.Fatalf("interactive account add must not request or store raw authorization codes")
	}
	if !strings.Contains(out.String(), "mailsplice secrets set") {
		t.Fatalf("expected next-step guidance for keyring secret, got:\n%s", out.String())
	}
}

func TestAccountAddGenericIMAPRequiresExplicitHost(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "generic-imap",
		"--email", "user@example.com",
		"--password-env", "MAILSPLICE_GENERIC_PASSWORD",
		"--format", "json",
	})

	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected generic-imap without host to fail")
	}
	if !strings.Contains(err.Error(), "--host is required") {
		t.Fatalf("expected host error, got %v", err)
	}
}

func TestAccountAddGenericIMAPRequiresSMTPHostWhenSMTPPortProvided(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "generic-imap",
		"--email", "user@example.com",
		"--password-env", "MAILSPLICE_GENERIC_PASSWORD",
		"--host", "imap.example.com",
		"--smtp-port", "465",
		"--format", "json",
	})

	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected generic-imap with partial SMTP options to fail")
	}
	if !strings.Contains(err.Error(), "--smtp-host is required") {
		t.Fatalf("expected smtp host error, got %v", err)
	}
}

func TestAccountAddGenericIMAPUsesExplicitHosts(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "generic-imap",
		"--email", "user@example.com",
		"--username", "domain\\mail-user",
		"--password-env", "MAILSPLICE_GENERIC_PASSWORD",
		"--host", "imap.example.com",
		"--port", "993",
		"--smtp-host", "smtp.example.com",
		"--smtp-port", "587",
		"--smtp-username", "domain\\smtp-user",
		"--format", "json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected generic-imap with explicit hosts to succeed: %v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("expected config to be written: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"provider: generic-imap",
		"email: user@example.com",
		"username: domain\\mail-user",
		"host: imap.example.com",
		"smtp_host: smtp.example.com",
		"smtp_port: 587",
		"smtp_username: domain\\smtp-user",
		"smtp_tls: true",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected generic config to contain %q, got:\n%s", want, text)
		}
	}
}

func TestAccountAddOutlookReadFirstDoesNotWritePartialSMTP(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"account", "add",
		"--config", configPath,
		"--provider", "outlook",
		"--email", "user@outlook.com",
		"--password-env", "MAILSPLICE_OUTLOOK_PASSWORD",
		"--format", "json",
	})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected outlook account add to succeed: %v\n%s", err, out.String())
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("expected config to be written: %v", err)
	}
	text := string(raw)
	for _, forbidden := range []string{"smtp_host:", "smtp_port:", "smtp_username:", "smtp_password:"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("expected outlook read-first config to omit %q, got:\n%s", forbidden, text)
		}
	}

	var result accountAddResult
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil {
		t.Fatalf("expected JSON result: %v\n%s", err, out.String())
	}
	if result.Outbound {
		t.Fatalf("expected outlook preset to be read-first, got %+v", result)
	}
	if len(result.Warnings) == 0 {
		t.Fatalf("expected OAuth warning for outlook preset")
	}
}

func TestAccountListAndUse(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.Config{
		CurrentAccount: "work",
		Accounts: []config.AccountConfig{
			{Name: "work", Provider: "generic-imap", Driver: "imap", AuthMethod: "password", Host: "imap.example.com", Port: 993, Username: "work@example.com", TLS: true},
			{Name: "personal", Provider: "gmail", Driver: "imap", AuthMethod: "oauth2", Host: "imap.gmail.com", Port: 993, Username: "personal@example.com", TLS: true, SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPTLS: true},
		},
	}
	data, err := config.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	listCmd := NewRootCmd()
	listCmd.SetOut(&output)
	listCmd.SetErr(&output)
	listCmd.SetArgs([]string{"account", "list", "--config", configPath, "--format", "json"})
	if err := listCmd.Execute(); err != nil {
		t.Fatalf("account list: %v", err)
	}
	var listed struct {
		CurrentAccount string            `json:"current_account"`
		Accounts       []accountListItem `json:"accounts"`
	}
	if err := json.Unmarshal(output.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.CurrentAccount != "work" || len(listed.Accounts) != 2 || !listed.Accounts[0].Current {
		t.Fatalf("unexpected account list: %#v", listed)
	}

	output.Reset()
	useCmd := NewRootCmd()
	useCmd.SetOut(&output)
	useCmd.SetErr(&output)
	useCmd.SetArgs([]string{"account", "use", "personal", "--config", configPath})
	if err := useCmd.Execute(); err != nil {
		t.Fatalf("account use: %v", err)
	}
	updated, err := config.LoadRaw(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if updated.CurrentAccount != "personal" {
		t.Fatalf("current account = %q", updated.CurrentAccount)
	}
}

func TestGenericOAuthDoesNotInjectGoogleEndpoints(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "")
	cmd := NewRootCmd()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs([]string{
		"account", "add", "--config", configPath, "--provider", "generic-imap",
		"--email", "user@example.com", "--host", "imap.example.com", "--auth", "oauth2", "--format", "json",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("account add: %v\n%s", err, output.String())
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "accounts.google.com") || strings.Contains(string(raw), "oauth2.googleapis.com") {
		t.Fatalf("generic OAuth config contains Google endpoints:\n%s", raw)
	}
	var result accountAddResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) == 0 {
		t.Fatal("generic OAuth setup should explain manual provider onboarding")
	}
}

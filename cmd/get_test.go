package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

type fakeFetchDriver struct {
	raw        []byte
	fetchCount *int
}

func (f fakeFetchDriver) List(ctx context.Context, query schema.SearchQuery) ([]schema.MessageMetaSummary, error) {
	return nil, nil
}

func (f fakeFetchDriver) FetchRaw(ctx context.Context, id string) ([]byte, error) {
	if f.fetchCount != nil {
		*f.fetchCount++
	}
	return f.raw, nil
}

func (f fakeFetchDriver) SendRaw(ctx context.Context, raw []byte) error {
	return nil
}

func TestGetCommandParsesFetchedMessage(t *testing.T) {
	restoreLoad := loadConfigFunc
	restoreDriver := driverFactoryFunc
	t.Cleanup(func() {
		loadConfigFunc = restoreLoad
		driverFactoryFunc = restoreDriver
	})

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	err := os.WriteFile(configPath, []byte("current_account: local\naccounts:\n  - name: local\n    driver: fake\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}

	loadConfigFunc = config.Load
	driverFactoryFunc = func(account config.AccountConfig) (driver.Driver, error) {
		return fakeFetchDriver{
			raw: []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: Hello\r\nMessage-ID: <id-1@example.com>\r\nDate: Wed, 26 Mar 2026 11:00:00 +0800\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nHello from fetched email."),
		}, nil
	}

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"get", "--config", configPath, "id-1"})

	err = cmd.Execute()
	if err != nil {
		t.Fatalf("expected get command to succeed: %v", err)
	}

	if !strings.Contains(out.String(), "\"subject\": \"Hello\"") {
		t.Fatalf("expected parsed message output")
	}
}

func TestGetCommandExportsExactRawEMLToStdout(t *testing.T) {
	raw := []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: Exact\r\nMessage-ID: <exact@example.com>\r\n\r\nPreserve\r\nthese\r\nbytes.\r\n")
	configPath := attachmentCommandFixture(t, raw)
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"get", "id-exact", "--config", configPath, "--format", "eml"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), raw) {
		t.Fatalf("raw EML changed\nwant: %q\n got: %q", raw, out.Bytes())
	}
}

func TestGetCommandExportsExactRawEMLToFile(t *testing.T) {
	raw := []byte("From: sender@example.com\r\nSubject: Exact\r\n\r\nRaw body\r\n")
	configPath := attachmentCommandFixture(t, raw)
	destination := filepath.Join(t.TempDir(), "saved", "message.eml")
	intent, err := prepareSaveIntent(destination, true, false)
	if err != nil {
		t.Fatal(err)
	}
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"get", "id-exact", "--config", configPath, "--format", "eml", "--output", destination, "--mkdir"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written, raw) {
		t.Fatalf("file EML changed\nwant: %q\n got: %q", raw, written)
	}
	var result schema.MessageSaveResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || !sameCleanPath(result.Path, intent.Path) || result.SizeBytes != int64(len(raw)) {
		t.Fatalf("unexpected receipt: %+v", result)
	}
}

func TestGetCommandEMLOverwriteUsesDedicatedConfirmationGate(t *testing.T) {
	raw := []byte("From: sender@example.com\r\nSubject: Exact\r\n\r\nRaw body\r\n")
	configPath := attachmentCommandFixture(t, raw)
	destination := filepath.Join(t.TempDir(), "message.eml")
	if err := os.WriteFile(destination, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(t.TempDir(), "policy.yaml")
	cfg := policy.AgentSafe()
	for action := range cfg.Defaults {
		cfg.Defaults[action] = policy.Allow
	}
	cfg.Defaults[policy.ActionMessageWrite] = policy.Confirm
	if err := policy.Save(policyFile, cfg); err != nil {
		t.Fatal(err)
	}
	approvalsFile := filepath.Join(t.TempDir(), "approvals.jsonl")
	auditFile := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Cleanup(func() {
		PolicyPath, ApprovalsPath, AuditPath, ApprovalID = "", "", "", ""
	})

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"--policy", policyFile, "--approvals-store", approvalsFile, "--audit-log", auditFile,
		"get", "id-exact", "--config", configPath, "--format", "eml", "--output", destination, "--overwrite",
	})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected confirmation gate")
	}
	if !strings.Contains(out.String(), `"action": "message_overwrite"`) || !strings.Contains(out.String(), `"status": "confirmation_required"`) {
		t.Fatalf("unexpected gate response: %s", out.String())
	}
	written, err := os.ReadFile(destination)
	if err != nil || string(written) != "keep me" {
		t.Fatalf("file changed before approval: %q, %v", written, err)
	}
}

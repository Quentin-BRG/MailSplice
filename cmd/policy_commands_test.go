package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/internal/secrets"
)

func TestMutationRequiresExactOneTimeApproval(t *testing.T) {
	writer := &stubWriterDriver{}
	configPath := writeMutationFixtures(t, writer)
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "missing-policy.yaml")
	approvalsPath := filepath.Join(dir, "approvals.jsonl")
	auditPath := filepath.Join(dir, "audit.jsonl")
	args := []string{"--policy", policyPath, "--approvals-store", approvalsPath, "--audit-log", auditPath, "mark", "abc@example.com", "--config", configPath}

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); !errors.Is(err, errPolicyDecision) {
		t.Fatalf("expected confirmation stop, got %v", err)
	}
	if len(writer.markedIDs) != 0 {
		t.Fatal("writer ran before approval")
	}
	var result policyGateResult
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "confirmation_required" || result.ApprovalID == "" {
		t.Fatalf("unexpected gate result: %+v", result)
	}
	store := policy.NewStore(approvalsPath, auditPath)
	if _, err := store.Approve(result.ApprovalID); err != nil {
		t.Fatal(err)
	}

	cmd = NewRootCmd()
	out.Reset()
	cmd.SetOut(&out)
	cmd.SetArgs(append(args, "--approval", result.ApprovalID))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("approved operation failed: %v", err)
	}
	if len(writer.markedIDs) != 1 {
		t.Fatalf("writer call count = %d", len(writer.markedIDs))
	}

	cmd = NewRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs(append(args, "--approval", result.ApprovalID))
	if err := cmd.Execute(); !errors.Is(err, policy.ErrApprovalInvalid) {
		t.Fatalf("expected one-time approval rejection, got %v", err)
	}
}

func TestPermanentDeleteIsDeniedByDefault(t *testing.T) {
	writer := &stubWriterDriver{}
	configPath := writeMutationFixtures(t, writer)
	dir := t.TempDir()
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--policy", filepath.Join(dir, "missing.yaml"), "--approvals-store", filepath.Join(dir, "approvals.jsonl"), "--audit-log", filepath.Join(dir, "audit.jsonl"), "delete", "abc@example.com", "--config", configPath})
	if err := cmd.Execute(); !errors.Is(err, errPolicyDecision) {
		t.Fatalf("expected policy denial, got %v", err)
	}
	if len(writer.deletedIDs) != 0 {
		t.Fatal("delete ran despite deny policy")
	}
	var result policyGateResult
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "denied" || result.Decision != policy.Deny {
		t.Fatalf("unexpected result: %+v", result)
	}
}

type commandMemoryKeyring struct{ values map[string]string }

func (m *commandMemoryKeyring) Get(_, key string) (string, error) { return m.values[key], nil }
func (m *commandMemoryKeyring) Set(_, key, value string) error    { m.values[key] = value; return nil }
func (m *commandMemoryKeyring) Delete(_, key string) error        { delete(m.values, key); return nil }

func TestSecretsSetReadsExplicitStdinWithoutEchoingValue(t *testing.T) {
	backend := &commandMemoryKeyring{values: map[string]string{}}
	restore := secrets.SetBackend(backend)
	defer restore()
	cmd := NewRootCmd()
	cmd.SetIn(bytes.NewBufferString("super-secret\n"))
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"secrets", "set", "--account", "work", "--kind", "imap-password", "--stdin"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte("super-secret")) {
		t.Fatal("secret leaked to stdout")
	}
	if backend.values["accounts/work/imap-password"] != "super-secret" {
		t.Fatal("secret was not stored")
	}
}

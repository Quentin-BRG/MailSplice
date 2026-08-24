package cmd

import (
	"bytes"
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

func attachmentCommandFixture(t *testing.T, raw []byte) string {
	return attachmentCommandFixtureWithFetchCount(t, raw, nil)
}

func attachmentCommandFixtureWithFetchCount(t *testing.T, raw []byte, fetchCount *int) string {
	t.Helper()
	restoreLoad := loadConfigFunc
	restoreDriver := driverFactoryFunc
	t.Cleanup(func() {
		loadConfigFunc = restoreLoad
		driverFactoryFunc = restoreDriver
	})
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, []byte("current_account: local\naccounts:\n  - name: local\n    driver: fake\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loadConfigFunc = config.Load
	driverFactoryFunc = func(account config.AccountConfig) (driver.Driver, error) {
		return fakeFetchDriver{raw: raw, fetchCount: fetchCount}, nil
	}
	return configPath
}

func readMIMEAttachmentFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../testdata/emails/mime_attachment.eml")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAttachmentListDescribesEmbeddedPart(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"attachment", "list", "id-1", "--config", configPath})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var result schema.AttachmentListResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Attachments) != 1 {
		t.Fatalf("expected one attachment, got %+v", result.Attachments)
	}
	got := result.Attachments[0]
	if got.PartID != "2" || got.Filename != "invoice-2026-042.pdf" || !got.Downloadable {
		t.Fatalf("unexpected descriptor: %+v", got)
	}
	if result.Trust == nil || result.Trust.Level != "untrusted" {
		t.Fatalf("expected untrusted boundary, got %+v", result.Trust)
	}
}

func TestAttachmentSaveWritesDecodedPartToChosenDirectory(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	destination := filepath.Join(t.TempDir(), "downloads")
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination + string(os.PathSeparator), "--mkdir"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(destination, "invoice-2026-042.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written, []byte("%PDF-1.4\ninvoice\n%%EOF\n")) {
		t.Fatalf("unexpected saved bytes: %q", written)
	}
	var result schema.AttachmentSaveResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Overwritten || result.PartID != "2" {
		t.Fatalf("unexpected receipt: %+v", result)
	}
}

func TestAttachmentSaveWritesExactDecodedBytesToStdout(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", "-"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), []byte("%PDF-1.4\ninvoice\n%%EOF\n")) {
		t.Fatalf("unexpected stdout bytes: %q", out.Bytes())
	}
}

func TestAttachmentSaveExistingFileRequiresOverwriteFlag(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	destination := filepath.Join(t.TempDir(), "invoice.pdf")
	if err := os.WriteFile(destination, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := NewRootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--overwrite") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}
	written, readErr := os.ReadFile(destination)
	if readErr != nil || string(written) != "keep me" {
		t.Fatalf("existing file changed: %q, %v", written, readErr)
	}
}

func TestAttachmentOverwriteUsesDedicatedConfirmationGate(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	destination := filepath.Join(t.TempDir(), "invoice.pdf")
	if err := os.WriteFile(destination, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(t.TempDir(), "policy.yaml")
	cfg := policy.AgentSafe()
	for action := range cfg.Defaults {
		cfg.Defaults[action] = policy.Allow
	}
	cfg.Defaults[policy.ActionAttachmentWrite] = policy.Confirm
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
		"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination, "--overwrite",
	})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected confirmation gate")
	}
	if !strings.Contains(out.String(), `"action": "attachment_overwrite"`) || !strings.Contains(out.String(), `"status": "confirmation_required"`) {
		t.Fatalf("unexpected gate response: %s", out.String())
	}
	written, err := os.ReadFile(destination)
	if err != nil || string(written) != "keep me" {
		t.Fatalf("file changed before approval: %q, %v", written, err)
	}
}

func TestAttachmentOverwriteApprovedRequestReplacesExactFile(t *testing.T) {
	configPath := attachmentCommandFixture(t, readMIMEAttachmentFixture(t))
	destination := filepath.Join(t.TempDir(), "invoice.pdf")
	if err := os.WriteFile(destination, []byte("replace me"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(t.TempDir(), "policy.yaml")
	cfg := policy.AgentSafe()
	for action := range cfg.Defaults {
		cfg.Defaults[action] = policy.Allow
	}
	cfg.Defaults[policy.ActionAttachmentWrite] = policy.Confirm
	if err := policy.Save(policyFile, cfg); err != nil {
		t.Fatal(err)
	}
	approvalsFile := filepath.Join(t.TempDir(), "approvals.jsonl")
	auditFile := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Cleanup(func() { PolicyPath, ApprovalsPath, AuditPath, ApprovalID = "", "", "", "" })
	baseArgs := []string{
		"--policy", policyFile, "--approvals-store", approvalsFile, "--audit-log", auditFile,
		"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination, "--overwrite",
	}

	first := NewRootCmd()
	var firstOut bytes.Buffer
	first.SetOut(&firstOut)
	first.SetErr(&firstOut)
	first.SetArgs(baseArgs)
	if err := first.Execute(); err == nil {
		t.Fatal("expected confirmation gate")
	}
	var gate policyGateResult
	if err := json.Unmarshal(firstOut.Bytes(), &gate); err != nil {
		t.Fatal(err)
	}
	if gate.Action != policy.ActionAttachmentWrite || gate.ApprovalID == "" {
		t.Fatalf("unexpected gate: %+v", gate)
	}
	if _, err := policy.NewStore(approvalsFile, auditFile).Approve(gate.ApprovalID); err != nil {
		t.Fatal(err)
	}

	second := NewRootCmd()
	var secondOut bytes.Buffer
	second.SetOut(&secondOut)
	second.SetErr(&secondOut)
	second.SetArgs(append([]string{"--approval", gate.ApprovalID}, baseArgs...))
	if err := second.Execute(); err != nil {
		t.Fatalf("approved overwrite failed: %v\n%s", err, secondOut.String())
	}
	written, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(written, []byte("%PDF-1.4\ninvoice\n%%EOF\n")) {
		t.Fatalf("unexpected replacement: %q", written)
	}
	var receipt schema.AttachmentSaveResult
	if err := json.Unmarshal(secondOut.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if !receipt.OK || !receipt.Overwritten {
		t.Fatalf("unexpected overwrite receipt: %+v", receipt)
	}
}

func TestAttachmentOverwriteRejectsTargetChangedAfterApproval(t *testing.T) {
	fetchCount := 0
	configPath := attachmentCommandFixtureWithFetchCount(t, readMIMEAttachmentFixture(t), &fetchCount)
	destination := filepath.Join(t.TempDir(), "invoice.pdf")
	if err := os.WriteFile(destination, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(t.TempDir(), "policy.yaml")
	cfg := policy.AgentSafe()
	for action := range cfg.Defaults {
		cfg.Defaults[action] = policy.Allow
	}
	cfg.Defaults[policy.ActionAttachmentWrite] = policy.Confirm
	if err := policy.Save(policyFile, cfg); err != nil {
		t.Fatal(err)
	}
	approvalsFile := filepath.Join(t.TempDir(), "approvals.jsonl")
	auditFile := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Cleanup(func() { PolicyPath, ApprovalsPath, AuditPath, ApprovalID = "", "", "", "" })
	baseArgs := []string{
		"--policy", policyFile, "--approvals-store", approvalsFile, "--audit-log", auditFile,
		"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination, "--overwrite",
	}
	first := NewRootCmd()
	var firstOut bytes.Buffer
	first.SetOut(&firstOut)
	first.SetErr(&firstOut)
	first.SetArgs(baseArgs)
	if err := first.Execute(); err == nil {
		t.Fatal("expected confirmation gate")
	}
	if fetchCount != 0 {
		t.Fatalf("message was fetched before overwrite approval: %d", fetchCount)
	}
	var gate policyGateResult
	if err := json.Unmarshal(firstOut.Bytes(), &gate); err != nil {
		t.Fatal(err)
	}
	if _, err := policy.NewStore(approvalsFile, auditFile).Approve(gate.ApprovalID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("changed after approval"), 0o600); err != nil {
		t.Fatal(err)
	}

	second := NewRootCmd()
	second.SetOut(&bytes.Buffer{})
	second.SetErr(&bytes.Buffer{})
	second.SetArgs(append([]string{"--approval", gate.ApprovalID}, baseArgs...))
	err := second.Execute()
	if err == nil || !strings.Contains(err.Error(), "payload hash does not match") {
		t.Fatalf("expected changed-target approval rejection, got %v", err)
	}
	if fetchCount != 0 {
		t.Fatalf("message was fetched after approval mismatch: %d", fetchCount)
	}
	written, readErr := os.ReadFile(destination)
	if readErr != nil || string(written) != "changed after approval" {
		t.Fatalf("changed target was overwritten: %q, %v", written, readErr)
	}
}

func TestAttachmentSaveMigratedV1ConfirmUsesOneCompositeApproval(t *testing.T) {
	fetchCount := 0
	configPath := attachmentCommandFixtureWithFetchCount(t, readMIMEAttachmentFixture(t), &fetchCount)
	destination := filepath.Join(t.TempDir(), "invoice.pdf")
	policyFile := filepath.Join(t.TempDir(), "policy-v1.yaml")
	legacyPolicy := `version: 1
defaults:
  list: allow
  get: confirm
  sync: allow
  search: allow
  threads: allow
  watch: allow
  export: confirm
  draft: allow
  mark_read: confirm
  mark_unread: confirm
  move: confirm
  archive: confirm
  trash: confirm
  delete_permanent: deny
  send: confirm
  reply: confirm
  forward: confirm
`
	if err := os.WriteFile(policyFile, []byte(legacyPolicy), 0o600); err != nil {
		t.Fatal(err)
	}
	approvalsFile := filepath.Join(t.TempDir(), "approvals.jsonl")
	auditFile := filepath.Join(t.TempDir(), "audit.jsonl")
	t.Cleanup(func() { PolicyPath, ApprovalsPath, AuditPath, ApprovalID = "", "", "", "" })
	baseArgs := []string{
		"--policy", policyFile, "--approvals-store", approvalsFile, "--audit-log", auditFile,
		"attachment", "save", "id-1", "--config", configPath, "--part-id", "2", "--output", destination,
	}
	first := NewRootCmd()
	var firstOut bytes.Buffer
	first.SetOut(&firstOut)
	first.SetErr(&firstOut)
	first.SetArgs(baseArgs)
	if err := first.Execute(); err == nil {
		t.Fatal("expected one composite confirmation")
	}
	if fetchCount != 0 {
		t.Fatalf("message was fetched before composite approval: %d", fetchCount)
	}
	var gate policyGateResult
	if err := json.Unmarshal(firstOut.Bytes(), &gate); err != nil {
		t.Fatal(err)
	}
	if gate.Action != policy.ActionAttachmentSave || gate.ApprovalID == "" {
		t.Fatalf("unexpected composite gate: %+v", gate)
	}
	if _, err := policy.NewStore(approvalsFile, auditFile).Approve(gate.ApprovalID); err != nil {
		t.Fatal(err)
	}

	second := NewRootCmd()
	var secondOut bytes.Buffer
	second.SetOut(&secondOut)
	second.SetErr(&secondOut)
	second.SetArgs(append([]string{"--approval", gate.ApprovalID}, baseArgs...))
	if err := second.Execute(); err != nil {
		t.Fatalf("single approved composite request failed: %v\n%s", err, secondOut.String())
	}
	if fetchCount != 1 {
		t.Fatalf("expected exactly one fetch after approval, got %d", fetchCount)
	}
	written, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(written, []byte("%PDF-1.4\ninvoice\n%%EOF\n")) {
		t.Fatalf("unexpected saved content: %q, %v", written, err)
	}
}

func TestExternalAttachmentLinksAreDetectedButNotDownloadable(t *testing.T) {
	links := externalAttachmentLinks([]schema.Action{
		{Type: "download_attachment", Label: "Drive file", URL: "https://drive.example/file"},
		{Type: "download_attachment", Label: "duplicate", URL: "https://drive.example/file"},
		{Type: "open", URL: "https://example.com"},
	})
	if len(links) != 1 || links[0].Downloadable || links[0].Kind != "external_link" {
		t.Fatalf("unexpected external links: %+v", links)
	}
}

func TestSanitizeAttachmentFilenameRemovesTraversalAndWindowsReservedName(t *testing.T) {
	if got := sanitizeAttachmentFilename("../../CON.txt"); got != "_CON.txt" {
		t.Fatalf("unexpected sanitized filename: %q", got)
	}
	longUnicode := strings.Repeat("é", 200) + ".pdf"
	if got := sanitizeAttachmentFilename(longUnicode); len([]rune(got)) != 180 || !strings.HasSuffix(got, ".pdf") {
		t.Fatalf("unexpected Unicode truncation: %q", got)
	}
}

package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

type fakeDraftStore struct {
	fakeSendDriver
	folder    string
	raw       []byte
	submitted schema.DraftReceipt
}

func (s *fakeDraftStore) SaveDraft(_ context.Context, folder string, raw []byte) (string, error) {
	s.folder = folder
	s.raw = raw
	return folder, nil
}
func (s *fakeDraftStore) SendDraft(_ context.Context, _ string, r schema.DraftReceipt) (bool, error) {
	s.submitted = r
	return false, nil
}

func TestDraftCommands(t *testing.T) {
	old := driverFactoryFunc
	t.Cleanup(func() { driverFactoryFunc = old })
	store := &fakeDraftStore{}
	driverFactoryFunc = func(config.AccountConfig) (driver.Driver, error) { return store, nil }
	configPath := writeTempFile(t, "config.yaml", "current_account: work\naccounts:\n  - name: work\n    driver: fake\n    email: author@example.org\n    drafts_mailbox: Drafts\n")
	execute := func(action, input string, flags ...string) (string, error) {
		c := NewRootCmd()
		var out bytes.Buffer
		c.SetIn(strings.NewReader(input))
		c.SetOut(&out)
		c.SetErr(&out)
		c.SetArgs(append([]string{"draft", action, "--config", configPath, "--account", "work", "-"}, flags...))
		err := c.Execute()
		return out.String(), err
	}
	const draft = `{"to":[{"address":"test@example.org"}],"subject":"Essai","body_text":"Ligne 1\nLigne 2"}`
	safe := writeTempFile(t, "safe.yaml", "")
	if err := policy.Save(safe, policy.AgentSafe()); err != nil {
		t.Fatal(err)
	}
	out, err := execute("save", draft, "--policy", safe)
	if !errors.Is(err, errPolicyDecision) || !strings.Contains(out, "confirmation_required") || store.raw != nil {
		t.Fatalf("save policy: %s %v", out, err)
	}
	if _, err := execute("save", `{"account":"other"}`); err == nil {
		t.Fatal("cross-account save")
	}
	out, err = execute("save", draft)
	if err != nil || store.folder != "Drafts" || store.lastRaw != nil || !bytes.Contains(store.raw, []byte("Ligne 1\r\nLigne 2\r\n")) {
		t.Fatalf("save: %s %v", out, err)
	}
	var receipt schema.DraftReceipt
	if err := json.Unmarshal([]byte(out), &receipt); err != nil || !receipt.OK || receipt.QualifiedID != schema.QualifyID("work", receipt.MessageID) || len(receipt.SHA256) != 64 {
		t.Fatalf("receipt: %s", out)
	}
	if _, err := execute("send", out, "--policy", safe); !errors.Is(err, errPolicyDecision) || store.submitted.OK {
		t.Fatal("receipt alone must not grant consent")
	}
	if _, err := execute("send", strings.Replace(out, receipt.QualifiedID, "invalid", 1)); err == nil {
		t.Fatal("invalid qualified id")
	}
	sent, err := execute("send", out)
	if err != nil || store.submitted != receipt || !strings.Contains(sent, `"draft_removed": false`) {
		t.Fatalf("send: %s %v", sent, err)
	}
}

package policy

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAgentSafeDefaults(t *testing.T) {
	cfg := AgentSafe()
	for _, test := range []struct {
		action Action
		want   Decision
	}{
		{ActionGet, Allow}, {ActionSend, Confirm}, {ActionDeletePermanent, Deny},
		{ActionAttachmentList, Allow}, {ActionAttachmentSave, Allow},
		{ActionAttachmentWrite, Confirm}, {ActionMessageSave, Allow}, {ActionMessageWrite, Confirm},
	} {
		got, err := Evaluate(cfg, test.action, "work")
		if err != nil || got != test.want {
			t.Fatalf("Evaluate(%s) = %s, %v; want %s", test.action, got, err, test.want)
		}
	}
}

func TestLoadMigratesV1PolicyInMemoryWithoutRewritingFile(t *testing.T) {
	legacyDefaults := make(map[Action]Decision, len(legacyActions))
	for _, action := range legacyActions {
		legacyDefaults[action] = Allow
	}
	legacyDefaults[ActionExport] = Confirm
	legacy := Config{
		Version:  1,
		Profile:  "custom",
		Defaults: legacyDefaults,
		Accounts: map[string]map[Action]Decision{"restricted": {ActionGet: Deny}},
	}
	data, err := yaml.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	migrated, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if migrated.Version != CurrentVersion {
		t.Fatalf("expected version %d, got %d", CurrentVersion, migrated.Version)
	}
	for _, test := range []struct {
		action  Action
		account string
		want    Decision
	}{
		{ActionAttachmentList, "", Allow},
		{ActionAttachmentSave, "", Confirm},
		{ActionAttachmentWrite, "", Confirm},
		{ActionMessageSave, "", Confirm},
		{ActionMessageWrite, "", Confirm},
		{ActionAttachmentList, "restricted", Deny},
		{ActionAttachmentSave, "restricted", Deny},
		{ActionMessageWrite, "restricted", Deny},
	} {
		got, evalErr := Evaluate(migrated, test.action, test.account)
		if evalErr != nil || got != test.want {
			t.Fatalf("Evaluate(%s, %q) = %s, %v; want %s", test.action, test.account, got, evalErr, test.want)
		}
	}
	if err := Validate(migrated); err != nil {
		t.Fatalf("migrated policy is invalid: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, data) {
		t.Fatal("Load rewrote the user's version 1 policy")
	}
}

func TestAccountOverride(t *testing.T) {
	cfg := AgentSafe()
	cfg.Accounts["work"] = map[Action]Decision{ActionSend: Allow}
	got, err := Evaluate(cfg, ActionSend, "work")
	if err != nil || got != Allow {
		t.Fatalf("got %s, %v", got, err)
	}
}

func TestApprovalIsExactAndOneTime(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "approvals.jsonl"), filepath.Join(dir, "audit.jsonl"))
	request := Request{Action: ActionSend, Account: "work", Payload: map[string]any{"to": "a@example.com"}}
	approval, err := store.Create(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Approve(approval.ID); err != nil {
		t.Fatal(err)
	}
	changed := Request{Action: ActionSend, Account: "work", Payload: map[string]any{"to": "b@example.com"}}
	if _, err := store.Consume(approval.ID, changed); !errors.Is(err, ErrApprovalInvalid) {
		t.Fatalf("changed payload should fail, got %v", err)
	}
	if _, err := store.Consume(approval.ID, request); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Consume(approval.ID, request); !errors.Is(err, ErrApprovalInvalid) {
		t.Fatalf("second use should fail, got %v", err)
	}
}

func TestInvalidPolicyFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(path, []byte("version: 1\ndefaults:\n  send: maybe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid policy to fail")
	}
}

func TestRemoteDraftMigration(t *testing.T) {
	cfg := AgentSafe()
	cfg.Version = 2
	delete(cfg.Defaults, ActionDraftSave)
	delete(cfg.Defaults, ActionDraftSend)
	cfg.Defaults[ActionSend] = Allow
	cfg.Accounts["limited"] = map[Action]Decision{ActionDraft: Deny, ActionSend: Deny}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "v2.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []Action{ActionDraftSave, ActionDraftSend} {
		if got.Defaults[a] != Confirm || got.Accounts["limited"][a] != Deny {
			t.Fatalf("unsafe migration for %s", a)
		}
	}
}

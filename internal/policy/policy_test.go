package policy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAgentSafeDefaults(t *testing.T) {
	cfg := AgentSafe()
	for _, test := range []struct {
		action Action
		want   Decision
	}{{ActionGet, Allow}, {ActionSend, Confirm}, {ActionDeletePermanent, Deny}} {
		got, err := Evaluate(cfg, test.action, "work")
		if err != nil || got != test.want {
			t.Fatalf("Evaluate(%s) = %s, %v; want %s", test.action, got, err, test.want)
		}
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

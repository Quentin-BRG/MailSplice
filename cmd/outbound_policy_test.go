package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func TestOutboundApprovalHashIncludesAttachmentContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(path, []byte("version one"), 0o600); err != nil {
		t.Fatal(err)
	}
	draft := schema.DraftMessage{Subject: "Report", Attachments: []schema.Attachment{{Path: path}}}
	first, err := buildOutboundPolicyPayload("send", draft, draft.Attachments)
	if err != nil {
		t.Fatal(err)
	}
	_, firstHash, err := policy.CanonicalPayload(policy.Request{Action: policy.ActionSend, Account: "work", Payload: first})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("version two"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := buildOutboundPolicyPayload("send", draft, draft.Attachments)
	if err != nil {
		t.Fatal(err)
	}
	_, secondHash, err := policy.CanonicalPayload(policy.Request{Action: policy.ActionSend, Account: "work", Payload: second})
	if err != nil {
		t.Fatal(err)
	}
	if firstHash == secondHash {
		t.Fatal("changing attachment bytes must invalidate the approval hash")
	}
}

func TestNormalizeReplyTargetUsesQualifiedAccountAndRawID(t *testing.T) {
	draft := schema.ReplyDraft{ReplyToID: schema.QualifyID("work", "uid:42")}
	if err := normalizeReplyTarget("", &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Account != "work" || draft.ReplyToID != "uid:42" {
		t.Fatalf("unexpected normalized target: %+v", draft)
	}
	conflict := schema.ReplyDraft{Account: "personal", ReplyToID: schema.QualifyID("work", "uid:42")}
	if err := normalizeReplyTarget("", &conflict); err == nil {
		t.Fatal("account mismatch must fail closed")
	}
}

package cmd

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	mailindex "github.com/Quentin-BRG/MailSplice/internal/index"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func TestInboxCommandReturnsQualifiedMessagesAcrossAccounts(t *testing.T) {
	indexPath := filepath.Join(t.TempDir(), "index.db")
	store := mailindex.NewFileStore(indexPath)
	t.Cleanup(func() { _ = store.Close() })
	for _, account := range []string{"personal", "work"} {
		if err := store.Upsert(mailindex.IndexedMessage{
			Account: account, Mailbox: "INBOX", ID: "uid:1",
			Message: schema.StandardMessage{ID: "uid:1", Meta: schema.MessageMeta{Subject: account}, Content: schema.Content{Snippet: "hello"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"inbox", "--index", indexPath})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var results []mailindex.SearchResult
	if err := json.Unmarshal(out.Bytes(), &results); err != nil {
		t.Fatalf("decode inbox output: %v\n%s", err, out.String())
	}
	if len(results) != 2 {
		t.Fatalf("expected two accounts in unified inbox, got %+v", results)
	}
	for _, result := range results {
		if result.QualifiedID == "" || result.Trust == nil || result.Trust.Level != "untrusted" {
			t.Fatalf("missing agent safety contract: %+v", result)
		}
	}
}

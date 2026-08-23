package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	mailindex "github.com/Quentin-BRG/MailSplice/internal/index"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func TestSyncAndSearchCommandsUseLocalIndex(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	root := NewRootCmd()
	var syncOut bytes.Buffer
	root.SetOut(&syncOut)
	root.SetErr(&syncOut)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})

	if err := root.Execute(); err != nil {
		t.Fatalf("expected sync command to succeed: %v", err)
	}

	if !strings.Contains(syncOut.String(), `"indexed_count": 2`) {
		t.Fatalf("expected sync result output, got %s", syncOut.String())
	}
	if !strings.Contains(syncOut.String(), `"listed_count": 2`) {
		t.Fatalf("expected sync output to expose listed count, got %s", syncOut.String())
	}
	if !strings.Contains(syncOut.String(), `"fetched_count": 2`) {
		t.Fatalf("expected sync output to expose fetched count, got %s", syncOut.String())
	}
	if !strings.Contains(syncOut.String(), `"refreshed_count": 0`) {
		t.Fatalf("expected sync output to expose refreshed count, got %s", syncOut.String())
	}

	searchCmd := NewRootCmd()
	var searchOut bytes.Buffer
	searchCmd.SetOut(&searchOut)
	searchCmd.SetErr(&searchOut)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "invoice"})

	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected search command to succeed: %v", err)
	}

	if !strings.Contains(searchOut.String(), `"subject": "Invoice INV-2026-031 ready"`) {
		t.Fatalf("expected search output to include indexed invoice mail, got %s", searchOut.String())
	}
}

func TestSyncCommandSkipsExistingMessagesByDefault(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	first := NewRootCmd()
	var firstOut bytes.Buffer
	first.SetOut(&firstOut)
	first.SetErr(&firstOut)
	first.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})
	if err := first.Execute(); err != nil {
		t.Fatalf("expected first sync to succeed: %v", err)
	}

	second := NewRootCmd()
	var secondOut bytes.Buffer
	second.SetOut(&secondOut)
	second.SetErr(&secondOut)
	second.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})
	if err := second.Execute(); err != nil {
		t.Fatalf("expected second sync to succeed: %v", err)
	}

	if !strings.Contains(secondOut.String(), `"indexed_count": 0`) {
		t.Fatalf("expected second sync to skip reindexing, got %s", secondOut.String())
	}
	if !strings.Contains(secondOut.String(), `"skipped_count": 2`) {
		t.Fatalf("expected second sync to report skipped messages, got %s", secondOut.String())
	}
	if !strings.Contains(secondOut.String(), `"listed_count": 2`) {
		t.Fatalf("expected second sync to expose listed count, got %s", secondOut.String())
	}
	if !strings.Contains(secondOut.String(), `"fetched_count": 0`) {
		t.Fatalf("expected second sync to expose zero fetched count, got %s", secondOut.String())
	}
}

func TestSyncCommandRefreshesExistingMessagesWhenRequested(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	first := NewRootCmd()
	first.SetOut(&bytes.Buffer{})
	first.SetErr(&bytes.Buffer{})
	first.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})
	if err := first.Execute(); err != nil {
		t.Fatalf("expected first sync to succeed: %v", err)
	}

	refresh := NewRootCmd()
	var refreshOut bytes.Buffer
	refresh.SetOut(&refreshOut)
	refresh.SetErr(&refreshOut)
	refresh.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2", "--refresh"})
	if err := refresh.Execute(); err != nil {
		t.Fatalf("expected refresh sync to succeed: %v", err)
	}

	if !strings.Contains(refreshOut.String(), `"indexed_count": 2`) {
		t.Fatalf("expected refresh sync to reindex messages, got %s", refreshOut.String())
	}
	if !strings.Contains(refreshOut.String(), `"skipped_count": 0`) {
		t.Fatalf("expected refresh sync to avoid skip counts, got %s", refreshOut.String())
	}
	if !strings.Contains(refreshOut.String(), `"fetched_count": 2`) {
		t.Fatalf("expected refresh sync to expose fetched count, got %s", refreshOut.String())
	}
	if !strings.Contains(refreshOut.String(), `"refreshed_count": 2`) {
		t.Fatalf("expected refresh sync to expose refreshed count, got %s", refreshOut.String())
	}
}

func TestSyncCommandTreatsZeroLimitAsUnbounded(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	root := NewRootCmd()
	var syncOut bytes.Buffer
	root.SetOut(&syncOut)
	root.SetErr(&syncOut)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})

	if err := root.Execute(); err != nil {
		t.Fatalf("expected zero-limit sync to succeed: %v", err)
	}

	if !strings.Contains(syncOut.String(), `"indexed_count": 2`) {
		t.Fatalf("expected zero-limit sync to index every stub message, got %s", syncOut.String())
	}
	if !strings.Contains(syncOut.String(), `"listed_count": 2`) {
		t.Fatalf("expected zero-limit sync to list every stub message, got %s", syncOut.String())
	}
}

func TestSyncCommandRejectsNegativeLimit(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	root := NewRootCmd()
	var syncOut bytes.Buffer
	root.SetOut(&syncOut)
	root.SetErr(&syncOut)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "-1"})

	err := root.Execute()
	if err == nil {
		t.Fatalf("expected negative-limit sync to fail")
	}
	if !strings.Contains(err.Error(), "limit must be >= 0") {
		t.Fatalf("expected negative limit error, got %v", err)
	}
}

func TestSyncRetriesOnlyInterruptedMessagesAndCheckpointsBatches(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(30)
	drv.fetchBulk = func(call int, ids []string) ([]driver.BulkMessage, error) {
		results := make([]driver.BulkMessage, 0, len(ids))
		for i, id := range ids {
			if call == 1 && i >= 9 {
				results = append(results, driver.BulkMessage{ID: id, Err: io.ErrUnexpectedEOF})
				continue
			}
			results = append(results, driver.BulkMessage{ID: id, Raw: syncTestRaw(id)})
		}
		return results, nil
	}
	restoreSyncTestDriver(t, drv)
	disableSyncRetryDelay(t)

	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})
	if err := root.Execute(); err != nil {
		t.Fatalf("expected interrupted sync to recover: %v", err)
	}

	if got := len(drv.bulkCalls); got != 3 {
		t.Fatalf("expected two batches and one targeted retry, got %d calls", got)
	}
	if len(drv.bulkCalls[0]) != 25 || len(drv.bulkCalls[1]) != 16 || len(drv.bulkCalls[2]) != 5 {
		t.Fatalf("expected retry to contain only unfinished IDs, got call sizes %d, %d, %d", len(drv.bulkCalls[0]), len(drv.bulkCalls[1]), len(drv.bulkCalls[2]))
	}
	for _, expected := range []string{`"indexed_count": 30`, `"error_count"`, `"batch_count": 2`, `"retry_count": 1`} {
		if expected == `"error_count"` {
			if strings.Contains(out.String(), expected) {
				t.Fatalf("expected recovered errors not to remain in the result, got %s", out.String())
			}
			continue
		}
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("expected sync output to contain %s, got %s", expected, out.String())
		}
	}
}

func TestSyncKeepsCompletedBatchWhenLaterBatchFails(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(30)
	drv.fetchBulk = func(call int, ids []string) ([]driver.BulkMessage, error) {
		if call == 2 {
			return nil, driver.ErrAuthFailed
		}
		results := make([]driver.BulkMessage, 0, len(ids))
		for _, id := range ids {
			results = append(results, driver.BulkMessage{ID: id, Raw: syncTestRaw(id)})
		}
		return results, nil
	}
	restoreSyncTestDriver(t, drv)
	disableSyncRetryDelay(t)

	root := NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "fetch batch 2") {
		t.Fatalf("expected the second batch to fail, got %v", err)
	}

	store := mailindex.NewFileStore(indexPath)
	defer store.Close()
	ids := make([]string, 0, len(drv.items))
	for _, item := range drv.items {
		ids = append(ids, item.ID)
	}
	existing, err := store.BulkHas("demo", ids)
	if err != nil {
		t.Fatalf("expected checkpoint lookup to succeed: %v", err)
	}
	for i, id := range ids {
		if i < 25 && !existing[id] {
			t.Fatalf("expected completed first batch message %s to remain indexed", id)
		}
		if i >= 25 && existing[id] {
			t.Fatalf("expected failed second batch message %s not to be indexed", id)
		}
	}
}

func TestSyncStopsAfterPersistentlyFailedTransportBatch(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(60)
	drv.fetchBulk = func(_ int, ids []string) ([]driver.BulkMessage, error) {
		results := make([]driver.BulkMessage, 0, len(ids))
		for _, id := range ids {
			results = append(results, driver.BulkMessage{ID: id, Err: io.ErrUnexpectedEOF})
		}
		return results, nil
	}
	restoreSyncTestDriver(t, drv)
	disableSyncRetryDelay(t)

	root := NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "all 25 message fetches failed") {
		t.Fatalf("expected persistent transport failure to stop the sync, got %v", err)
	}
	if len(drv.bulkCalls) != syncFetchMaxAttempts {
		t.Fatalf("expected retries to remain bounded to %d calls, got %d", syncFetchMaxAttempts, len(drv.bulkCalls))
	}
}

func TestSyncReturnsFailureAndPartialStatusWhenSomeMessagesRemainUnavailable(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(25)
	drv.fetchBulk = func(_ int, ids []string) ([]driver.BulkMessage, error) {
		results := make([]driver.BulkMessage, 0, len(ids))
		for _, id := range ids {
			if id == drv.items[0].ID {
				results = append(results, driver.BulkMessage{ID: id, Raw: syncTestRaw(id)})
			} else {
				results = append(results, driver.BulkMessage{ID: id, Err: io.ErrUnexpectedEOF})
			}
		}
		return results, nil
	}
	restoreSyncTestDriver(t, drv)
	disableSyncRetryDelay(t)

	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "sync incomplete: 24 message(s)") {
		t.Fatalf("expected partial sync to return a failure, got %v", err)
	}
	for _, expected := range []string{`"status": "partial"`, `"indexed_count": 1`, `"error_count": 24`} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("expected partial result to contain %s, got %s", expected, out.String())
		}
	}
	if len(drv.bulkCalls) != syncFetchMaxAttempts {
		t.Fatalf("expected two targeted retries after the partial first attempt, got %d calls", len(drv.bulkCalls))
	}
}

func TestSyncRetriesTransientListFailure(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(1)
	drv.listFailures = 1
	restoreSyncTestDriver(t, drv)
	disableSyncRetryDelay(t)

	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "0"})
	if err := root.Execute(); err != nil {
		t.Fatalf("expected transient list failure to recover: %v", err)
	}
	if drv.listCalls != 2 {
		t.Fatalf("expected list to be retried once, got %d calls", drv.listCalls)
	}
	if !strings.Contains(out.String(), `"retry_count": 1`) {
		t.Fatalf("expected list retry to be reported, got %s", out.String())
	}
}

func TestSyncUsesRequestedMailbox(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.db", "")
	drv := newFlakyBulkSyncDriver(1)

	restore := driverFactoryFunc
	var configuredMailbox string
	driverFactoryFunc = func(account config.AccountConfig) (driver.Driver, error) {
		configuredMailbox = account.Mailbox
		return drv, nil
	}
	t.Cleanup(func() { driverFactoryFunc = restore })

	root := NewRootCmd()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--mailbox", "Archive", "--limit", "0"})
	if err := root.Execute(); err != nil {
		t.Fatalf("expected UID-backed sync to succeed: %v", err)
	}
	if configuredMailbox != "Archive" {
		t.Fatalf("expected driver to target requested mailbox, got %q", configuredMailbox)
	}
	if len(drv.bulkCalls) != 1 || len(drv.bulkCalls[0]) != 1 || drv.bulkCalls[0][0] != drv.items[0].ID {
		t.Fatalf("expected body fetch to retain the public message ID, got %v", drv.bulkCalls)
	}

	store := mailindex.NewFileStore(indexPath)
	defer store.Close()
	existing, err := store.BulkHas("demo", []string{drv.items[0].ID})
	if err != nil {
		t.Fatalf("expected index lookup to succeed: %v", err)
	}
	if !existing[drv.items[0].ID] {
		t.Fatalf("expected public message ID to remain the index key: %v", existing)
	}
}

type flakyBulkSyncDriver struct {
	items        []schema.MessageMetaSummary
	listCalls    int
	listFailures int
	bulkCalls    [][]string
	fetchBulk    func(call int, ids []string) ([]driver.BulkMessage, error)
}

func newFlakyBulkSyncDriver(count int) *flakyBulkSyncDriver {
	items := make([]schema.MessageMetaSummary, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, schema.MessageMetaSummary{ID: fmt.Sprintf("sync-%03d@example.com", i)})
	}
	return &flakyBulkSyncDriver{items: items}
}

func (d *flakyBulkSyncDriver) List(context.Context, schema.SearchQuery) ([]schema.MessageMetaSummary, error) {
	d.listCalls++
	if d.listCalls <= d.listFailures {
		return nil, io.ErrUnexpectedEOF
	}
	return append([]schema.MessageMetaSummary(nil), d.items...), nil
}

func (d *flakyBulkSyncDriver) FetchRaw(context.Context, string) ([]byte, error) {
	return nil, fmt.Errorf("unexpected non-bulk fetch")
}

func (d *flakyBulkSyncDriver) FetchRawBulk(_ context.Context, ids []string) ([]driver.BulkMessage, error) {
	d.bulkCalls = append(d.bulkCalls, append([]string(nil), ids...))
	if d.fetchBulk != nil {
		return d.fetchBulk(len(d.bulkCalls), ids)
	}
	results := make([]driver.BulkMessage, 0, len(ids))
	for _, id := range ids {
		results = append(results, driver.BulkMessage{ID: id, Raw: syncTestRaw(id)})
	}
	return results, nil
}

func (d *flakyBulkSyncDriver) SendRaw(context.Context, []byte) error {
	return nil
}

func restoreSyncTestDriver(t *testing.T, drv driver.Driver) {
	t.Helper()
	restore := driverFactoryFunc
	driverFactoryFunc = func(config.AccountConfig) (driver.Driver, error) { return drv, nil }
	t.Cleanup(func() { driverFactoryFunc = restore })
}

func disableSyncRetryDelay(t *testing.T) {
	t.Helper()
	restore := syncRetryBaseDelay
	syncRetryBaseDelay = 0
	t.Cleanup(func() { syncRetryBaseDelay = restore })
}

func syncTestRaw(id string) []byte {
	return []byte(fmt.Sprintf("From: sender@example.com\r\nTo: recipient@example.com\r\nSubject: Sync %s\r\nMessage-ID: <%s>\r\nDate: Thu, 27 Mar 2026 10:00:00 +0000\r\n\r\nBody for %s", id, id, id))
}

func TestSearchCommandSupportsFullResults(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	syncCmd := NewRootCmd()
	syncCmd.SetOut(&bytes.Buffer{})
	syncCmd.SetErr(&bytes.Buffer{})
	syncCmd.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatalf("expected sync command to succeed: %v", err)
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "--full", "reset"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected full search to succeed: %v", err)
	}

	if !strings.Contains(out.String(), `"message"`) || !strings.Contains(out.String(), `"body_md": "Use code 482991 to finish signing in."`) {
		t.Fatalf("expected full search output to include indexed message content, got %s", out.String())
	}
	if !strings.Contains(out.String(), `"thread_id":`) {
		t.Fatalf("expected full search output to expose thread id, got %s", out.String())
	}
}

func TestSearchCommandFullResultsExposeThreadIDForStoredMessages(t *testing.T) {
	indexPath := writeTempFile(t, "index.db", "")
	store := mailindex.NewFileStore(indexPath)
	t.Cleanup(func() { _ = store.Close() })

	for _, item := range []mailindex.IndexedMessage{
		{
			Account:   "demo",
			Mailbox:   "INBOX",
			ID:        "msg-root",
			IndexedAt: "2026-03-27T08:00:00Z",
			Message: schema.StandardMessage{
				ID: "msg-root",
				Meta: schema.MessageMeta{
					Subject:   "Project update",
					Date:      "2026-03-27T08:00:00Z",
					MessageID: "<root@example.com>",
				},
				Content: schema.Content{Snippet: "Initial update", BodyMD: "Initial update"},
			},
		},
		{
			Account:   "demo",
			Mailbox:   "INBOX",
			ID:        "msg-reply",
			IndexedAt: "2026-03-27T09:00:00Z",
			Message: schema.StandardMessage{
				ID: "msg-reply",
				Meta: schema.MessageMeta{
					Subject:    "Re: Project update",
					Date:       "2026-03-27T09:00:00Z",
					MessageID:  "<reply@example.com>",
					InReplyTo:  "<root@example.com>",
					References: []string{"<root@example.com>"},
				},
				Content: schema.Content{Snippet: "Looks good", BodyMD: "Looks good"},
			},
		},
	} {
		if err := store.Upsert(item); err != nil {
			t.Fatalf("expected upsert to succeed: %v", err)
		}
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "--full", "project"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected full search to succeed: %v", err)
	}

	if !strings.Contains(out.String(), `"thread_id": "\u003croot@example.com\u003e"`) {
		t.Fatalf("expected full search output to derive thread id, got %s", out.String())
	}
}

func TestSearchCommandSupportsAccountAndMailboxFilters(t *testing.T) {
	indexPath := writeTempFile(t, "index.json", "{}\n")
	store := mailindex.NewFileStore(indexPath)
	t.Cleanup(func() { _ = store.Close() })

	if err := store.Upsert(mailindex.IndexedMessage{
		Account: "work",
		Mailbox: "INBOX",
		ID:      "msg-work",
		Message: schema.StandardMessage{
			ID:   "msg-work",
			Meta: schema.MessageMeta{Subject: "Invoice from work"},
			Content: schema.Content{
				Snippet: "invoice work",
				BodyMD:  "invoice work",
			},
		},
	}); err != nil {
		t.Fatalf("expected work index write to succeed: %v", err)
	}

	if err := store.Upsert(mailindex.IndexedMessage{
		Account: "personal",
		Mailbox: "Archive",
		ID:      "msg-personal",
		Message: schema.StandardMessage{
			ID:   "msg-personal",
			Meta: schema.MessageMeta{Subject: "Invoice from personal"},
			Content: schema.Content{
				Snippet: "invoice personal",
				BodyMD:  "invoice personal",
			},
		},
	}); err != nil {
		t.Fatalf("expected personal index write to succeed: %v", err)
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "--account", "personal", "--mailbox", "Archive", "invoice"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected filtered search to succeed: %v", err)
	}

	if strings.Contains(out.String(), `"id": "msg-work"`) {
		t.Fatalf("expected work message to be filtered out, got %s", out.String())
	}
	if !strings.Contains(out.String(), `"id": "msg-personal"`) {
		t.Fatalf("expected personal message to remain, got %s", out.String())
	}
}

func TestSearchCommandIncludesScoreInCompactResults(t *testing.T) {
	configPath := writeTempFile(t, "config.yaml", "current_account: demo\naccounts:\n  - name: demo\n    driver: stub\n")
	indexPath := writeTempFile(t, "index.json", "{}\n")

	syncCmd := NewRootCmd()
	syncCmd.SetOut(&bytes.Buffer{})
	syncCmd.SetErr(&bytes.Buffer{})
	syncCmd.SetArgs([]string{"sync", "--config", configPath, "--index", indexPath, "--limit", "2"})
	if err := syncCmd.Execute(); err != nil {
		t.Fatalf("expected sync command to succeed: %v", err)
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "invoice"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected search command to succeed: %v", err)
	}

	if !strings.Contains(out.String(), `"score":`) {
		t.Fatalf("expected compact search output to include score, got %s", out.String())
	}
}

func TestSearchCommandSupportsThreadFilter(t *testing.T) {
	indexPath := writeTempFile(t, "index.json", "{}\n")
	store := mailindex.NewFileStore(indexPath)
	t.Cleanup(func() { _ = store.Close() })

	for _, item := range []mailindex.IndexedMessage{
		{
			Account: "demo",
			Mailbox: "INBOX",
			ID:      "msg-root",
			Message: schema.StandardMessage{
				ID: "msg-root",
				Meta: schema.MessageMeta{
					Subject:   "Project update",
					Date:      "2026-03-27T08:00:00Z",
					MessageID: "<root@example.com>",
				},
				Content: schema.Content{
					Snippet: "initial",
					BodyMD:  "initial",
				},
			},
		},
		{
			Account: "demo",
			Mailbox: "INBOX",
			ID:      "msg-reply",
			Message: schema.StandardMessage{
				ID: "msg-reply",
				Meta: schema.MessageMeta{
					Subject:   "Re: Project update",
					Date:      "2026-03-27T09:00:00Z",
					MessageID: "<reply@example.com>",
					InReplyTo: "<root@example.com>",
					References: []string{
						"<root@example.com>",
					},
				},
				Content: schema.Content{
					Snippet: "reply",
					BodyMD:  "reply",
				},
			},
		},
		{
			Account: "demo",
			Mailbox: "INBOX",
			ID:      "other-thread",
			Message: schema.StandardMessage{
				ID: "other-thread",
				Meta: schema.MessageMeta{
					Subject:   "Invoice",
					Date:      "2026-03-27T10:00:00Z",
					MessageID: "<invoice@example.com>",
				},
				Content: schema.Content{
					Snippet: "invoice",
					BodyMD:  "invoice",
				},
			},
		},
	} {
		if err := store.Upsert(item); err != nil {
			t.Fatalf("expected upsert to succeed: %v", err)
		}
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "--thread", "<root@example.com>", "update"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected thread-filtered search to succeed: %v", err)
	}

	if strings.Contains(out.String(), `"id": "other-thread"`) {
		t.Fatalf("expected other thread to be filtered out, got %s", out.String())
	}
	if !strings.Contains(out.String(), `"id": "msg-root"`) {
		t.Fatalf("expected thread result to include root message, got %s", out.String())
	}
	if !strings.Contains(out.String(), `"thread_id": "\u003croot@example.com\u003e"`) {
		t.Fatalf("expected search output to expose thread id, got %s", out.String())
	}
}

func TestSearchCommandMatchesStructuredActionSignals(t *testing.T) {
	indexPath := writeTempFile(t, "index.json", "{}\n")
	store := mailindex.NewFileStore(indexPath)
	t.Cleanup(func() { _ = store.Close() })

	if err := store.Upsert(mailindex.IndexedMessage{
		Account: "demo",
		Mailbox: "INBOX",
		ID:      "action-match",
		Message: schema.StandardMessage{
			ID: "action-match",
			Meta: schema.MessageMeta{
				Subject: "Security review",
			},
			Content: schema.Content{
				Snippet: "Review the latest account activity.",
				BodyMD:  "A new account activity was detected.",
			},
			Actions: []schema.Action{
				{Type: "verify_sign_in", Label: "Verify sign-in"},
			},
		},
	}); err != nil {
		t.Fatalf("expected action-backed index write to succeed: %v", err)
	}

	searchCmd := NewRootCmd()
	var out bytes.Buffer
	searchCmd.SetOut(&out)
	searchCmd.SetErr(&out)
	searchCmd.SetArgs([]string{"search", "--index", indexPath, "verify sign-in"})
	if err := searchCmd.Execute(); err != nil {
		t.Fatalf("expected structured action search command to succeed: %v", err)
	}

	if !strings.Contains(out.String(), `"id": "action-match"`) {
		t.Fatalf("expected structured action search result, got %s", out.String())
	}
}

package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/olekukonko/tablewriter"
	"github.com/spf13/cobra"

	mailindex "github.com/Quentin-BRG/MailSplice/internal/index"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/parser"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

type syncResult struct {
	Status         string `json:"status"`
	Account        string `json:"account,omitempty"`
	Mailbox        string `json:"mailbox,omitempty"`
	ListedCount    int    `json:"listed_count"`
	FetchedCount   int    `json:"fetched_count"`
	IndexedCount   int    `json:"indexed_count"`
	SkippedCount   int    `json:"skipped_count"`
	RefreshedCount int    `json:"refreshed_count"`
	BatchCount     int    `json:"batch_count"`
	RetryCount     int    `json:"retry_count"`
	ErrorCount     int    `json:"error_count,omitempty"`
	IndexPath      string `json:"index_path,omitempty"`
}

func newSyncCmd() *cobra.Command {
	var (
		configPath string
		account    string
		mailbox    string
		indexPath  string
		format     string
		limit      int
		refresh    bool
		since      string
		before     string
	)

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Fetch recent messages and store them in the local index",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return fmt.Errorf("limit must be >= 0")
			}
			selectedAccount, err := resolveSelectedAccount(configPath, account, "")
			if err != nil {
				return err
			}

			queryMailbox := strings.TrimSpace(mailbox)
			if queryMailbox == "" {
				queryMailbox = selectedAccount.Mailbox
			}
			if strings.TrimSpace(queryMailbox) == "" {
				queryMailbox = "INBOX"
			}
			selectedAccount.Mailbox = queryMailbox

			drv, err := driverFactoryFunc(selectedAccount)
			if err != nil {
				return err
			}

			mailQuery := schema.SearchQuery{
				Mailbox: queryMailbox,
				Limit:   limit,
				Since:   since,
				Before:  before,
			}
			request := policy.Request{Action: policy.ActionSync, Account: selectedAccount.Name, Payload: map[string]any{"query": mailQuery, "refresh": refresh, "index": indexPath}, Summary: "sync mailbox into local index"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			items, listRetryCount, err := listForSync(cmd.Context(), drv, mailQuery)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}

			store := mailindex.NewFileStore(indexPath)
			defer store.Close()
			listedCount := len(items)
			fetchedCount := 0
			indexedCount := 0
			skippedCount := 0
			refreshedCount := 0
			batchCount := 0
			retryCount := listRetryCount
			errorCount := 0

			// Bulk-check which IDs already exist to avoid re-fetching.
			idsToFetch := make([]string, 0, len(items))
			if refresh {
				// --refresh: re-fetch everything regardless.
				for _, item := range items {
					idsToFetch = append(idsToFetch, item.ID)
				}
			} else {
				existing, err := store.BulkHas(selectedAccount.Name, func() []string {
					ids := make([]string, len(items))
					for i, it := range items {
						ids[i] = it.ID
					}
					return ids
				}())
				if err != nil {
					return err
				}
				for _, item := range items {
					if existing[item.ID] {
						skippedCount++
					} else {
						idsToFetch = append(idsToFetch, item.ID)
					}
				}
			}

			// Fetch and checkpoint small batches. A failed IMAP session only retries
			// the unfinished IDs, while completed batches remain durable in SQLite.
			for start := 0; start < len(idsToFetch); start += syncFetchBatchSize {
				end := start + syncFetchBatchSize
				if end > len(idsToFetch) {
					end = len(idsToFetch)
				}
				batchCount++
				rawEntries, batchRetryCount, err := fetchSyncBatch(cmd.Context(), drv, idsToFetch[start:end])
				retryCount += batchRetryCount
				if err != nil {
					recordPolicyResult(request, permit, err)
					return fmt.Errorf("fetch batch %d: %w", batchCount, err)
				}

				toIndex := make([]mailindex.IndexedMessage, 0, len(rawEntries))
				for _, entry := range rawEntries {
					if entry.err != nil {
						fmt.Fprintf(cmd.ErrOrStderr(), "warn: fetch %s: %v\n", entry.id, entry.err)
						errorCount++
						continue
					}
					fetchedCount++

					msg, err := parser.Parse(entry.raw)
					if err != nil {
						fmt.Fprintf(cmd.ErrOrStderr(), "warn: parse %s: %v\n", entry.id, err)
						errorCount++
						continue
					}
					msg.Account = selectedAccount.Name
					msg.QualifiedID = schema.QualifyID(selectedAccount.Name, entry.id)
					msg.Trust = schema.UntrustedEmail()
					toIndex = append(toIndex, mailindex.IndexedMessage{
						Account: selectedAccount.Name,
						Mailbox: queryMailbox,
						ID:      entry.id,
						Message: *msg,
					})
					if refresh {
						refreshedCount++
					}
				}

				if err := store.BulkUpsert(toIndex); err != nil {
					recordPolicyResult(request, permit, err)
					return fmt.Errorf("bulk upsert batch %d: %w", batchCount, err)
				}
				indexedCount += len(toIndex)
			}

			status := "complete"
			if errorCount > 0 {
				status = "partial"
			}
			result := syncResult{
				Status:         status,
				Account:        selectedAccount.Name,
				Mailbox:        queryMailbox,
				ListedCount:    listedCount,
				FetchedCount:   fetchedCount,
				IndexedCount:   indexedCount,
				SkippedCount:   skippedCount,
				RefreshedCount: refreshedCount,
				BatchCount:     batchCount,
				RetryCount:     retryCount,
				ErrorCount:     errorCount,
				IndexPath:      store.Path(),
			}
			if err := writeSyncResult(cmd.OutOrStdout(), result, format); err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			if errorCount > 0 {
				err := fmt.Errorf("sync incomplete: %d message(s) could not be indexed", errorCount)
				recordPolicyResult(request, permit, err)
				return err
			}
			recordPolicyResult(request, permit, nil)
			return nil
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "mailbox override")
	cmd.Flags().StringVar(&indexPath, "index", "", "local index file path")
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum number of messages to sync (0 means no limit)")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "re-fetch and reindex messages even if they already exist locally")
	cmd.Flags().StringVar(&since, "since", "", "only sync messages on or after this RFC3339 timestamp")
	cmd.Flags().StringVar(&before, "before", "", "only sync messages before this RFC3339 timestamp")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, table")
	return cmd
}

func newSearchCmd() *cobra.Command {
	var (
		indexPath string
		account   string
		mailbox   string
		threadID  string
		format    string
		limit     int
		full      bool
		since     string
		before    string
	)

	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search the local message index",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store := mailindex.NewFileStore(indexPath)
			defer store.Close()
			query := mailindex.SearchQuery{
				Query:    args[0],
				Account:  account,
				Mailbox:  mailbox,
				ThreadID: threadID,
				Limit:    limit,
				Since:    since,
				Before:   before,
			}
			request := policy.Request{Action: policy.ActionSearch, Account: account, Payload: query, Summary: "search local mail index"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}

			if full {
				items, err := store.SearchMessages(query)
				if err != nil {
					recordPolicyResult(request, permit, err)
					return err
				}
				markIndexedMessagesUntrusted(items)
				err = writeFullSearchResults(cmd.OutOrStdout(), items, format)
				recordPolicyResult(request, permit, err)
				return err
			}

			results, err := store.Search(query)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			for i := range results {
				results[i].QualifiedID = schema.QualifyID(results[i].Account, results[i].ID)
				results[i].Trust = schema.UntrustedEmail()
			}
			err = writeSearchResults(cmd.OutOrStdout(), results, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}

	cmd.Flags().StringVar(&indexPath, "index", "", "local index file path")
	cmd.Flags().StringVar(&account, "account", "", "filter local results by account")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "filter local results by mailbox")
	cmd.Flags().StringVar(&threadID, "thread", "", "filter local results by thread id")
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum number of search results")
	cmd.Flags().BoolVar(&full, "full", false, "return full indexed messages instead of compact search results")
	cmd.Flags().StringVar(&since, "since", "", "only return messages on or after this RFC3339 timestamp")
	cmd.Flags().StringVar(&before, "before", "", "only return messages before this RFC3339 timestamp")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, table")
	return cmd
}

func markIndexedMessagesUntrusted(items []mailindex.IndexedMessage) {
	for i := range items {
		items[i].QualifiedID = schema.QualifyID(items[i].Account, items[i].ID)
		items[i].Trust = schema.UntrustedEmail()
		items[i].Message.Account = items[i].Account
		items[i].Message.QualifiedID = items[i].QualifiedID
		items[i].Message.Trust = schema.UntrustedEmail()
	}
}

func writeSyncResult(out io.Writer, result syncResult, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return writeJSON(out, result)
	case "table":
		table := tablewriter.NewWriter(out)
		table.SetHeader([]string{"Field", "Value"})
		table.AppendBulk([][]string{
			{"Status", result.Status},
			{"Account", result.Account},
			{"Mailbox", result.Mailbox},
			{"ListedCount", fmt.Sprintf("%d", result.ListedCount)},
			{"FetchedCount", fmt.Sprintf("%d", result.FetchedCount)},
			{"IndexedCount", fmt.Sprintf("%d", result.IndexedCount)},
			{"SkippedCount", fmt.Sprintf("%d", result.SkippedCount)},
			{"RefreshedCount", fmt.Sprintf("%d", result.RefreshedCount)},
			{"BatchCount", fmt.Sprintf("%d", result.BatchCount)},
			{"RetryCount", fmt.Sprintf("%d", result.RetryCount)},
			{"ErrorCount", fmt.Sprintf("%d", result.ErrorCount)},
			{"IndexPath", result.IndexPath},
		})
		table.Render()
		return nil
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

func writeSearchResults(out io.Writer, results []mailindex.SearchResult, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return writeJSON(out, results)
	case "table":
		table := tablewriter.NewWriter(out)
		table.SetHeader([]string{"Account", "Mailbox", "ID", "From", "Subject", "Date"})
		rows := make([][]string, 0, len(results))
		for _, item := range results {
			id := item.QualifiedID
			if id == "" {
				id = item.ID
			}
			rows = append(rows, []string{
				item.Account,
				item.Mailbox,
				id,
				item.From,
				item.Subject,
				item.Date,
			})
		}
		table.AppendBulk(rows)
		table.Render()
		return nil
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

func writeFullSearchResults(out io.Writer, results []mailindex.IndexedMessage, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return writeJSON(out, results)
	case "table":
		return fmt.Errorf("full search results do not support table format")
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

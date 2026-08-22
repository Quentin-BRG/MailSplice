package cmd

import (
	"strings"

	mailindex "github.com/Quentin-BRG/MailSplice/internal/index"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/spf13/cobra"
)

func newInboxCmd() *cobra.Command {
	var indexPath, account, mailbox, format, since, before string
	var limit int
	var full bool
	cmd := &cobra.Command{
		Use:   "inbox [query]",
		Short: "Read the unified local inbox across every indexed account",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			queryText := ""
			if len(args) == 1 {
				queryText = strings.TrimSpace(args[0])
			}
			query := mailindex.SearchQuery{Query: queryText, Account: account, Mailbox: mailbox, Limit: limit, Since: since, Before: before}
			request := policy.Request{Action: policy.ActionSearch, Account: account, Payload: query, Summary: "read unified local inbox"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}

			store := mailindex.NewFileStore(indexPath)
			defer store.Close()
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

			items, err := store.Search(query)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			for i := range items {
				items[i].QualifiedID = schema.QualifyID(items[i].Account, items[i].ID)
				items[i].Trust = schema.UntrustedEmail()
			}
			err = writeSearchResults(cmd.OutOrStdout(), items, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}
	cmd.Flags().StringVar(&indexPath, "index", "", "local index file path")
	cmd.Flags().StringVar(&account, "account", "", "filter by account; empty means every account")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "filter by mailbox")
	cmd.Flags().IntVar(&limit, "limit", 25, "maximum number of messages (0 means no limit)")
	cmd.Flags().BoolVar(&full, "full", false, "return full normalized messages")
	cmd.Flags().StringVar(&since, "since", "", "only return messages on or after this RFC3339 timestamp")
	cmd.Flags().StringVar(&before, "before", "", "only return messages before this RFC3339 timestamp")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, table")
	return cmd
}

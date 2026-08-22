package cmd

import (
	"github.com/spf13/cobra"

	mailindex "github.com/Quentin-BRG/MailSplice/internal/index"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func newThreadCmd() *cobra.Command {
	var (
		indexPath string
		account   string
		mailbox   string
		format    string
		limit     int
	)

	cmd := &cobra.Command{
		Use:   "thread [thread_id]",
		Short: "Return full local messages for a selected thread",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			threadID := args[0]
			qualifiedAccount, rawID, qualified, err := schema.ParseQualifiedID(threadID)
			if err != nil {
				return err
			}
			if qualified {
				account, threadID = qualifiedAccount, rawID
			}
			store := mailindex.NewFileStore(indexPath)
			defer store.Close()
			query := mailindex.ThreadMessageQuery{
				ThreadID: threadID,
				Account:  account,
				Mailbox:  mailbox,
				Limit:    limit,
			}
			request := policy.Request{Action: policy.ActionThreads, Account: account, Payload: query, Summary: "read local mail thread"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			results, err := store.ThreadMessages(query)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			markIndexedMessagesUntrusted(results)
			err = writeFullSearchResults(cmd.OutOrStdout(), results, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}

	cmd.Flags().StringVar(&indexPath, "index", "", "local index file path")
	cmd.Flags().StringVar(&account, "account", "", "filter local thread messages by account")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "filter local thread messages by mailbox")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of thread messages")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json")
	return cmd
}

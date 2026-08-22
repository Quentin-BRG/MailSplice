package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func newMarkCmd() *cobra.Command {
	var (
		configPath string
		account    string
		mailbox    string
		unread     bool
	)

	cmd := &cobra.Command{
		Use:   "mark [id]",
		Short: "Mark a message as read or unread",
		Long: `Set or clear the \\Seen flag on a message.

By default marks as read. Pass --unread to clear the flag.

The message ID can be any format supported by the driver:
  - Message-ID header:  <abc@example.com>  or  abc@example.com
  - IMAP UID:           uid:42  or  imap:uid:42
  - IMAP sequence num:  42`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selectedAccount, messageID, err := resolveMessageTarget(configPath, account, args[0])
			if err != nil {
				return err
			}

			if mailbox != "" {
				selectedAccount.Mailbox = mailbox
			}

			drv, err := driverFactoryFunc(selectedAccount)
			if err != nil {
				return err
			}

			w, ok := drv.(driver.Writer)
			if !ok {
				return fmt.Errorf("driver %q does not support mark", selectedAccount.Driver)
			}

			read := !unread
			action := policy.ActionMarkRead
			if !read {
				action = policy.ActionMarkUnread
			}
			request := policy.Request{
				Action: action, Account: selectedAccount.Name,
				Payload: map[string]any{"id": messageID, "mailbox": selectedAccount.Mailbox, "read": read},
				Summary: fmt.Sprintf("mark %s as %s", messageID, map[bool]string{true: "read", false: "unread"}[read]),
			}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			err = w.MarkRead(cmd.Context(), messageID, read)
			recordPolicyResult(request, permit, err)
			if err != nil {
				return err
			}

			state := "read"
			if !read {
				state = "unread"
			}

			return writeJSON(cmd.OutOrStdout(), &schema.OperationResult{
				OK:          true,
				ID:          messageID,
				QualifiedID: schema.QualifyID(selectedAccount.Name, messageID),
				Account:     selectedAccount.Name,
				Extra:       map[string]string{"state": state},
			})
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "mailbox override (default: account mailbox)")
	cmd.Flags().BoolVar(&unread, "unread", false, "mark as unread instead of read")
	return cmd
}

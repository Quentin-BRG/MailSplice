package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

func newDeleteCmd() *cobra.Command {
	var (
		configPath string
		account    string
		mailbox    string
	)

	cmd := &cobra.Command{
		Use:   "delete [id]",
		Short: "Permanently delete a message from the remote mailbox",
		Long: `Permanently delete a message by setting \Deleted and expunging it.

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

			// Override mailbox on the account so the driver targets the right folder.
			if mailbox != "" {
				selectedAccount.Mailbox = mailbox
			}

			drv, err := driverFactoryFunc(selectedAccount)
			if err != nil {
				return err
			}

			w, ok := drv.(driver.Writer)
			if !ok {
				return fmt.Errorf("driver %q does not support delete", selectedAccount.Driver)
			}

			request := policy.Request{
				Action: policy.ActionDeletePermanent, Account: selectedAccount.Name,
				Payload: map[string]string{"id": messageID, "mailbox": selectedAccount.Mailbox},
				Summary: fmt.Sprintf("permanently delete %s from %s", messageID, selectedAccount.Mailbox),
			}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			err = w.Delete(cmd.Context(), messageID)
			recordPolicyResult(request, permit, err)
			if err != nil {
				return err
			}

			return writeJSON(cmd.OutOrStdout(), &schema.OperationResult{
				OK:          true,
				ID:          messageID,
				QualifiedID: schema.QualifyID(selectedAccount.Name, messageID),
				Account:     selectedAccount.Name,
			})
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "source mailbox (default: account mailbox)")
	return cmd
}

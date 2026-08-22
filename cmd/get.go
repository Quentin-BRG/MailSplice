package cmd

import (
	"fmt"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/parser"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/spf13/cobra"
)

func newGetCmd() *cobra.Command {
	var (
		configPath string
		account    string
		format     string
	)

	cmd := &cobra.Command{
		Use:   "get [id]",
		Short: "Fetch and parse a message by id",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			messageID := args[0]
			qualifiedAccount, rawID, qualified, err := schema.ParseQualifiedID(messageID)
			if err != nil {
				return err
			}
			if qualified {
				if account != "" && account != qualifiedAccount {
					return fmt.Errorf("qualified id belongs to account %s, not %s", qualifiedAccount, account)
				}
				account, messageID = qualifiedAccount, rawID
			}
			selectedAccount, err := resolveSelectedAccount(configPath, account, "")
			if err != nil {
				return err
			}

			drv, err := driverFactoryFunc(selectedAccount)
			if err != nil {
				return err
			}

			request := policy.Request{Action: policy.ActionGet, Account: selectedAccount.Name, Payload: map[string]string{"id": messageID, "mailbox": selectedAccount.Mailbox}, Summary: "fetch one message"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			raw, err := drv.FetchRaw(cmd.Context(), messageID)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}

			msg, err := parser.Parse(raw)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			msg.Account = selectedAccount.Name
			msg.QualifiedID = schema.QualifyID(selectedAccount.Name, messageID)
			msg.Trust = schema.UntrustedEmail()
			err = writeMessage(cmd.OutOrStdout(), msg, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, yaml, table")
	return cmd
}

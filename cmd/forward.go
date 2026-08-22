package cmd

import (
	"encoding/json"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/spf13/cobra"
)

func newForwardCmd() *cobra.Command {
	var configPath, account string
	var dryRun bool
	cmd := &cobra.Command{
		Use: "forward [file|-]", Short: "Forward a prepared draft under the policy gate", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := readInput(cmd, args[0])
			if err != nil {
				return err
			}
			var draft schema.DraftMessage
			if err := json.Unmarshal(raw, &draft); err != nil {
				return err
			}
			accountName := firstNonEmpty(account, draft.Account)
			var selected config.AccountConfig
			var drv driver.Driver
			if !dryRun {
				selected, err = resolveSelectedAccount(configPath, account, draft.Account)
				if err != nil {
					return err
				}
				accountName = selected.Name
				applyDefaultFromAddress(selected, &draft.From)
				if err := validateEnvelopeAddressing(draft.From, draft.To, draft.Cc, draft.Bcc); err != nil {
					return err
				}
				drv, err = driverFactoryFunc(selected)
				if err != nil {
					return err
				}
			}
			mime, messageID, outboundPayload, err := composeDraftForPolicy("forward", draft)
			if err != nil {
				return err
			}
			action := policy.ActionForward
			if dryRun {
				action = policy.ActionDraft
			}
			request := policy.Request{Action: action, Account: accountName, Payload: outboundPayload, Summary: "forward: " + strings.TrimSpace(draft.Subject)}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			if dryRun {
				_, err = cmd.OutOrStdout().Write(mime)
				recordPolicyResult(request, permit, err)
				return err
			}
			err = drv.SendRaw(cmd.Context(), mime)
			recordPolicyResult(request, permit, err)
			if err != nil {
				return writeSendFailure(cmd, selected.Driver, accountName, err)
			}
			return writeJSON(cmd.OutOrStdout(), schema.SendResult{OK: true, MessageID: messageID, QualifiedID: schema.QualifyID(accountName, messageID), Provider: selected.Driver, Account: accountName})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print MIME instead of sending it")
	return cmd
}

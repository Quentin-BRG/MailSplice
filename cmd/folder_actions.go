package cmd

import (
	"fmt"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/spf13/cobra"
)

func newArchiveCmd() *cobra.Command {
	return newFolderActionCmd("archive", "Archive a message", policy.ActionArchive, "Archive", func(archive, _ string) string { return archive })
}

func newTrashCmd() *cobra.Command {
	return newFolderActionCmd("trash", "Move a message to trash", policy.ActionTrash, "Trash", func(_, trash string) string { return trash })
}

func newFolderActionCmd(use, short string, action policy.Action, fallback string, configured func(string, string) string) *cobra.Command {
	var configPath, account, mailbox, destination string
	cmd := &cobra.Command{
		Use: use + " [id]", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, messageID, err := resolveMessageTarget(configPath, account, args[0])
			if err != nil {
				return err
			}
			if mailbox != "" {
				selected.Mailbox = mailbox
			}
			dest := strings.TrimSpace(destination)
			if dest == "" {
				dest = strings.TrimSpace(configured(selected.ArchiveMailbox, selected.TrashMailbox))
			}
			if dest == "" {
				dest = fallback
			}
			drv, err := driverFactoryFunc(selected)
			if err != nil {
				return err
			}
			writer, ok := drv.(driver.Writer)
			if !ok {
				return fmt.Errorf("driver %q does not support %s", selected.Driver, use)
			}
			request := policy.Request{
				Action: action, Account: selected.Name,
				Payload: map[string]string{"id": messageID, "source_mailbox": selected.Mailbox, "destination_mailbox": dest},
				Summary: fmt.Sprintf("%s %s to %s", use, messageID, dest),
			}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			err = writer.Move(cmd.Context(), messageID, dest)
			recordPolicyResult(request, permit, err)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), schema.OperationResult{OK: true, ID: messageID, QualifiedID: schema.QualifyID(selected.Name, messageID), Account: selected.Name, Extra: map[string]string{"dest_mailbox": dest, "action": use}})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "source mailbox")
	cmd.Flags().StringVar(&destination, "destination", "", "destination mailbox override")
	return cmd
}

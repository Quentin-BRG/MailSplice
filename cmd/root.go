package cmd

import (
	"github.com/spf13/cobra"
)

// Verbose and Quiet are package-level flags accessible to all subcommands
// via the persistent flags on the root command.
var Verbose bool
var Quiet bool
var Version = "dev"
var PolicyPath string
var ApprovalsPath string
var AuditPath string
var ApprovalID string

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "mailsplice",
		Short:   "Local-first mail CLI for people and agents",
		Version: Version,
		Long: `mailsplice — local-first mail CLI for people and agents.

Connect existing IMAP/SMTP mailboxes, normalize mail into stable JSON, build a
unified local index, and guard every write with an explicit policy.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	// Global persistent flags — available to every subcommand.
	cmd.PersistentFlags().BoolVarP(&Verbose, "verbose", "v", false, "print extra diagnostic output to stderr")
	cmd.PersistentFlags().BoolVarP(&Quiet, "quiet", "q", false, "suppress all non-error output")
	cmd.PersistentFlags().StringVar(&PolicyPath, "policy", "", "policy file path")
	cmd.PersistentFlags().StringVar(&ApprovalsPath, "approvals-store", "", "approval state path")
	cmd.PersistentFlags().StringVar(&AuditPath, "audit-log", "", "audit log path")
	cmd.PersistentFlags().StringVar(&ApprovalID, "approval", "", "human approval id for this exact operation")

	cmd.AddCommand(newParseCmd())
	cmd.AddCommand(newListCmd())
	cmd.AddCommand(newGetCmd())
	cmd.AddCommand(newAttachmentCmd())
	cmd.AddCommand(newSyncCmd())
	cmd.AddCommand(newInboxCmd())
	cmd.AddCommand(newSearchCmd())
	cmd.AddCommand(newThreadsCmd())
	cmd.AddCommand(newThreadCmd())
	cmd.AddCommand(newTriageCmd())
	cmd.AddCommand(newDraftCmd())
	cmd.AddCommand(newSendCmd())
	cmd.AddCommand(newReplyCmd())
	cmd.AddCommand(newForwardCmd())
	cmd.AddCommand(newDeleteCmd())
	cmd.AddCommand(newMoveCmd())
	cmd.AddCommand(newArchiveCmd())
	cmd.AddCommand(newTrashCmd())
	cmd.AddCommand(newMarkCmd())
	cmd.AddCommand(newOperationsCmd())
	cmd.AddCommand(newExportCmd())
	cmd.AddCommand(newWatchCmd())
	cmd.AddCommand(newConfigCmd())
	cmd.AddCommand(newAccountCmd())
	cmd.AddCommand(newAuthCmd())
	cmd.AddCommand(newSecretsCmd())
	cmd.AddCommand(newPolicyCmd())
	cmd.AddCommand(newApprovalsCmd())
	cmd.AddCommand(newDoctorCmd())

	return cmd
}

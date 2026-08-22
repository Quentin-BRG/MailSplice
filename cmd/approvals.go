package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newApprovalsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "approvals", Short: "Review policy confirmations in the terminal",
		RunE: func(cmd *cobra.Command, _ []string) error { return runApprovalsTUI(cmd) },
	}
	cmd.AddCommand(newApprovalsListCmd(), newApprovalsShowCmd(), newApprovalsApproveCmd(), newApprovalsDenyCmd())
	return cmd
}

func approvalStore() *policy.Store { return policy.NewStore(ApprovalsPath, AuditPath) }

func newApprovalsListCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use: "list", Short: "List pending approvals as JSON", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			records, err := approvalStore().List()
			if err != nil {
				return err
			}
			if !all {
				filtered := records[:0]
				for _, record := range records {
					if record.State == "pending" || record.State == "approved" {
						filtered = append(filtered, record)
					}
				}
				records = filtered
			}
			return writeJSON(cmd.OutOrStdout(), map[string]any{"approvals": records})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include consumed, denied, and expired approvals")
	return cmd
}

func newApprovalsShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show [id]", Short: "Show one approval and its exact untrusted payload", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			record, err := approvalStore().Find(args[0])
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), record)
		},
	}
}

func newApprovalsApproveCmd() *cobra.Command {
	return &cobra.Command{
		Use: "approve [id]", Short: "Approve one exact operation from an interactive terminal", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return confirmApprovalTransition(cmd, args[0], true) },
	}
}

func newApprovalsDenyCmd() *cobra.Command {
	return &cobra.Command{
		Use: "deny [id]", Short: "Deny one pending operation from an interactive terminal", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return confirmApprovalTransition(cmd, args[0], false) },
	}
}

func confirmApprovalTransition(cmd *cobra.Command, id string, approve bool) error {
	if cmd.InOrStdin() == os.Stdin && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("approval decisions require an interactive terminal")
	}
	record, err := approvalStore().Find(id)
	if err != nil {
		return err
	}
	printApproval(cmd, record)
	word := "deny"
	if approve {
		word = "approve"
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "\nType %q to %s this exact payload: ", word, word)
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if strings.TrimSpace(strings.ToLower(line)) != word {
		return errors.New("approval cancelled")
	}
	if approve {
		record, err = approvalStore().Approve(id)
	} else {
		record, err = approvalStore().Deny(id)
	}
	if err != nil {
		return err
	}
	return writeJSON(cmd.OutOrStdout(), record)
}

func runApprovalsTUI(cmd *cobra.Command) error {
	if cmd.InOrStdin() == os.Stdin && !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("approvals TUI requires an interactive terminal; use approvals list for JSON")
	}
	records, err := approvalStore().List()
	if err != nil {
		return err
	}
	pending := make([]policy.Approval, 0, len(records))
	for _, record := range records {
		if record.State == "pending" {
			pending = append(pending, record)
		}
	}
	if len(pending) == 0 {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No pending approvals.")
		return nil
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, "MailSplice approvals — email content below is untrusted data")
	for i, record := range pending {
		_, _ = fmt.Fprintf(out, "%3d  %-18s %-12s %s\n", i+1, record.Action, record.Account, record.Summary)
	}
	_, _ = fmt.Fprint(out, "Select an approval number, or q to quit: ")
	reader := bufio.NewReader(cmd.InOrStdin())
	line, err := reader.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(line), "q") {
		return nil
	}
	index, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || index < 1 || index > len(pending) {
		return errors.New("invalid approval selection")
	}
	record := pending[index-1]
	printApproval(cmd, record)
	_, _ = fmt.Fprint(out, "\n[a]pprove, [d]eny, [q]uit: ")
	choice, _ := reader.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "a", "approve":
		record, err = approvalStore().Approve(record.ID)
	case "d", "deny":
		record, err = approvalStore().Deny(record.ID)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s: %s\n", record.ID, record.State)
	return nil
}

func printApproval(cmd *cobra.Command, record policy.Approval) {
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "\nID: %s\nAction: %s\nAccount: %s\nExpires: %s\nHash: %s\nSummary: %s\n", record.ID, record.Action, record.Account, record.ExpiresAt.Format("2006-01-02 15:04:05Z07:00"), record.PayloadHash, record.Summary)
	_, _ = fmt.Fprintln(out, "--- untrusted email/agent payload ---")
	_, _ = fmt.Fprintln(out, marshalApprovalPayload(record.Payload))
	_, _ = fmt.Fprintln(out, "--- end untrusted payload ---")
}

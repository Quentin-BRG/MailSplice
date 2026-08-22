package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/Quentin-BRG/MailSplice/internal/config"
	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/olekukonko/tablewriter"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	var (
		configPath string
		account    string
		format     string
		mailbox    string
		limit      int
		since      string
		before     string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List messages from the selected account",
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return fmt.Errorf("limit must be >= 0")
			}
			if configPath == "" {
				configPath = config.DefaultPath()
			}

			cfg, err := loadConfigFunc(configPath)
			if err != nil {
				return err
			}

			selected, err := cfg.ResolveAccount(account)
			if err != nil {
				return err
			}

			drv, err := driverFactoryFunc(selected)
			if err != nil {
				return err
			}

			query := schema.SearchQuery{
				Mailbox: mailbox,
				Limit:   limit,
				Since:   since,
				Before:  before,
			}
			request := policy.Request{Action: policy.ActionList, Account: selected.Name, Payload: query, Summary: "list mailbox messages"}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			items, err := drv.List(cmd.Context(), query)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			for i := range items {
				items[i].Account = selected.Name
				items[i].QualifiedID = schema.QualifyID(selected.Name, items[i].ID)
				items[i].Trust = schema.UntrustedEmail()
			}
			err = writeMessageList(cmd.OutOrStdout(), items, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}

	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&mailbox, "mailbox", "", "mailbox override")
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum number of messages to list (0 means no limit)")
	cmd.Flags().StringVar(&since, "since", "", "only list messages on or after this RFC3339 timestamp")
	cmd.Flags().StringVar(&before, "before", "", "only list messages before this RFC3339 timestamp")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, table")
	return cmd
}

func writeMessageList(out io.Writer, items []schema.MessageMetaSummary, format string) error {
	switch format {
	case "", "json":
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(items)
	case "table":
		table := tablewriter.NewWriter(out)
		table.SetHeader([]string{"ID", "From", "Subject", "Date"})
		rows := make([][]string, 0, len(items))
		for _, item := range items {
			id := item.QualifiedID
			if id == "" {
				id = item.ID
			}
			rows = append(rows, []string{id, item.From, item.Subject, item.Date})
		}
		table.AppendBulk(rows)
		table.Render()
		return nil
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

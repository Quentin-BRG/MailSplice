package cmd

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/driver"
	"github.com/Quentin-BRG/MailSplice/pkg/parser"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/spf13/cobra"
)

func newGetCmd() *cobra.Command {
	var (
		configPath string
		account    string
		format     string
		output     string
		mkdir      bool
		overwrite  bool
		maxBytes   int64
	)

	cmd := &cobra.Command{
		Use:   "get [id]",
		Short: "Fetch and parse a message by id",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selectedAccount, messageID, err := resolveMessageTarget(configPath, account, args[0])
			if err != nil {
				return err
			}
			format = strings.ToLower(strings.TrimSpace(format))
			if format == "" {
				format = "json"
			}
			if format != "eml" && (strings.TrimSpace(output) != "" || mkdir || overwrite || maxBytes != defaultSaveMaxBytes) {
				return fmt.Errorf("--output, --mkdir, --overwrite, and --max-bytes require --format eml")
			}
			if maxBytes < 0 {
				return fmt.Errorf("--max-bytes cannot be negative")
			}

			drv, err := driverFactoryFunc(selectedAccount)
			if err != nil {
				return err
			}
			if format == "eml" {
				return saveRawMessage(cmd, drv, selectedAccount.Name, selectedAccount.Mailbox, messageID, output, mkdir, overwrite, maxBytes)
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
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, yaml, table, eml")
	cmd.Flags().StringVarP(&output, "output", "o", "", "EML destination file, directory, or - for raw stdout")
	cmd.Flags().BoolVar(&mkdir, "mkdir", false, "create missing EML destination directories")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "request replacement of an existing regular EML file")
	cmd.Flags().Int64Var(&maxBytes, "max-bytes", defaultSaveMaxBytes, "maximum raw EML bytes to write (0 means unlimited)")
	return cmd
}

func saveRawMessage(cmd *cobra.Command, drv driver.Driver, account, mailbox, messageID, output string, mkdir, overwrite bool, maxBytes int64) error {
	if strings.TrimSpace(output) == "" {
		output = "-"
	}
	intent, err := prepareSaveIntent(output, mkdir, overwrite)
	if err != nil {
		return err
	}
	action := policy.ActionMessageSave
	summary := "save raw RFC 822 message (including required message read)"
	if overwrite {
		action = policy.ActionMessageWrite
		summary = "overwrite file with raw RFC 822 message (including required message read)"
	}
	request := policy.Request{
		Action: action, Account: account, Summary: summary,
		Payload: map[string]string{
			"id": messageID, "mailbox": mailbox, "output": intent.Path,
			"output_is_directory": strconv.FormatBool(intent.Directory),
			"existing_sha256":     intent.ExistingSHA256,
			"mkdir":               strconv.FormatBool(mkdir), "overwrite": strconv.FormatBool(overwrite),
			"max_bytes": strconv.FormatInt(maxBytes, 10),
		},
	}
	permit, err := authorize(cmd, request)
	if err != nil {
		return err
	}
	raw, err := drv.FetchRaw(cmd.Context(), messageID)
	if err != nil {
		recordPolicyResult(request, permit, err)
		return err
	}
	if err := validateSaveSize(raw, maxBytes); err != nil {
		recordPolicyResult(request, permit, err)
		return err
	}
	target, err := finalizeSaveTarget(intent, defaultEMLFilename(messageID))
	if err != nil {
		recordPolicyResult(request, permit, err)
		return err
	}
	if target.Path == "-" {
		_, err = cmd.OutOrStdout().Write(raw)
		recordPolicyResult(request, permit, err)
		return err
	}
	if err = saveBytes(target, raw, mkdir, overwrite); err != nil {
		recordPolicyResult(request, permit, err)
		return err
	}
	result := schema.MessageSaveResult{
		OK: true, Status: "saved", Account: account,
		QualifiedID: schema.QualifyID(account, messageID), Path: target.Path,
		SizeBytes: int64(len(raw)), SHA256: hashBytes(raw), Overwritten: target.Exists,
		Trust: schema.UntrustedEmail(),
	}
	err = writeJSON(cmd.OutOrStdout(), result)
	recordPolicyResult(request, permit, err)
	return err
}

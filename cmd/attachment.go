package cmd

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Quentin-BRG/MailSplice/internal/policy"
	"github.com/Quentin-BRG/MailSplice/pkg/parser"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/olekukonko/tablewriter"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func newAttachmentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attachment",
		Short: "List and save embedded MIME attachments",
	}
	cmd.AddCommand(newAttachmentListCmd())
	cmd.AddCommand(newAttachmentSaveCmd())
	return cmd
}

func newAttachmentListCmd() *cobra.Command {
	var (
		configPath string
		account    string
		format     string
	)
	cmd := &cobra.Command{
		Use:   "list [id]",
		Short: "List embedded MIME parts and detect external attachment links",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, messageID, err := resolveMessageTarget(configPath, account, args[0])
			if err != nil {
				return err
			}
			drv, err := driverFactoryFunc(selected)
			if err != nil {
				return err
			}

			request := policy.Request{
				Action:  policy.ActionAttachmentList,
				Account: selected.Name,
				Payload: map[string]string{"id": messageID, "mailbox": selected.Mailbox},
				Summary: "list message attachments",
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
			inspection, err := parser.InspectAttachments(raw)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}

			result := schema.AttachmentListResult{
				OK:            true,
				Status:        "listed",
				Account:       selected.Name,
				QualifiedID:   schema.QualifyID(selected.Name, messageID),
				Trust:         schema.UntrustedEmail(),
				Attachments:   describeAttachments(inspection.Attachments),
				ExternalLinks: externalAttachmentLinks(inspection.Actions, inspection.ExternalResources...),
			}
			err = writeAttachmentList(cmd.OutOrStdout(), result, format)
			recordPolicyResult(request, permit, err)
			return err
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&format, "format", "json", "output format: json, yaml, table")
	return cmd
}

func newAttachmentSaveCmd() *cobra.Command {
	var (
		configPath string
		account    string
		partID     string
		output     string
		mkdir      bool
		overwrite  bool
		maxBytes   int64
	)
	cmd := &cobra.Command{
		Use:   "save [id]",
		Short: "Save one decoded embedded MIME part",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			partID = strings.TrimSpace(partID)
			if partID == "" {
				return fmt.Errorf("--part-id is required")
			}
			if maxBytes < 0 {
				return fmt.Errorf("--max-bytes cannot be negative")
			}
			selected, messageID, err := resolveMessageTarget(configPath, account, args[0])
			if err != nil {
				return err
			}
			intent, err := prepareSaveIntent(output, mkdir, overwrite)
			if err != nil {
				return err
			}

			action := policy.ActionAttachmentSave
			summary := "save message attachment (including required message read)"
			if overwrite {
				action = policy.ActionAttachmentWrite
				summary = "overwrite file with message attachment (including required message read)"
			}
			request := policy.Request{
				Action:  action,
				Account: selected.Name,
				Payload: map[string]string{
					"id": messageID, "mailbox": selected.Mailbox, "part_id": partID,
					"output": intent.Path, "output_is_directory": strconv.FormatBool(intent.Directory),
					"existing_sha256": intent.ExistingSHA256,
					"mkdir":           strconv.FormatBool(mkdir), "overwrite": strconv.FormatBool(overwrite),
					"max_bytes": strconv.FormatInt(maxBytes, 10),
				},
				Summary: summary,
			}
			permit, err := authorize(cmd, request)
			if err != nil {
				return err
			}
			drv, err := driverFactoryFunc(selected)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			raw, err := drv.FetchRaw(cmd.Context(), messageID)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			attachment, err := parser.ExtractInboundAttachment(raw, partID)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			if err := validateSaveSize(attachment.Content, maxBytes); err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}

			detectedType := detectedContentType(attachment.Content)
			filename := suggestedAttachmentFilename(attachment.Metadata.Filename, partID, attachment.Metadata.ContentType)
			target, err := finalizeSaveTarget(intent, filename)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}

			if target.Path == "-" {
				_, err = cmd.OutOrStdout().Write(attachment.Content)
				recordPolicyResult(request, permit, err)
				return err
			}
			err = saveBytes(target, attachment.Content, mkdir, overwrite)
			if err != nil {
				recordPolicyResult(request, permit, err)
				return err
			}
			result := schema.AttachmentSaveResult{
				OK: true, Status: "saved", Account: selected.Name,
				QualifiedID: schema.QualifyID(selected.Name, messageID), PartID: partID,
				Path: target.Path, Filename: attachment.Metadata.Filename,
				ContentType: attachment.Metadata.ContentType, DetectedContentType: detectedType,
				SizeBytes: int64(len(attachment.Content)), SHA256: hashBytes(attachment.Content),
				Inline: attachment.Metadata.Inline, Overwritten: target.Exists, Trust: schema.UntrustedEmail(),
			}
			err = writeJSON(cmd.OutOrStdout(), result)
			recordPolicyResult(request, permit, err)
			return err
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "", "config file path")
	cmd.Flags().StringVar(&account, "account", "", "account name override")
	cmd.Flags().StringVar(&partID, "part-id", "", "MIME part_id returned by attachment list")
	cmd.Flags().StringVarP(&output, "output", "o", "", "destination file, directory, or - for raw stdout")
	cmd.Flags().BoolVar(&mkdir, "mkdir", false, "create missing destination directories")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "request replacement of an existing regular file")
	cmd.Flags().Int64Var(&maxBytes, "max-bytes", defaultSaveMaxBytes, "maximum decoded bytes to write (0 means unlimited)")
	return cmd
}

func describeAttachments(attachments []parser.ExtractedAttachment) []schema.AttachmentDescriptor {
	result := make([]schema.AttachmentDescriptor, 0, len(attachments))
	for _, attachment := range attachments {
		metadata := attachment.Metadata
		kind := "other"
		if metadata.Inline {
			kind = "inline"
		} else if metadata.Disposition == "attachment" || metadata.Filename != "" {
			kind = "attachment"
		}
		result = append(result, schema.AttachmentDescriptor{
			PartID: metadata.PartID, Kind: kind, Filename: metadata.Filename,
			ContentType: metadata.ContentType, DetectedContentType: detectedContentType(attachment.Content),
			SizeBytes: int64(len(attachment.Content)), Disposition: metadata.Disposition,
			ContentID: metadata.ContentID, Inline: metadata.Inline, Downloadable: true,
		})
	}
	return result
}

func detectedContentType(content []byte) string {
	if len(content) == 0 {
		return "application/octet-stream"
	}
	return http.DetectContentType(content)
}

func externalAttachmentLinks(actions []schema.Action, detected ...schema.ExternalAttachmentLink) []schema.ExternalAttachmentLink {
	seen := make(map[string]bool)
	result := make([]schema.ExternalAttachmentLink, 0, len(detected))
	for _, link := range detected {
		url := strings.TrimSpace(link.URL)
		if url == "" || seen[url] {
			continue
		}
		seen[url] = true
		link.URL = url
		link.Downloadable = false
		result = append(result, link)
	}
	for _, action := range actions {
		if action.Type != "view_attachment" && action.Type != "download_attachment" {
			continue
		}
		url := strings.TrimSpace(action.URL)
		if url == "" || seen[url] {
			continue
		}
		seen[url] = true
		result = append(result, schema.ExternalAttachmentLink{
			Kind: "external_link", Label: action.Label, URL: url, Downloadable: false,
			Reason: "external resource is not embedded in the email",
		})
	}
	return result
}

func writeAttachmentList(out io.Writer, result schema.AttachmentListResult, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return writeJSON(out, result)
	case "yaml":
		data, err := yaml.Marshal(result)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		return err
	case "table":
		table := tablewriter.NewWriter(out)
		table.SetHeader([]string{"Part ID", "Kind", "Filename", "Type", "Bytes", "Downloadable"})
		for _, attachment := range result.Attachments {
			table.Append([]string{attachment.PartID, attachment.Kind, attachment.Filename, attachment.ContentType, strconv.FormatInt(attachment.SizeBytes, 10), strconv.FormatBool(attachment.Downloadable)})
		}
		for _, link := range result.ExternalLinks {
			table.Append([]string{"", link.Kind, link.Label, link.URL, "", "false"})
		}
		table.Render()
		return nil
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

func defaultEMLFilename(messageID string) string {
	base := strings.TrimSpace(messageID)
	if base == "" {
		return "message.eml"
	}
	base = strings.Trim(base, "<>")
	if strings.EqualFold(filepath.Ext(base), ".eml") {
		return sanitizeAttachmentFilename(base)
	}
	return sanitizeAttachmentFilename(base + ".eml")
}

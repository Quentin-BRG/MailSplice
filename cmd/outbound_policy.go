package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Quentin-BRG/MailSplice/pkg/composer"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
)

type outboundAttachmentFingerprint struct {
	Name        string `json:"name,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
}

type outboundPolicyPayload struct {
	Operation   string                          `json:"operation"`
	Draft       any                             `json:"draft"`
	Attachments []outboundAttachmentFingerprint `json:"attachment_fingerprints,omitempty"`
}

// buildOutboundPolicyPayload hashes attachment bytes in addition to the JSON
// draft. The approval therefore follows the actual recipients, content,
// headers and attachment contents instead of trusting mutable file paths.
func buildOutboundPolicyPayload(operation string, draft any, attachments []schema.Attachment) (outboundPolicyPayload, error) {
	payload := outboundPolicyPayload{Operation: strings.TrimSpace(operation), Draft: draft}
	for _, attachment := range attachments {
		path := strings.TrimSpace(attachment.Path)
		if path == "" {
			return outboundPolicyPayload{}, fmt.Errorf("attachment path is required")
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return outboundPolicyPayload{}, fmt.Errorf("read attachment %s for approval: %w", path, err)
		}
		hash := sha256.Sum256(content)
		payload.Attachments = append(payload.Attachments, outboundAttachmentFingerprint{
			Name: strings.TrimSpace(attachment.Name), ContentType: strings.TrimSpace(attachment.ContentType),
			Path: path, Size: int64(len(content)), SHA256: hex.EncodeToString(hash[:]),
		})
	}
	return payload, nil
}

func composeDraftForPolicy(operation string, draft schema.DraftMessage) ([]byte, string, outboundPolicyPayload, error) {
	before, err := buildOutboundPolicyPayload(operation, draft, draft.Attachments)
	if err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	raw, messageID, err := composer.ComposeDraft(draft)
	if err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	if err := verifyOutboundAttachmentsUnchanged(before, operation, draft, draft.Attachments); err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	return raw, messageID, before, nil
}

func composeReplyForPolicy(operation string, draft schema.ReplyDraft) ([]byte, string, outboundPolicyPayload, error) {
	before, err := buildOutboundPolicyPayload(operation, draft, draft.Attachments)
	if err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	raw, messageID, err := composer.ComposeReply(draft)
	if err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	if err := verifyOutboundAttachmentsUnchanged(before, operation, draft, draft.Attachments); err != nil {
		return nil, "", outboundPolicyPayload{}, err
	}
	return raw, messageID, before, nil
}

func verifyOutboundAttachmentsUnchanged(before outboundPolicyPayload, operation string, draft any, attachments []schema.Attachment) error {
	after, err := buildOutboundPolicyPayload(operation, draft, attachments)
	if err != nil {
		return err
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return err
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return err
	}
	if !bytes.Equal(beforeJSON, afterJSON) {
		return fmt.Errorf("outbound payload changed while MIME was being composed; retry from a stable draft")
	}
	return nil
}

func normalizeReplyTarget(cliAccount string, draft *schema.ReplyDraft) error {
	if draft == nil || strings.TrimSpace(draft.ReplyToID) == "" {
		return nil
	}
	qualifiedAccount, rawID, qualified, err := schema.ParseQualifiedID(draft.ReplyToID)
	if err != nil {
		return err
	}
	if !qualified {
		return nil
	}
	if value := strings.TrimSpace(cliAccount); value != "" && value != qualifiedAccount {
		return fmt.Errorf("qualified message belongs to account %s, not %s", qualifiedAccount, value)
	}
	if value := strings.TrimSpace(draft.Account); value != "" && value != qualifiedAccount {
		return fmt.Errorf("qualified message belongs to account %s, not %s", qualifiedAccount, value)
	}
	draft.Account = qualifiedAccount
	draft.ReplyToID = rawID
	return nil
}

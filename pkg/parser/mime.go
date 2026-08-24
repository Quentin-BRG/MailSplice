package parser

import (
	"bytes"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/Quentin-BRG/MailSplice/pkg/schema"
	"github.com/jhillyerd/enmime"
)

var ErrAttachmentNotFound = errors.New("attachment part not found")

// ExtractedAttachment pairs safe-to-serialize metadata with the decoded MIME
// bytes. Content is deliberately excluded from JSON and YAML serialization.
type ExtractedAttachment struct {
	Metadata schema.InboundAttachment `json:"metadata" yaml:"metadata"`
	Content  []byte                   `json:"-" yaml:"-"`
}

// AttachmentInspection contains the attachment-facing view of one RFC 822
// message produced from a single MIME parse.
type AttachmentInspection struct {
	Attachments       []ExtractedAttachment
	Actions           []schema.Action
	ExternalResources []schema.ExternalAttachmentLink
}

func readEnvelope(raw []byte) (*enmime.Envelope, error) {
	return enmime.ReadEnvelope(bytes.NewReader(raw))
}

func selectBody(env *enmime.Envelope) (format string, body string, html string) {
	if strings.TrimSpace(env.HTML) != "" {
		return "html", env.HTML, env.HTML
	}

	return "text", env.Text, ""
}

func populateMeta(env *enmime.Envelope) schema.MessageMeta {
	meta := schema.MessageMeta{
		Subject:         env.GetHeader("Subject"),
		MessageID:       env.GetHeader("Message-ID"),
		InReplyTo:       env.GetHeader("In-Reply-To"),
		ListUnsubscribe: splitHeaderLinks(env.GetHeader("List-Unsubscribe")),
		AutoSubmitted:   strings.TrimSpace(env.GetHeader("Auto-Submitted")) != "",
	}

	if date, err := env.Date(); err == nil {
		meta.Date = date.UTC().Format("2006-01-02T15:04:05Z")
	}

	if refs := parseReferences(env.GetHeader("References")); len(refs) > 0 {
		meta.References = refs
	}

	if addrs, err := env.AddressList("From"); err == nil && len(addrs) > 0 {
		meta.From = convertAddress(addrs[0])
	}

	if addrs, err := env.AddressList("To"); err == nil {
		meta.To = convertAddresses(addrs)
	}

	return meta
}

func convertAddress(addr *mail.Address) *schema.Address {
	if addr == nil {
		return nil
	}

	return &schema.Address{
		Name:    addr.Name,
		Address: addr.Address,
	}
}

func convertAddresses(addrs []*mail.Address) []schema.Address {
	out := make([]schema.Address, 0, len(addrs))
	for _, addr := range addrs {
		if addr == nil {
			continue
		}
		out = append(out, schema.Address{
			Name:    addr.Name,
			Address: addr.Address,
		})
	}
	return out
}

func parseReferences(header string) []string {
	fields := strings.Fields(header)
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		trimmed := strings.TrimSpace(field)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func extractReportAbuseTargets(env *enmime.Envelope) []string {
	if env == nil {
		return nil
	}

	var targets []string
	for _, header := range []string{"X-Report-Abuse-To", "Report-Abuse", "X-Complaints-To"} {
		for _, value := range splitHeaderLinks(env.GetHeader(header)) {
			if strings.TrimSpace(value) != "" {
				targets = append(targets, value)
			}
		}
	}

	return targets
}

func extractInboundAttachments(env *enmime.Envelope) []schema.InboundAttachment {
	parts := inboundParts(env)
	attachments := make([]schema.InboundAttachment, 0, len(parts))
	for _, part := range parts {
		attachments = append(attachments, inboundAttachmentMetadata(part))
	}
	return attachments
}

func extractedInboundAttachments(env *enmime.Envelope) []ExtractedAttachment {
	parts := inboundParts(env)
	attachments := make([]ExtractedAttachment, 0, len(parts))
	for _, part := range parts {
		attachments = append(attachments, ExtractedAttachment{
			Metadata: inboundAttachmentMetadata(part),
			Content:  part.Content,
		})
	}
	return attachments
}

// ExtractInboundAttachments returns every decoded non-body MIME part in stable
// PartID order. Callers must continue to treat all metadata and bytes as
// untrusted email content.
func ExtractInboundAttachments(raw []byte) ([]ExtractedAttachment, error) {
	env, err := readEnvelope(raw)
	if err != nil {
		return nil, err
	}
	return extractedInboundAttachments(env), nil
}

// InspectAttachments parses a message once and returns decoded MIME parts,
// attachment-like actions, and remote resources without fetching any URL.
func InspectAttachments(raw []byte) (AttachmentInspection, error) {
	env, err := readEnvelope(raw)
	if err != nil {
		return AttachmentInspection{}, err
	}
	meta := populateMeta(env)
	return AttachmentInspection{
		Attachments:       extractedInboundAttachments(env),
		Actions:           extractActions(meta, env.HTML, extractReportAbuseTargets(env)...),
		ExternalResources: extractExternalResourcesFromHTML(env.HTML),
	}, nil
}

// ExtractInboundAttachment returns the exact decoded bytes for one MIME PartID.
func ExtractInboundAttachment(raw []byte, partID string) (ExtractedAttachment, error) {
	partID = strings.TrimSpace(partID)
	if partID == "" {
		return ExtractedAttachment{}, errors.New("attachment part_id is required")
	}
	attachments, err := ExtractInboundAttachments(raw)
	if err != nil {
		return ExtractedAttachment{}, err
	}
	for _, attachment := range attachments {
		if attachment.Metadata.PartID == partID {
			return attachment, nil
		}
	}
	return ExtractedAttachment{}, fmt.Errorf("%w: %s", ErrAttachmentNotFound, partID)
}

// ExtractExternalResources reports remote images referenced by the HTML body.
// It never performs a network request and never marks the resource as directly
// downloadable by MailSplice.
func ExtractExternalResources(raw []byte) ([]schema.ExternalAttachmentLink, error) {
	env, err := readEnvelope(raw)
	if err != nil {
		return nil, err
	}
	return extractExternalResourcesFromHTML(env.HTML), nil
}

func extractExternalResourcesFromHTML(htmlBody string) []schema.ExternalAttachmentLink {
	if strings.TrimSpace(htmlBody) == "" {
		return []schema.ExternalAttachmentLink{}
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(htmlBody))
	if err != nil {
		return []schema.ExternalAttachmentLink{}
	}
	seen := map[string]bool{}
	result := make([]schema.ExternalAttachmentLink, 0)
	appendResource := func(resource schema.ExternalAttachmentLink) {
		if resource.URL == "" || seen[resource.URL] {
			return
		}
		seen[resource.URL] = true
		resource.Downloadable = false
		result = append(result, resource)
	}
	doc.Find("img[src]").Each(func(_ int, selection *goquery.Selection) {
		source := strings.TrimSpace(getAttr(selection, "src"))
		lower := strings.ToLower(source)
		if source == "" || (!strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://")) {
			return
		}
		label := strings.TrimSpace(getAttr(selection, "alt"))
		if label == "" {
			label = strings.TrimSpace(getAttr(selection, "title"))
		}
		appendResource(schema.ExternalAttachmentLink{
			Kind: "remote_image", Label: label, URL: source, Downloadable: false,
			Reason: "remote image is referenced by the email but not embedded in it",
		})
	})
	doc.Find("a[href]").Each(func(_ int, selection *goquery.Selection) {
		target := strings.TrimSpace(getAttr(selection, "href"))
		if !isCloudFileURL(target) {
			return
		}
		appendResource(schema.ExternalAttachmentLink{
			Kind: "cloud_link", Label: strings.TrimSpace(selection.Text()), URL: target,
			Reason: "cloud-hosted file is linked by the email but not embedded in it",
		})
	})
	return result
}

func isCloudFileURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed == nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, domain := range []string{
		"drive.google.com", "docs.google.com", "1drv.ms", "onedrive.live.com",
		"sharepoint.com", "dropbox.com",
	} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func inboundParts(env *enmime.Envelope) []*enmime.Part {
	if env == nil {
		return nil
	}
	parts := make([]*enmime.Part, 0, len(env.Attachments)+len(env.Inlines)+len(env.OtherParts))
	seen := map[*enmime.Part]struct{}{}
	for _, group := range [][]*enmime.Part{env.Attachments, env.Inlines, env.OtherParts} {
		for _, part := range group {
			if part == nil {
				continue
			}
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			parts = append(parts, part)
		}
	}

	sort.SliceStable(parts, func(i, j int) bool {
		return parts[i].PartID < parts[j].PartID
	})
	return parts
}

func inboundAttachmentMetadata(part *enmime.Part) schema.InboundAttachment {
	disposition := strings.ToLower(strings.TrimSpace(part.Disposition))
	contentID := strings.Trim(strings.TrimSpace(part.ContentID), "<>")
	return schema.InboundAttachment{
		PartID:      strings.TrimSpace(part.PartID),
		Filename:    strings.TrimSpace(part.FileName),
		ContentType: strings.ToLower(strings.TrimSpace(part.ContentType)),
		SizeBytes:   int64(len(part.Content)),
		Disposition: disposition,
		ContentID:   contentID,
		Inline:      disposition == "inline" || (disposition == "" && contentID != ""),
	}
}

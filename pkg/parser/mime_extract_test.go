package parser

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestExtractInboundAttachmentReturnsDecodedBytes(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/emails/mime_attachment.eml")
	if err != nil {
		t.Fatal(err)
	}
	attachment, err := ExtractInboundAttachment(raw, "2")
	if err != nil {
		t.Fatal(err)
	}
	if attachment.Metadata.Filename != "invoice-2026-042.pdf" {
		t.Fatalf("unexpected filename: %q", attachment.Metadata.Filename)
	}
	if !bytes.Equal(attachment.Content, []byte("%PDF-1.4\ninvoice\n%%EOF\n")) {
		t.Fatalf("unexpected decoded bytes: %q", attachment.Content)
	}
}

func TestExtractInboundAttachmentRejectsUnknownPart(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/emails/mime_attachment.eml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = ExtractInboundAttachment(raw, "404")
	if !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("expected ErrAttachmentNotFound, got %v", err)
	}
}

func TestExtractExternalResourcesDetectsRemoteImagesWithoutFetching(t *testing.T) {
	raw := []byte("From: sender@example.com\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n" +
		`<img src="cid:embedded"><img alt="Chart" src="https://cdn.example/chart.png"><img src="https://cdn.example/chart.png">` +
		`<a href="https://drive.google.com/file/d/123">Drive report</a><a href="https://example.com/not-cloud">Other</a>`)
	resources, err := ExtractExternalResources(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 2 || resources[0].Kind != "remote_image" || resources[0].Downloadable || resources[0].Label != "Chart" {
		t.Fatalf("unexpected resources: %+v", resources)
	}
	if resources[1].Kind != "cloud_link" || resources[1].Downloadable || resources[1].Label != "Drive report" {
		t.Fatalf("unexpected cloud resource: %+v", resources[1])
	}
}

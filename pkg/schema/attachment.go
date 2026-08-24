package schema

// AttachmentDescriptor is the agent-facing description of one embedded MIME
// part. Filename and MIME metadata are untrusted email data.
type AttachmentDescriptor struct {
	PartID              string `json:"part_id" yaml:"part_id"`
	Kind                string `json:"kind" yaml:"kind"`
	Filename            string `json:"filename,omitempty" yaml:"filename,omitempty"`
	ContentType         string `json:"content_type,omitempty" yaml:"content_type,omitempty"`
	DetectedContentType string `json:"detected_content_type,omitempty" yaml:"detected_content_type,omitempty"`
	SizeBytes           int64  `json:"size_bytes" yaml:"size_bytes"`
	Disposition         string `json:"disposition,omitempty" yaml:"disposition,omitempty"`
	ContentID           string `json:"content_id,omitempty" yaml:"content_id,omitempty"`
	Inline              bool   `json:"inline,omitempty" yaml:"inline,omitempty"`
	Downloadable        bool   `json:"downloadable" yaml:"downloadable"`
}

type ExternalAttachmentLink struct {
	Kind         string `json:"kind" yaml:"kind"`
	Label        string `json:"label,omitempty" yaml:"label,omitempty"`
	URL          string `json:"url" yaml:"url"`
	Downloadable bool   `json:"downloadable" yaml:"downloadable"`
	Reason       string `json:"reason" yaml:"reason"`
}

type AttachmentListResult struct {
	OK            bool                     `json:"ok" yaml:"ok"`
	Status        string                   `json:"status" yaml:"status"`
	Account       string                   `json:"account" yaml:"account"`
	QualifiedID   string                   `json:"qualified_id" yaml:"qualified_id"`
	Trust         *TrustBoundary           `json:"trust" yaml:"trust"`
	Attachments   []AttachmentDescriptor   `json:"attachments" yaml:"attachments"`
	ExternalLinks []ExternalAttachmentLink `json:"external_links" yaml:"external_links"`
}

type AttachmentSaveResult struct {
	OK                  bool           `json:"ok" yaml:"ok"`
	Status              string         `json:"status" yaml:"status"`
	Account             string         `json:"account" yaml:"account"`
	QualifiedID         string         `json:"qualified_id" yaml:"qualified_id"`
	PartID              string         `json:"part_id" yaml:"part_id"`
	Path                string         `json:"path" yaml:"path"`
	Filename            string         `json:"filename,omitempty" yaml:"filename,omitempty"`
	ContentType         string         `json:"content_type,omitempty" yaml:"content_type,omitempty"`
	DetectedContentType string         `json:"detected_content_type,omitempty" yaml:"detected_content_type,omitempty"`
	SizeBytes           int64          `json:"size_bytes" yaml:"size_bytes"`
	SHA256              string         `json:"sha256" yaml:"sha256"`
	Inline              bool           `json:"inline,omitempty" yaml:"inline,omitempty"`
	Overwritten         bool           `json:"overwritten" yaml:"overwritten"`
	Trust               *TrustBoundary `json:"trust" yaml:"trust"`
}

type MessageSaveResult struct {
	OK          bool           `json:"ok" yaml:"ok"`
	Status      string         `json:"status" yaml:"status"`
	Account     string         `json:"account" yaml:"account"`
	QualifiedID string         `json:"qualified_id" yaml:"qualified_id"`
	Path        string         `json:"path" yaml:"path"`
	SizeBytes   int64          `json:"size_bytes" yaml:"size_bytes"`
	SHA256      string         `json:"sha256" yaml:"sha256"`
	Overwritten bool           `json:"overwritten" yaml:"overwritten"`
	Trust       *TrustBoundary `json:"trust" yaml:"trust"`
}

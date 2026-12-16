package agentuse

type CreateServerExportRequest struct {
	IncludeAttachments bool `json:"include_attachments"`
}

type ServerExport struct {
	Phase              string `json:"phase"`
	PhaseCurrent       int64  `json:"phase_current"`
	PhaseTotal         int64  `json:"phase_total"`
	UpdatedAt          int64  `json:"updated_at"`
	ID                 string `json:"id"`
	RequestedBy        string `json:"requested_by"`
	IncludeAttachments bool   `json:"include_attachments"`
	Status             string `json:"status"`
	CreatedAt          int64  `json:"created_at"`
	CompletedAt        *int64 `json:"completed_at,omitempty"`
	SizeBytes          int64  `json:"size_bytes"`
	SHA256             string `json:"sha256"`
	RowCount           int64  `json:"row_count"`
	FileCount          int64  `json:"file_count"`
	Error              string `json:"error"`
}

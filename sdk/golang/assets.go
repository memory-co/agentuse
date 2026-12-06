package agentuse

type Asset struct {
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Kind           string `json:"kind" enum:"artifact"`
	Name           string `json:"name"`
	Owner          string `json:"owner"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
	Filename       string `json:"filename"`
	CurrentVersion int64  `json:"current_version"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type CreateAsset struct {
	Kind           string `json:"kind" enum:"artifact"`
	Name           string `json:"name,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
}

type AssetVersion struct {
	ID           string `json:"id"`
	Version      int64  `json:"version"`
	Filename     string `json:"filename"`
	ContentType  string `json:"content_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	CreatedBy    string `json:"created_by"`
	CreatedAt    int64  `json:"created_at"`
	DownloadPath string `json:"download_path"`
}

// AssetReference and CreateAssetReference retain the names used by existing SDK callers.
type AssetReference = Asset
type CreateAssetReference = CreateAsset

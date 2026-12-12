package agentuse

type Asset struct {
	AccessRole     string `json:"access_role,omitempty" enum:"owner,editor,user,viewer" gorm:"-"`
	Shared         bool   `json:"shared,omitempty" gorm:"-"`
	Code           string `json:"code,omitempty"`
	ID             string `json:"id"`
	WorkspaceID    string `json:"workspace_id"`
	Kind           string `json:"kind" enum:"file,skill,database,timeseries,repository"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Visibility     string `json:"visibility" enum:"private,workspace"`
	Owner          string `json:"owner"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
	Filename       string `json:"filename"`
	CurrentVersion int64  `json:"current_version"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type CreateAsset struct {
	Kind           string `json:"kind" enum:"file"`
	Name           string `json:"name,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
}

type AssetVersion struct {
	Code         string `json:"code,omitempty"`
	AssetID      string `json:"asset_id"`
	Kind         string `json:"kind" enum:"file,skill,database,timeseries,repository"`
	Name         string `json:"name"`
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

type AssetUpload struct {
	Access      []AccessGrant
	Code        string
	Kind        string
	Name        string
	Description string
	Visibility  string
	Filename    string
}

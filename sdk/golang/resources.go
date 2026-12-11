package agentuse

type SkillRef struct {
	SkillID        string `json:"skill_id"`
	SkillVersionID string `json:"skill_version_id"`
}
type SkillVersion struct {
	WorkspaceID  string `json:"workspace_id,omitempty"`
	ID           string `json:"id"`
	SkillID      string `json:"skill_id"`
	Version      int    `json:"version"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	PackagePath  string `json:"package_path,omitempty"`
	SHA256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	DownloadPath string `json:"download_path"`
	CreatedAt    int64  `json:"created_at"`
}
type Skill struct {
	WorkspaceID      string       `json:"workspace_id,omitempty"`
	ID               string       `json:"id"`
	UserID           string       `json:"user_id"`
	CurrentVersionID string       `json:"current_version_id"`
	CurrentVersion   SkillVersion `json:"current_version"`
	CreatedAt        int64        `json:"created_at"`
	UpdatedAt        int64        `json:"updated_at"`
	DeletedAt        *int64       `json:"deleted_at,omitempty"`
}
type AgentRuntime struct {
	DeviceID string `json:"device_id"`
	Harness  string `json:"harness"`
	Model    string `json:"model,omitempty"`
}

type AgentConfig struct {
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Manager      AgentRuntime   `json:"manager"`
	Executors    []AgentRuntime `json:"executors"`
	Instructions string         `json:"instructions"`
	Skills       []SkillRef     `json:"skills"`
}
type AgentVersion struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	ID          string `json:"id"`
	AgentID     string `json:"agent_id"`
	Version     int    `json:"version"`
	AgentConfig
	CreatedAt int64 `json:"created_at"`
}
type PublishAgentVersionRequest struct {
	BaseVersionID string `json:"base_version_id"`
	AgentConfig
}

// CompleteMessage is shared conversation context, not a new task or native message.
type CompleteMessage struct {
	AuthorRoundSeq int64        `json:"author_round_seq,omitempty"`
	ID             string       `json:"id"`
	Seq            int64        `json:"seq"`
	AuthorRole     string       `json:"author_role" enum:"user,agent,child_conversation"`
	AuthorID       string       `json:"author_id"`
	Text           string       `json:"text"`
	ToAgentIDs     []string     `json:"to_agent_ids,omitempty"`
	ToUserIDs      []string     `json:"to_user_ids,omitempty"`
	Attachments    []Attachment `json:"attachments,omitempty"`
}
type MessageContext struct {
	CompleteMessages []CompleteMessage `json:"complete_messages"`
}

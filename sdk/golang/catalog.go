package agentuse

type TokenActivity struct {
	Day    int64  `json:"day"`
	Input  *int64 `json:"input_tokens" nullable:"true"`
	Output *int64 `json:"output_tokens" nullable:"true"`
}

type ExploreOverview struct {
	Conversations map[string]int64 `json:"conversations"`
	Activity      []TokenActivity  `json:"activity" nullable:"false"`
}

type ModelUsage struct {
	Model      string   `json:"model"`
	Harness    string   `json:"harness"`
	Runs       int64    `json:"runs"`
	Failures   int64    `json:"failures"`
	LastFailed int64    `json:"last_failed,omitempty"`
	Mine       bool     `json:"mine"`
	Agents     []string `json:"agents" nullable:"false"`
	Usage      RunUsage `json:"usage"`
}

type AssetReference struct {
	ID             string `json:"id"`
	Kind           string `json:"kind" enum:"repository,artifact"`
	Name           string `json:"name"`
	Owner          string `json:"owner"`
	URL            string `json:"url,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
	Filename       string `json:"filename,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

type CreateAssetReference struct {
	Kind           string `json:"kind" enum:"repository,artifact"`
	Name           string `json:"name"`
	URL            string `json:"url,omitempty"`
	ConversationID string `json:"conversation_id,omitempty"`
	AttachmentID   string `json:"attachment_id,omitempty"`
}

type IssueView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Owner     string `json:"owner"`
	Public    bool   `json:"public"`
	Scope     string `json:"scope" enum:"all,mine,participating"`
	Status    string `json:"status" enum:"all,open,closed"`
	Layout    string `json:"layout" enum:"list,board"`
	Execution string `json:"execution,omitempty" enum:"waiting"`
}

type SaveIssueView struct {
	Name      string `json:"name"`
	Public    bool   `json:"public"`
	Scope     string `json:"scope" enum:"all,mine,participating"`
	Status    string `json:"status" enum:"all,open,closed"`
	Layout    string `json:"layout" enum:"list,board"`
	Execution string `json:"execution,omitempty" enum:"waiting"`
}

// NavigationView stores ordered destination IDs for a single presentation.
type NavigationView struct {
	Items []string `json:"items" nullable:"false"`
}

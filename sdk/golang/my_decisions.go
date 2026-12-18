package agentuse

type PersonalDecision struct {
	WorkspaceID   string   `json:"workspace_id"`
	WorkspaceName string   `json:"workspace_name"`
	Title         string   `json:"title"`
	Question      Question `json:"question"`
}
type PersonalDecisions struct {
	Total int64              `json:"total"`
	Items []PersonalDecision `json:"items"`
}

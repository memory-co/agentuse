package agentuse

import "encoding/json"

const (
	ViewKindIssue      = "issue"
	ViewKindNavigation = "navigation"
)

type View struct {
	Kind   string          `json:"kind" enum:"issue,navigation"`
	Key    string          `json:"key"`
	Owner  string          `json:"owner"`
	Name   string          `json:"name"`
	Public bool            `json:"public"`
	Config json.RawMessage `json:"config"`
}

type SaveView struct {
	Kind   string          `json:"kind" enum:"issue,navigation"`
	Key    string          `json:"key,omitempty"`
	Name   string          `json:"name,omitempty"`
	Public bool            `json:"public,omitempty"`
	Config json.RawMessage `json:"config"`
}

type IssueViewConfig struct {
	Scope     string `json:"scope" enum:"all,mine,participating"`
	Status    string `json:"status" enum:"all,open,closed"`
	Layout    string `json:"layout" enum:"list,board"`
	Execution string `json:"execution,omitempty" enum:"waiting"`
}

type NavigationViewConfig struct {
	Items []string `json:"items" nullable:"false"`
}

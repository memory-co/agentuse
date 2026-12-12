package agentuse

import (
	"encoding/json"
	"strings"

	"github.com/memory-co/agentuse/internal/identity"
)

const (
	ViewKindIssue      = "issue"
	ViewKindAgent      = "agent"
	ViewKindNavigation = "navigation"
)

type View struct {
	Kind   string          `json:"kind" enum:"issue,agent,navigation"`
	Key    string          `json:"key"`
	Owner  string          `json:"owner"`
	Name   string          `json:"name"`
	Public bool            `json:"public"`
	Config json.RawMessage `json:"config"`
}

type SaveView struct {
	Kind   string          `json:"kind" enum:"issue,agent,navigation"`
	Key    string          `json:"key,omitempty"`
	Name   string          `json:"name,omitempty"`
	Public bool            `json:"public,omitempty"`
	Config json.RawMessage `json:"config"`
}

// The stored view kind determines which filter fields are valid on update.
type UpdateViewFilters struct {
	Filters json.RawMessage `json:"filters"`
}

type AgentViewConfig struct {
	Filters AgentFilterGroups `json:"filters" nullable:"false"`
}

type AgentFilterCondition struct {
	Field string `json:"field" enum:"user_id,visibility,harness"`
	Value string `json:"value"`
}

// AgentFilterGroups match any group whose conditions all match.
type AgentFilterGroups [][]AgentFilterCondition

func (groups AgentFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, condition := range group {
			switch condition.Field {
			case "user_id":
				if !identity.ValidUserID(condition.Value) {
					return false
				}
			case "visibility":
				v := AgentVisibility(condition.Value)
				if v != AgentVisibilityPrivate && v != AgentVisibilityWorkspace {
					return false
				}
			case "harness":
				if condition.Value == "" || len(condition.Value) > 128 || strings.TrimSpace(condition.Value) != condition.Value || strings.ContainsRune(condition.Value, 0) {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

type IssueViewConfig struct {
	Layout  string            `json:"layout" enum:"list,board"`
	Filters IssueFilterGroups `json:"filters,omitempty" nullable:"false"`
	// Older clients may still submit these flat filters.
	Scope  string `json:"scope,omitempty" enum:"all,mine,participating"`
	Status string `json:"status,omitempty" enum:"all,open,closed"`
	IssuePeopleFilter
}

type IssueFilterCondition struct {
	Field string `json:"field" enum:"created_by,follower,status,tag"`
	Value string `json:"value"`
}

// IssueFilterGroups match any group whose conditions all match.
type IssueFilterGroups [][]IssueFilterCondition

func (groups IssueFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, condition := range group {
			switch condition.Field {
			case "created_by", "follower":
				if !identity.ValidUserID(condition.Value) {
					return false
				}
			case "tag":
				if !ValidItemTagID(condition.Value) {
					return false
				}
			case "status":
				if condition.Value != "open" && condition.Value != "closed" {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

type IssuePeopleFilter struct {
	CreatedBy      string `json:"created_by,omitempty" maxLength:"128"`
	Follower       string `json:"follower,omitempty" maxLength:"128"`
	MatchAnyPerson bool   `json:"match_any_person,omitempty"`
}

type NavigationViewConfig struct {
	Items []string `json:"items" nullable:"false"`
}

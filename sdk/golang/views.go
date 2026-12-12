package agentuse

import (
	"encoding/json"

	"github.com/memory-co/agentuse/internal/identity"
)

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

type UpdateIssueViewFilters struct {
	Filters IssueFilterGroups `json:"filters" nullable:"false"`
}

type IssueViewConfig struct {
	Layout  string            `json:"layout" enum:"list,board"`
	Filters IssueFilterGroups `json:"filters,omitempty" nullable:"false"`
	// Older clients may still submit these flat filters.
	Scope     string `json:"scope,omitempty" enum:"all,mine,participating"`
	Status    string `json:"status,omitempty" enum:"all,open,closed"`
	Execution string `json:"execution,omitempty" enum:"waiting"`
	IssuePeopleFilter
}

type IssueFilterCondition struct {
	Field string `json:"field" enum:"created_by,follower,conversation_member,status,execution,tag"`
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
			case "created_by", "follower", "conversation_member":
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
			case "execution":
				if condition.Value != "waiting" {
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
	CreatedBy          string `json:"created_by,omitempty" maxLength:"128"`
	Follower           string `json:"follower,omitempty" maxLength:"128"`
	ConversationMember string `json:"conversation_member,omitempty" maxLength:"128"`
	MatchAnyPerson     bool   `json:"match_any_person,omitempty"`
}

type NavigationViewConfig struct {
	Items []string `json:"items" nullable:"false"`
}

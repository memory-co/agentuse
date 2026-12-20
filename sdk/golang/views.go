package agentuse

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/memory-co/agentuse/internal/identity"
)

const (
	ViewKindDecision   = "decision"
	ViewKindItem       = "item"
	ViewKindAgent      = "agent"
	ViewKindDevice     = "device"
	ViewKindNode       = "node"
	ViewKindAsset      = "asset"
	ViewKindPage       = "page"
	ViewKindNavigation = "navigation"
)

type View struct {
	Category string          `json:"category,omitempty" maxLength:"32"`
	Kind     string          `json:"kind" enum:"item,agent,asset,device,node,page,decision,navigation"`
	Key      string          `json:"key"`
	Owner    string          `json:"owner"`
	Name     string          `json:"name"`
	Public   bool            `json:"public"`
	Config   json.RawMessage `json:"config"`
}

type SaveView struct {
	Category string          `json:"category,omitempty" maxLength:"32"`
	Kind     string          `json:"kind" enum:"item,agent,asset,device,node,page,decision,navigation"`
	Key      string          `json:"key,omitempty"`
	Name     string          `json:"name,omitempty"`
	Public   bool            `json:"public,omitempty"`
	Config   json.RawMessage `json:"config"`
}

// The stored view kind determines which filter fields are valid on update.
type UpdateViewFilters struct {
	Filters json.RawMessage `json:"filters"`
}

type PageViewConfig struct {
	Filters PageFilterGroups `json:"filters" nullable:"false"`
}

type PageFilterCondition struct {
	Field string `json:"field" enum:"owner,access,status"`
	Value string `json:"value"`
}

type PageFilterGroups [][]PageFilterCondition

func (groups PageFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, c := range group {
			switch c.Field {
			case "owner":
				if !identity.ValidUserID(c.Value) {
					return false
				}
			case "access":
				if c.Value != "private" && c.Value != "shared" && c.Value != "namespace" {
					return false
				}
			case "status":
				if c.Value != "published" && c.Value != "draft" {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

type AssetViewConfig struct {
	Filters AssetFilterGroups `json:"filters" nullable:"false"`
}

type AssetFilterCondition struct {
	Field string `json:"field" enum:"kind,owner,access"`
	Value string `json:"value"`
}

// AssetFilterGroups match any group whose conditions all match.
type AssetFilterGroups [][]AssetFilterCondition

func (groups AssetFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, c := range group {
			switch c.Field {
			case "kind":
				switch c.Value {
				case "file", "skill", "database", "timeseries", "repository":
				default:
					return false
				}
			case "owner":
				if !identity.ValidUserID(c.Value) {
					return false
				}
			case "access":
				switch c.Value {
				case "namespace", "private", "shared", "conversation":
				default:
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

var nodeProvider = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

type NodeViewConfig struct {
	Filters NodeFilterGroups `json:"filters" nullable:"false"`
}

type NodeFilterCondition struct {
	Field string `json:"field" enum:"type,management,provider,status,user_id,access"`
	Value string `json:"value"`
}

type NodeFilterGroups [][]NodeFilterCondition

func (groups NodeFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, c := range group {
			switch c.Field {
			case "type":
				if c.Value != "machine" && c.Value != "container" && c.Value != "process" {
					return false
				}
			case "management":
				if c.Value != "observed" && c.Value != "managed" {
					return false
				}
			case "status", "user_id", "access":
				if !(DeviceFilterGroups{{{Field: c.Field, Value: c.Value}}}).Valid() {
					return false
				}
			case "provider":
				if !nodeProvider.MatchString(c.Value) {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

type DeviceViewConfig struct {
	Filters DeviceFilterGroups `json:"filters" nullable:"false"`
}

type DeviceFilterCondition struct {
	Field string `json:"field" enum:"status,user_id,access"`
	Value string `json:"value"`
}

type DeviceFilterGroups [][]DeviceFilterCondition

func (groups DeviceFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, c := range group {
			switch c.Field {
			case "status":
				if c.Value != DevicePending && c.Value != DeviceOnline && c.Value != DeviceOffline {
					return false
				}
			case "user_id":
				if !identity.ValidUserID(c.Value) {
					return false
				}
			case "access":
				if c.Value != "namespace" && c.Value != "private" && c.Value != "shared" {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

type AgentViewConfig struct {
	Filters AgentFilterGroups `json:"filters" nullable:"false"`
}

type AgentFilterCondition struct {
	Field string `json:"field" enum:"user_id,access,harness"`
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
			case "access":
				v := condition.Value
				if v != "private" && v != "namespace" && v != "shared" {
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

type ItemViewConfig struct {
	Layout  string           `json:"layout" enum:"list,board"`
	Filters ItemFilterGroups `json:"filters,omitempty" nullable:"false"`
	// Older clients may still submit these flat filters.
	Scope  string `json:"scope,omitempty" enum:"all,mine,participating"`
	Status string `json:"status,omitempty" enum:"all,open,closed"`
	ItemPeopleFilter
}

type ItemFilterCondition struct {
	Field string `json:"field" enum:"created_by,follower,status,tag"`
	Value string `json:"value"`
}

// ItemFilterGroups match any group whose conditions all match.
type ItemFilterGroups [][]ItemFilterCondition

func (groups ItemFilterGroups) Valid() bool {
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

type ItemPeopleFilter struct {
	CreatedBy      string `json:"created_by,omitempty" maxLength:"128"`
	Follower       string `json:"follower,omitempty" maxLength:"128"`
	MatchAnyPerson bool   `json:"match_any_person,omitempty"`
}

type NavigationViewConfig struct {
	Items []string `json:"items" nullable:"false"`
}

type DecisionViewConfig struct {
	Filters DecisionFilterGroups `json:"filters" nullable:"false"`
}
type DecisionFilterCondition struct {
	Field string `json:"field" enum:"workspace_id,status"`
	Value string `json:"value"`
}
type DecisionFilterGroups [][]DecisionFilterCondition

func (groups DecisionFilterGroups) Valid() bool {
	for _, group := range groups {
		if len(group) == 0 {
			return false
		}
		for _, c := range group {
			switch c.Field {
			case "workspace_id":
				if strings.TrimSpace(c.Value) == "" || len(c.Value) > 128 {
					return false
				}
			case "status":
				if c.Value != "pending" && c.Value != "replied" {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}

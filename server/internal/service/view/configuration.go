package view

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/memory-co/agentuse/internal/identity"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

type viewKind struct {
	shareable bool
	defaults  map[string]any
	normalize func(key string, raw json.RawMessage) (json.RawMessage, error)
}

var desktopItems = []string{"explore", "issues", "agents", "devices", "models", "assets"}

var kinds = map[string]viewKind{
	sdk.ViewKindIssue: {shareable: true, normalize: issueConfig},
	sdk.ViewKindNavigation: {
		normalize: navigationConfig,
		defaults: map[string]any{
			"mobile":  sdk.NavigationViewConfig{Items: []string{"explore", "agents"}},
			"desktop": sdk.NavigationViewConfig{Items: desktopItems},
		},
	},
}

func issueConfig(_ string, raw json.RawMessage) (json.RawMessage, error) {
	var input sdk.IssueViewConfig
	if err := decodeConfig(raw, &input); err != nil ||
		(input.Scope != "" && input.Scope != "all" && input.Scope != "mine" && input.Scope != "participating") ||
		(input.Status != "all" && input.Status != "open" && input.Status != "closed") ||
		(input.Layout != "list" && input.Layout != "board") || (input.Execution != "" && input.Execution != "waiting") {
		return nil, ErrInvalid
	}
	for _, id := range []string{input.CreatedBy, input.Follower, input.ConversationMember} {
		if id != "" && !identity.ValidUserID(id) {
			return nil, ErrInvalid
		}
	}
	return json.Marshal(input)
}

func navigationConfig(key string, raw json.RawMessage) (json.RawMessage, error) {
	var input sdk.NavigationViewConfig
	if err := decodeConfig(raw, &input); err != nil ||
		input.Items == nil || len(input.Items) > len(desktopItems) ||
		(key == "desktop" && len(input.Items) != len(desktopItems)) {
		return nil, ErrInvalid
	}
	seen := make(map[string]bool, len(input.Items))
	for _, item := range input.Items {
		if seen[item] || !slices.Contains(desktopItems, item) {
			return nil, ErrInvalid
		}
		seen[item] = true
	}
	return json.Marshal(input)
}

func decodeConfig(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

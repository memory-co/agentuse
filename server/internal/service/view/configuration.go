package view

import (
	"bytes"
	"encoding/json"
	"slices"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

type viewKind struct {
	shareable bool
	defaults  map[string]any
	normalize func(key, owner string, raw json.RawMessage) (json.RawMessage, error)
}

var desktopItems = []string{"explore", "issues", "agents", "node", "models", "assets", "pages"}

var kinds = map[string]viewKind{
	sdk.ViewKindDecision: {normalize: listConfig[sdk.DecisionFilterGroups]},
	sdk.ViewKindIssue:    {shareable: true, normalize: issueConfig},
	sdk.ViewKindAgent:    {shareable: true, normalize: listConfig[sdk.AgentFilterGroups]},
	sdk.ViewKindNode:     {shareable: true, normalize: listConfig[sdk.NodeFilterGroups]},
	sdk.ViewKindDevice:   {shareable: true, normalize: listConfig[sdk.DeviceFilterGroups]},
	sdk.ViewKindPage:     {shareable: true, normalize: listConfig[sdk.PageFilterGroups]},
	sdk.ViewKindAsset:    {shareable: true, normalize: listConfig[sdk.AssetFilterGroups]},
	sdk.ViewKindNavigation: {
		normalize: navigationConfig,
		defaults: map[string]any{
			"mobile":  sdk.NavigationViewConfig{Items: []string{"explore", "agents"}},
			"desktop": sdk.NavigationViewConfig{Items: desktopItems},
		},
	},
}

// A filter-only view requires the filters array even when it is empty.
func listConfig[G interface{ Valid() bool }](_, _ string, raw json.RawMessage) (json.RawMessage, error) {
	var config struct {
		Filters *G `json:"filters"`
	}
	if err := decodeConfig(raw, &config); err != nil || config.Filters == nil || !(*config.Filters).Valid() {
		return nil, ErrInvalid
	}
	return json.Marshal(config)
}

func issueConfig(_, owner string, raw json.RawMessage) (json.RawMessage, error) {
	input, err := decodeIssueConfig(raw)
	if err != nil {
		return nil, err
	}
	filters := input.Filters
	if filters == nil {
		if input.Scope != "" && input.Scope != "all" && input.Scope != "mine" && input.Scope != "participating" {
			return nil, ErrInvalid
		}
		filters = expandIssueFilters(owner, input)
	}
	if !filters.Valid() {
		return nil, ErrInvalid
	}
	return json.Marshal(sdk.IssueViewConfig{Layout: input.Layout, Filters: filters})
}

func decodeIssueConfig(raw json.RawMessage) (sdk.IssueViewConfig, error) {
	var config sdk.IssueViewConfig
	if err := decodeConfig(raw, &config); err != nil || (config.Layout != "list" && config.Layout != "board") {
		return sdk.IssueViewConfig{}, ErrInvalid
	}
	return config, nil
}

func expandIssueFilters(owner string, input sdk.IssueViewConfig) sdk.IssueFilterGroups {
	if (input.Scope == "mine" || input.Scope == "participating") && input.CreatedBy == "" {
		input.CreatedBy = owner
	}
	if input.Scope == "participating" {
		if input.Follower == "" {
			input.Follower = owner
		}
		input.MatchAnyPerson = true
	}
	var people, common []sdk.IssueFilterCondition
	for _, condition := range []sdk.IssueFilterCondition{
		{Field: "created_by", Value: input.CreatedBy},
		{Field: "follower", Value: input.Follower},
	} {
		if condition.Value != "" {
			people = append(people, condition)
		}
	}
	if input.Status != "" && input.Status != "all" {
		common = append(common, sdk.IssueFilterCondition{Field: "status", Value: input.Status})
	}
	if input.MatchAnyPerson && len(people) > 1 {
		groups := make(sdk.IssueFilterGroups, 0, len(people))
		for _, person := range people {
			groups = append(groups, append([]sdk.IssueFilterCondition{person}, common...))
		}
		return groups
	}
	if len(people)+len(common) == 0 {
		return nil
	}
	return sdk.IssueFilterGroups{append(people, common...)}
}

func navigationConfig(key, _ string, raw json.RawMessage) (json.RawMessage, error) {
	var input sdk.NavigationViewConfig
	if err := decodeConfig(raw, &input); err != nil ||
		input.Items == nil || len(input.Items) > len(desktopItems) ||
		(key == "desktop" && len(input.Items) != len(desktopItems) && !(len(input.Items) == len(desktopItems)-1 && !slices.Contains(input.Items, "pages"))) {
		return nil, ErrInvalid
	}
	seen := make(map[string]bool, len(input.Items))
	for _, item := range input.Items {
		if seen[item] || !slices.Contains(desktopItems, item) {
			return nil, ErrInvalid
		}
		seen[item] = true
	}
	if key == "desktop" && !slices.Contains(input.Items, "pages") {
		input.Items = append(input.Items, "pages")
	}
	return json.Marshal(input)
}

func decodeConfig(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

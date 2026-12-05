// Package view owns saved issue views and personal navigation preferences.
package view

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalid = errors.New("invalid view configuration")

type Service struct{ DB *gorm.DB }

const navigationKind = "navigation"

var desktopItems = []string{"explore", "issues", "agents", "devices", "models", "assets"}

func defaultNavigation(surface string) ([]string, error) {
	switch surface {
	case "mobile":
		return []string{"explore", "agents"}, nil
	case "desktop":
		return slices.Clone(desktopItems), nil
	default:
		return nil, ErrInvalid
	}
}

func (s *Service) Navigation(ctx context.Context, userID, surface string) (sdk.NavigationView, error) {
	items, err := defaultNavigation(surface)
	if err != nil {
		return sdk.NavigationView{}, err
	}
	key := navigationRow(ctx, userID, surface)
	var row models.View
	err = s.DB.WithContext(ctx).Where(&key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sdk.NavigationView{Items: items}, nil
	}
	if err != nil {
		return sdk.NavigationView{}, err
	}
	var result sdk.NavigationView
	err = json.Unmarshal([]byte(row.Config), &result)
	return result, err
}

func (s *Service) SaveNavigation(ctx context.Context, userID, surface string, input sdk.NavigationView) (sdk.NavigationView, error) {
	if _, err := defaultNavigation(surface); err != nil {
		return sdk.NavigationView{}, err
	}
	if input.Items == nil || len(input.Items) > len(desktopItems) || (surface == "desktop" && len(input.Items) != len(desktopItems)) {
		return sdk.NavigationView{}, ErrInvalid
	}
	seen := make(map[string]bool, len(input.Items))
	for _, item := range input.Items {
		if seen[item] || !slices.Contains(desktopItems, item) {
			return sdk.NavigationView{}, ErrInvalid
		}
		seen[item] = true
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return sdk.NavigationView{}, err
	}
	row := navigationRow(ctx, userID, surface)
	row.Config = models.JSON(payload)
	err = s.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "kind"}, {Name: "owner"}, {Name: "view_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"config"}),
	}).Create(&row).Error
	return input, err
}

func navigationRow(ctx context.Context, userID, surface string) models.View {
	return models.View{WorkspaceID: workspace.ID(ctx), Kind: navigationKind, Owner: userID, ViewKey: surface}
}

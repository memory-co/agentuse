package view

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

const issueKind = "issue"

type issueConfig struct {
	Scope     string `json:"scope"`
	Status    string `json:"status"`
	Layout    string `json:"layout"`
	Execution string `json:"execution"`
}

func (s *Service) IssueViews(ctx context.Context, user sdk.User) ([]sdk.IssueView, error) {
	var rows []models.View
	if err := s.DB.WithContext(ctx).
		Where("workspace_id=? AND kind=? AND (owner=? OR public=?)", workspace.ID(ctx), issueKind, user.ID, true).
		Order("name,view_key").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]sdk.IssueView, 0, len(rows))
	for _, row := range rows {
		var config issueConfig
		if err := json.Unmarshal([]byte(row.Config), &config); err != nil {
			return nil, fmt.Errorf("decode issue view %q: %w", row.ViewKey, err)
		}
		result = append(result, sdk.IssueView{ID: row.ViewKey, Name: row.Name, Owner: row.Owner, Public: row.Public,
			Scope: config.Scope, Status: config.Status, Layout: config.Layout, Execution: config.Execution})
	}
	return result, nil
}

func (s *Service) SaveIssueView(ctx context.Context, user sdk.User, input sdk.SaveIssueView) (sdk.IssueView, error) {
	result := sdk.IssueView{ID: uuid.NewString(), Name: strings.TrimSpace(input.Name), Owner: user.ID, Public: input.Public, Scope: input.Scope, Status: input.Status, Layout: input.Layout, Execution: input.Execution}
	if result.Name == "" || utf8.RuneCountInString(result.Name) > 80 ||
		(result.Scope != "all" && result.Scope != "mine" && result.Scope != "participating") ||
		(result.Status != "all" && result.Status != "open" && result.Status != "closed") ||
		(result.Layout != "list" && result.Layout != "board") || (result.Execution != "" && result.Execution != "waiting") {
		return result, ErrInvalid
	}
	config, err := json.Marshal(issueConfig{Scope: result.Scope, Status: result.Status, Layout: result.Layout, Execution: result.Execution})
	if err != nil {
		return sdk.IssueView{}, err
	}
	row := models.View{WorkspaceID: workspace.ID(ctx), Kind: issueKind, Owner: user.ID, ViewKey: result.ID,
		Name: result.Name, Public: result.Public, Config: models.JSON(config)}
	return result, s.DB.WithContext(ctx).Create(&row).Error
}

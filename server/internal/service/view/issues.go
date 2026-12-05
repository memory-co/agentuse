package view

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func (s *Service) IssueViews(ctx context.Context, user sdk.User) ([]sdk.IssueView, error) {
	result := []sdk.IssueView{}
	err := s.DB.WithContext(ctx).Table("issue_views").Select("id,name,owner,public,scope,status,layout,execution").
		Where("workspace_id=? AND (owner=? OR public=?)", workspace.ID(ctx), user.ID, true).Order("name,id").Scan(&result).Error
	return result, err
}

func (s *Service) SaveIssueView(ctx context.Context, user sdk.User, input sdk.SaveIssueView) (sdk.IssueView, error) {
	result := sdk.IssueView{ID: uuid.NewString(), Name: strings.TrimSpace(input.Name), Owner: user.ID, Public: input.Public, Scope: input.Scope, Status: input.Status, Layout: input.Layout, Execution: input.Execution}
	if result.Name == "" || utf8.RuneCountInString(result.Name) > 80 ||
		(result.Scope != "all" && result.Scope != "mine" && result.Scope != "participating") ||
		(result.Status != "all" && result.Status != "open" && result.Status != "closed") ||
		(result.Layout != "list" && result.Layout != "board") || (result.Execution != "" && result.Execution != "waiting") {
		return result, ErrInvalid
	}
	row := models.IssueView{ID: result.ID, WorkspaceID: workspace.ID(ctx), Name: result.Name, Owner: user.ID, Public: result.Public, Scope: result.Scope, Status: result.Status, Layout: result.Layout, Execution: result.Execution}
	return result, s.DB.WithContext(ctx).Create(&row).Error
}

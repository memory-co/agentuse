package agent

import (
	"context"
	"errors"

	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func validateVisibility(visibility agentuse.AgentVisibility) error {
	if visibility != agentuse.AgentVisibilityPrivate && visibility != agentuse.AgentVisibilityWorkspace {
		return errors.New("visibility must be private or workspace")
	}
	return nil
}

func (s *Service) UpdateVisibility(ctx context.Context, user agentuse.User, id string, visibility agentuse.AgentVisibility) error {
	if err := validateVisibility(visibility); err != nil {
		return err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	a, err := s.managedAgent(ctx, tx, user, id)
	if err != nil || a.Visibility == visibility {
		return err
	}
	if _, err = database.Exec(ctx, tx, `UPDATE agents SET visibility=?,updated_at=? WHERE id=? AND workspace_id=?`, visibility, s.Now().Unix(), id, a.WorkspaceID); err != nil {
		return err
	}
	if err = tx.Commit().Error; err != nil {
		return err
	}
	// Both granting and revoking access invalidate the workspace's Agent list.
	s.publishChange(ctx, id, a.UserID, true)
	return nil
}

func (s *Service) publishChange(ctx context.Context, id, owner string, shared bool) {
	change := notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "agents", ID: id}
	if shared {
		s.Changes.PublishWorkspace(change)
		return
	}
	s.Changes.Publish(change, owner)
}

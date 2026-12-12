package agent

import (
	"context"
	"errors"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

func validateVisibility(visibility agentuse.AgentVisibility) error {
	if visibility != agentuse.AgentVisibilityPrivate && visibility != agentuse.AgentVisibilityWorkspace {
		return errors.New("visibility must be private or workspace")
	}
	return nil
}

func (s *Service) UpdateVisibility(ctx context.Context, u agentuse.User, id string, visibility agentuse.AgentVisibility) error {
	if err := validateVisibility(visibility); err != nil {
		return err
	}
	return s.Permissions.SetNamespace(ctx, u, permission.Agent, id, visibility == agentuse.AgentVisibilityWorkspace)
}

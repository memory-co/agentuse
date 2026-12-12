package conversation

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// ListCoordinationPlans is a read-only workspace view. Use the name pinned to
// each conversation, even after the agent publishes a new version.
func (s *Service) ListCoordinationPlans(ctx context.Context, u sdk.User, id string) ([]sdk.CoordinationPlan, error) {
	parent, err := s.GetConversation(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if parent.Mode != sdk.ConversationModeCollaborative || parent.ParentConversationID != "" {
		return nil, ErrConversationScope
	}
	plans := []sdk.CoordinationPlan{}
	err = s.DB.WithContext(ctx).Table("conversation_agent_bindings b").
		Select("b.agent_id, v.name AS agent_name, b.coordination_plan AS markdown").
		Joins("JOIN agent_versions v ON v.id=b.agent_version_id AND v.workspace_id=b.workspace_id AND v.agent_id=b.agent_id").
		Where("b.workspace_id=? AND b.conversation_id=? AND b.executor=0 AND b.coordination_plan<>''", workspace.ID(ctx), id).
		Order("b.agent_id").Scan(&plans).Error
	return plans, err
}

// CoordinationPlan reads the caller's plan or replaces it when markdown is supplied.
// The authenticated manager determines the binding, never an agent ID in the body.
func (s *Service) CoordinationPlan(ctx context.Context, source run.AgentSource, id string, markdown *string) (sdk.CoordinationPlan, error) {
	var out sdk.CoordinationPlan
	if source.ConversationID != id || source.RunID == "" {
		return out, ErrConversationScope
	}
	if markdown != nil && (len(*markdown) > sdk.MaxCoordinationPlanBytes || !utf8.ValidString(*markdown) || strings.ContainsRune(*markdown, 0)) {
		return out, errors.New("协调计划须为不超过 64 KiB 的 UTF-8 文本，且不能包含空字符")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = s.checkExecutionCredential(ctx, tx); err != nil {
		return out, err
	}
	parent, err := s.LookupConversation(ctx, tx, source.User, id)
	if err != nil {
		return out, err
	}
	version, _, err := s.managerVersion(ctx, tx, parent, source)
	if err != nil {
		return out, err
	}
	out.AgentID, out.AgentName = source.AgentID, version.Name
	binding := tx.WithContext(ctx).Model(&models.ConversationAgentBinding{}).
		Where("workspace_id=? AND conversation_id=? AND agent_id=? AND agent_version_id=? AND executor=0", workspace.ID(ctx), id, source.AgentID, version.ID)
	if markdown == nil {
		err = binding.Select("COALESCE(coordination_plan,'')").Row().Scan(&out.Markdown)
		return out, err
	}
	out.Markdown = *markdown
	if err = binding.Update("coordination_plan", *markdown).Error; err != nil {
		return out, err
	}
	if err = tx.Commit().Error; err != nil {
		return out, err
	}
	s.PublishConversationChange(ctx, parent, "coordination_plans")
	return out, nil
}

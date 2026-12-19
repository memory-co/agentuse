package conversation

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	runservice "github.com/memory-co/agentuse/server/internal/service/run"
)

func readBinding(ctx context.Context, tx *gorm.DB, conversation, agent string) (models.ConversationAgentBinding, error) {
	var binding models.ConversationAgentBinding
	err := tx.WithContext(ctx).Omit("CoordinationPlan").Take(&binding, "namespace=? AND conversation_id=? AND agent_id=?", workspace.ID(ctx), conversation, agent).Error
	return binding, err
}

func saveBinding(ctx context.Context, tx *gorm.DB, conversation, agent, version string, number int, runtime sdk.AgentRuntime) (models.ConversationAgentBinding, error) {
	binding := models.ConversationAgentBinding{
		Namespace: workspace.ID(ctx), ConversationID: conversation, AgentID: agent, AgentVersionID: version,
		Executor: number, DeviceID: runtime.DeviceID, Harness: runtime.Harness, Model: models.Text(runtime.Model),
	}
	written := tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "conversation_id"}, {Name: "agent_id"}}, DoNothing: true,
	}).Create(&binding)
	if written.Error != nil {
		return binding, written.Error
	}
	return readBinding(ctx, tx, conversation, agent)
}

func (s *Service) resolveBinding(ctx context.Context, tx *gorm.DB, ss sdk.Conversation, a sdk.Agent) (models.ConversationAgentBinding, error) {
	binding, err := readBinding(ctx, tx, ss.ID, a.ID)
	if err == nil {
		return binding, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return binding, err
	}
	if ss.ParentConversationID != "" {
		return binding, ErrConversationScope
	}
	if ss.Mode == sdk.ConversationModeCollaborative {
		return saveBinding(ctx, tx, ss.ID, a.ID, a.CurrentVersionID, 0, *a.Manager)
	}
	online, offline := []int{}, []int{}
	for i, runtime := range a.Executors {
		_, available, err := s.executorAvailability(ctx, tx, a.UserID, runtime)
		if errors.Is(err, clientservice.ErrRuntimeUnavailable) {
			continue
		}
		if err != nil {
			return binding, err
		}
		if available {
			online = append(online, i)
		} else {
			offline = append(offline, i)
		}
	}
	// Keep the normal device queue available when all eligible executors are offline.
	if len(online) == 0 {
		online = offline
	}
	if len(online) == 0 {
		return binding, fmt.Errorf("%w: no eligible executor for %s", clientservice.ErrRuntimeUnavailable, a.ID)
	}
	i := online[rand.IntN(len(online))]
	return saveBinding(ctx, tx, ss.ID, a.ID, a.CurrentVersionID, i+1, a.Executors[i])
}

func (s *Service) executorAvailability(ctx context.Context, tx *gorm.DB, owner string, runtime sdk.AgentRuntime) (string, bool, error) {
	if err := s.ClientService.CheckRuntime(ctx, tx, owner, runtime.DeviceID, runtime.Harness); err != nil {
		return "", false, err
	}
	var name, status string
	err := nodequery.Registered(tx).Select("name,client_status").Where("namespace=? AND client_id=?", workspace.ID(ctx), runtime.DeviceID).Row().Scan(&name, &status)
	return name, status == sdk.DeviceOnline, err
}

func (s *Service) managerVersion(ctx context.Context, tx *gorm.DB, from sdk.Conversation, source runservice.AgentSource) (sdk.AgentVersion, string, error) {
	if from.ParentConversationID != "" || from.Mode != sdk.ConversationModeCollaborative || from.ID != source.ConversationID {
		return sdk.AgentVersion{}, "", ErrConversationScope
	}
	binding, err := readBinding(ctx, tx, from.ID, source.AgentID)
	if err != nil {
		return sdk.AgentVersion{}, "", err
	}
	if binding.Executor != 0 || binding.AgentVersionID != source.AgentVersionID || binding.DeviceID != source.DeviceID {
		return sdk.AgentVersion{}, "", ErrConversationScope
	}
	a, err := database.CurrentAgent(ctx, tx, source.AgentID)
	if err != nil {
		return sdk.AgentVersion{}, "", err
	}
	allowed, err := s.Permissions.Can(ctx, tx, from.UserID, permission.Resource{Kind: permission.Agent, ID: a.ID, Owner: a.UserID}, permission.Use)
	if err != nil {
		return sdk.AgentVersion{}, "", err
	}
	if !allowed {
		return sdk.AgentVersion{}, "", ErrConversationScope
	}
	version, err := s.AgentService.ReadVersion(ctx, tx, binding.AgentVersionID)
	return version, a.UserID, err
}

func (s *Service) bindChildExecutor(ctx context.Context, tx *gorm.DB, parent, child sdk.Conversation, source runservice.AgentSource, number int) error {
	version, owner, err := s.managerVersion(ctx, tx, parent, source)
	if err != nil {
		return err
	}
	if number < 1 || number > len(version.Executors) {
		return fmt.Errorf("select an executor from the manager's Agent version")
	}
	runtime := version.Executors[number-1]
	_, online, err := s.executorAvailability(ctx, tx, owner, runtime)
	if err != nil {
		return err
	}
	if !online {
		return fmt.Errorf("%w: executor %d is offline", clientservice.ErrRuntimeUnavailable, number)
	}
	_, err = saveBinding(ctx, tx, child.ID, source.AgentID, version.ID, number, runtime)
	return err
}

// Executors lists the calling manager's executor pool and completed runs in this tree.
func (s *Service) Executors(ctx context.Context, source runservice.AgentSource, conversation string) ([]sdk.ConversationExecutor, error) {
	if conversation != source.ConversationID {
		return nil, ErrConversationScope
	}
	if err := s.checkExecutionCredential(ctx, s.DB); err != nil {
		return nil, err
	}
	parent, err := s.LookupConversation(ctx, s.DB, source.User, conversation)
	if err != nil {
		return nil, err
	}
	version, owner, err := s.managerVersion(ctx, s.DB, parent, source)
	if err != nil {
		return nil, err
	}
	out := make([]sdk.ConversationExecutor, len(version.Executors))
	for i, runtime := range version.Executors {
		name, online, err := s.executorAvailability(ctx, s.DB, owner, runtime)
		if err != nil && !errors.Is(err, clientservice.ErrRuntimeUnavailable) {
			return nil, err
		}
		out[i] = sdk.ConversationExecutor{Number: i + 1, DeviceName: name, Harness: runtime.Harness, Model: runtime.Model, Available: online}
	}
	var stats []struct {
		Executor                          int
		Completed, Failed, Seconds, Total int64
	}
	err = s.DB.WithContext(ctx).Table("v2_conversation_agent_bindings b").
		Select(`b.executor, SUM(CASE WHEN r.status='completed' THEN 1 ELSE 0 END) AS completed,
 SUM(CASE WHEN r.status IN ('failed','cancelled') THEN 1 ELSE 0 END) AS failed,
 SUM(r.updated_at-r.created_at) AS seconds,COUNT(*) AS total`).
		Joins("JOIN v2_conversations c ON c.id=b.conversation_id AND c.namespace=b.namespace").
		Joins("JOIN v2_runs r ON r.conversation_id=b.conversation_id AND r.agent_id=b.agent_id AND r.agent_version_id=b.agent_version_id").
		Where("c.parent_conversation_id=? AND b.namespace=? AND b.agent_id=? AND b.agent_version_id=?", conversation, workspace.ID(ctx), source.AgentID, version.ID).
		Where("r.status IN ('completed','failed','cancelled')").Group("b.executor").Scan(&stats).Error
	if err != nil {
		return nil, err
	}
	for _, stat := range stats {
		if stat.Executor >= 1 && stat.Executor <= len(out) {
			entry := &out[stat.Executor-1]
			entry.Completed, entry.Failed = stat.Completed, stat.Failed
			entry.AverageDurationSeconds = stat.Seconds / stat.Total
		}
	}
	return out, nil
}

package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// setMessageTargets freezes recipient routes on the message itself. It does not
// allocate a run or input, or create a second delivery business object.
func (s *Service) setMessageTargets(ctx context.Context, tx *gorm.DB, ss agentuse.Conversation, privateOwner, message string, agents []string, createItem bool) error {
	if err := s.checkExecutionCredential(ctx, tx); err != nil {
		return err
	}

	targets := map[string]run.MessageTarget{}
	for _, id := range agents {
		a, err := database.CurrentAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		allowed, err := s.Permissions.Can(ctx, tx, privateOwner, permission.Resource{Kind: permission.Agent, ID: id, Owner: a.UserID}, permission.Use)
		if err != nil {
			return err
		}
		if !allowed {
			return database.ErrNotFound
		}
		binding, err := s.resolveBinding(ctx, tx, ss, a)
		if err != nil {
			return err
		}
		if err = s.ClientService.CheckRuntime(ctx, tx, a.UserID, binding.DeviceID, binding.Harness); err != nil {
			return err
		}
		targets[id] = run.MessageTarget{CreateItem: createItem, AgentVersionID: binding.AgentVersionID, DeviceID: binding.DeviceID, Harness: binding.Harness, Model: string(binding.Model), AccessLimit: access.Limit(ctx)}
	}
	return s.saveMessageTargets(ctx, tx, message, targets)
}

func (s *Service) messageTargets(ctx context.Context, tx *gorm.DB, message string) (map[string]run.MessageTarget, error) {
	var raw string
	if err := tx.Model(&models.Message{}).Select("agent_targets").Where("namespace=? AND id=?", workspace.ID(ctx), message).Row().Scan(&raw); err != nil {
		return nil, err
	}
	targets := map[string]run.MessageTarget{}
	err := json.Unmarshal([]byte(raw), &targets)
	return targets, err
}

func (s *Service) saveMessageTargets(ctx context.Context, tx *gorm.DB, message string, targets map[string]run.MessageTarget) error {
	raw, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	return tx.Model(&models.Message{}).Where("id=?", message).Update("agent_targets", string(raw)).Error
}

// SaveMessageDispatch freezes the first transmitted envelope for identical replay.
func (s *Service) SaveMessageDispatch(ctx context.Context, tx *gorm.DB, message, agent string, dispatch protocol.ConversationMessage) error {
	targets, err := s.messageTargets(ctx, tx, message)
	if err != nil {
		return err
	}
	target, ok := targets[agent]
	if !ok {
		return database.ErrNotFound
	}
	if target.Dispatch != nil {
		return fmt.Errorf("message dispatch is already fixed")
	}
	if s.AccessSigner != nil {
		var keyHash string
		if err = nodequery.Registered(tx).Select("client_public_key_hash").Where("client_id=? AND namespace=? AND client_status<>?", target.DeviceID, workspace.ID(ctx), agentuse.DevicePending).Row().Scan(&keyHash); err != nil {
			return err
		}
		if !access.MatchesClientKey(ctx, keyHash) {
			return run.ErrAccess
		}
		prepare := s.PrepareTimeout
		if prepare <= 0 {
			prepare = 30 * time.Minute
		}
		window := s.AccessTimeout
		if window <= 0 {
			window = 24 * time.Hour
		}
		now := s.Now().Unix()
		limit := target.AccessLimit
		if limit == 0 {
			limit = now + int64((prepare+window)/time.Second)
		}
		claims, e := s.AccessSigner.Prepare(access.Claims{WorkspaceID: workspace.ID(ctx), DeviceID: target.DeviceID, PublicKeyHash: keyHash, ConversationID: dispatch.ConversationID, MessageID: message, AgentID: agent, AgentVersionID: target.AgentVersionID, BindBefore: min(now+int64(prepare/time.Second), limit), AccessLimit: limit})
		if e != nil {
			return e
		}
		target.AccessClaims = &claims
	}
	dispatch.Access = nil
	target.Dispatch = &dispatch
	targets[agent] = target
	return s.saveMessageTargets(ctx, tx, message, targets)
}

// SaveMessageError stores only a negative receipt. Successful acceptance is
// represented by run_inputs and clears any earlier uncertainty on the message.
func (s *Service) SaveMessageError(ctx context.Context, tx *gorm.DB, message, agent string, receipt *agentuse.MessageError) error {
	targets, err := s.messageTargets(ctx, tx, message)
	if err != nil {
		return err
	}
	target, ok := targets[agent]
	if !ok {
		return database.ErrNotFound
	}
	if receipt != nil && target.Error != nil && target.Error.Uncertain {
		receipt.Uncertain = true
	}
	target.Error = receipt
	targets[agent] = target
	return s.saveMessageTargets(ctx, tx, message, targets)
}

func (s *Service) RetireDeviceMessages(ctx context.Context, tx *gorm.DB, device, reason string) error {
	tq := database.MessageTargets(s.DB, "m", "t")

	var affected []struct {
		ID, ConversationID, AgentID string
		Dispatched                  bool
	}
	err := tx.Table(tq.From).Select("m.id,m.conversation_id," + tq.Key + " AS agent_id," + tq.Dispatched + " AS dispatched").
		Where(tq.ForDevice(device)).Where(tq.Pending).Scan(&affected).Error
	if err != nil {
		return err
	}
	conversations := map[string]bool{}
	for _, item := range affected {
		if err = s.SaveMessageError(ctx, tx, item.ID, item.AgentID, &agentuse.MessageError{Error: reason, Uncertain: item.Dispatched}); err != nil {
			return err
		}
		conversations[item.ConversationID] = true
	}
	for id := range conversations {
		if err = s.ProjectStatus(ctx, tx, id, s.Now().Unix()); err != nil {
			return err
		}
	}
	return nil
}

// NotifyDeviceConversations resolves execution ownership before publishing hints.
func (s *Service) NotifyDeviceConversations(ctx context.Context, id string) {
	tq := database.MessageTargets(s.DB, "m", "t")

	var ids []string
	if err := s.DB.WithContext(ctx).Table(tq.From).Where(tq.ForDevice(id)).Distinct("m.conversation_id").Pluck("m.conversation_id", &ids).Error; err != nil {
		return
	}
	for _, conversation := range ids {
		s.NotifyConversation(ctx, conversation)
	}
}

func (s *Service) checkExecutionCredential(ctx context.Context, q *gorm.DB) error {
	if token := access.Credential(ctx); token != "" {
		p, err := s.RunService.AccessForRequestIn(ctx, q, token)
		if err != nil || p.Preparing {
			return run.ErrAccess
		}
	}
	return nil
}

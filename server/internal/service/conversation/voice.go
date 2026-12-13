package conversation

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// RegisterVoiceCall pins the browser-authorized source before starting media.
// Never derive the actor or target agent from a replayed device frame.
func (s *Service) RegisterVoiceCall(ctx context.Context, id string, actor agentuse.User, source agentuse.Run, generation int64) error {
	return s.DB.WithContext(ctx).Create(&models.ConversationVoiceCall{
		ID: id, WorkspaceID: workspace.ID(ctx), ConversationID: source.ConversationID, UserID: actor.ID,
		DeviceID: source.DeviceID, Generation: generation, SourceRunID: source.ID, Messages: models.JSON("{}"),
	}).Error
}

// FinishVoiceCall is sent by the ordered event flusher after all accepted
// inputs have durable receipts. Closing a browser cannot revoke them early.
func (s *Service) FinishVoiceCall(ctx context.Context, id, device string, generation int64) error {
	return s.DB.WithContext(ctx).Where("workspace_id=? AND id=? AND device_id=? AND generation=?", workspace.ID(ctx), id, device, generation).Delete(&models.ConversationVoiceCall{}).Error
}

// BindVoiceTask freezes the dispatch and its idempotency key together.
// The native task has already been submitted, including on replay.
func (s *Service) BindVoiceTask(ctx context.Context, id, device string, generation int64, task protocol.Voice) (protocol.ConversationMessage, error) {
	var out protocol.ConversationMessage
	if uuid.Validate(id) != nil || uuid.Validate(task.InputID) != nil || uuid.Validate(task.RunID) != nil || len(task.Text) > 256<<10 {
		return out, ErrConversationScope
	}
	created := false
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		var call models.ConversationVoiceCall
		if err := tx.Where("workspace_id=? AND id=? AND device_id=? AND generation=?", workspace.ID(ctx), id, device, generation).Take(&call).Error; err != nil {
			return database.RecordError(err)
		}
		var actor agentuse.User
		if err := database.WorkspaceUsers(ctx, tx).Where("u.id=?", call.UserID).Take(&actor).Error; err != nil {
			return database.RecordError(err)
		}
		source, err := s.RunService.RunIn(ctx, tx, call.ConversationID, call.SourceRunID)
		if err != nil {
			return err
		}
		if source.DeviceID != device || source.SessionID != task.SessionID || source.Status != "completed" {
			return ErrConversationScope
		}
		c, err := s.lookupConversation(ctx, tx, actor, source.ConversationID, true)
		if err != nil {
			return err
		}
		if c.UserID != actor.ID {
			return ErrConversationOwner
		}
		var messages map[string]string
		if err = json.Unmarshal([]byte(call.Messages), &messages); err != nil {
			return err
		}
		if id := messages[task.InputID]; id != "" {
			targets, err := s.messageTargets(ctx, tx, id)
			if err != nil {
				return err
			}
			saved := targets[source.AgentID].Dispatch
			if saved == nil || saved.VoiceRunID != task.RunID || saved.VoiceInputID != task.InputID || saved.Content != task.Text {
				return ErrConversationScope
			}
			out = *saved
			return nil
		}
		reply, err := s.sendMessageTx(ctx, tx, actor, c, agentuse.MessageRequest{
			Prompt: task.Text, ToAgentIDs: []string{source.AgentID},
		}, nil, false)
		if err != nil {
			return err
		}
		targets, err := s.messageTargets(ctx, tx, reply.Message.ID)
		if err != nil {
			return err
		}
		t := targets[source.AgentID]
		if t.DeviceID != source.DeviceID || t.Harness != source.Harness || t.AgentVersionID != source.AgentVersionID {
			return ErrConversationScope
		}
		out = protocol.ConversationMessage{ConversationID: c.ID, MessageID: reply.Message.ID, Content: task.Text, AgentID: source.AgentID, AgentVersionID: source.AgentVersionID, Harness: source.Harness, Model: t.Model, HarnessRevision: source.HarnessRevision, ResumeSessionID: source.SessionID, VoiceRunID: task.RunID, VoiceInputID: task.InputID}
		if err = s.SaveMessageDispatch(ctx, tx, out.MessageID, out.AgentID, out); err != nil {
			return err
		}
		messages[task.InputID] = out.MessageID
		raw, err := json.Marshal(messages)
		if err != nil {
			return err
		}
		created = true
		return tx.Model(&call).Update("messages", models.JSON(raw)).Error
	})
	if err == nil && created {
		s.MessageCommitted(ctx, out.ConversationID)
	}
	return out, err
}

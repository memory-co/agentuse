package conversation

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
	runservice "github.com/memory-co/agentuse/server/internal/service/run"
)

// RegisterVoiceCall pins the browser-authorized source before starting media.
// Never derive the actor or target agent from a replayed device frame.
func (s *Service) RegisterVoiceCall(ctx context.Context, id string, actor agentuse.User, source agentuse.Run, keyHash string) error {
	return s.DB.WithContext(ctx).Create(&models.ConversationVoiceCall{
		ID: id, Namespace: workspace.ID(ctx), ConversationID: source.ConversationID, UserID: actor.ID,
		DeviceID: source.DeviceID, PublicKeyHash: keyHash, SourceRunID: source.ID, Messages: models.JSON("{}"),
	}).Error
}

// FinishVoiceCall is sent by the ordered event flusher after all accepted
// inputs have durable receipts. Closing a browser cannot revoke them early.
func (s *Service) FinishVoiceCall(ctx context.Context, id, device string, keyHash string) error {
	return voiceCallQuery(ctx, s.DB, id, device, keyHash).Delete(&models.ConversationVoiceCall{}).Error
}

// Check both the original call and the current registration. A reset revokes
// old peers and prevents the replacement peer from inheriting an open call.
func voiceCallQuery(ctx context.Context, tx *gorm.DB, id, device, keyHash string) *gorm.DB {
	current := nodequery.Registered(tx).Select("1").Where("namespace=? AND client_id=? AND client_public_key_hash=? AND client_status<>?", workspace.ID(ctx), device, keyHash, agentuse.DevicePending)
	return tx.WithContext(ctx).Where("namespace=? AND id=? AND device_id=? AND public_key_hash=?", workspace.ID(ctx), id, device, keyHash).Where("EXISTS (?)", current)
}

type voiceRoute struct {
	call         models.ConversationVoiceCall
	actor        agentuse.User
	source       agentuse.Run
	conversation agentuse.Conversation
}

func (s *Service) voiceRoute(ctx context.Context, tx *gorm.DB, id, device string, keyHash string, session string) (voiceRoute, error) {
	var route voiceRoute
	call := &route.call
	if err := voiceCallQuery(ctx, tx, id, device, keyHash).Take(call).Error; err != nil {
		return route, database.RecordError(err)
	}
	var actor agentuse.User
	if err := database.WorkspaceUsers(ctx, tx).Where("u.id=?", call.UserID).Take(&actor).Error; err != nil {
		return route, database.RecordError(err)
	}
	source, err := s.RunService.RunIn(ctx, tx, call.ConversationID, call.SourceRunID)
	if err != nil {
		return route, err
	}
	if source.DeviceID != device || source.SessionID != session || source.Status != "completed" {
		return route, ErrConversationScope
	}
	c, err := s.lookupConversation(ctx, tx, actor, source.ConversationID, true)
	if err != nil {
		return route, err
	}
	if c.UserID != actor.ID {
		return route, ErrConversationOwner
	}

	route.actor, route.source, route.conversation = actor, source, c
	return route, nil
}

// RecordVoiceTranscript commits one final utterance without dispatching an input.
// The immutable journal offset identifies retransmissions, even for identical speech.
func (s *Service) RecordVoiceTranscript(ctx context.Context, id, device string, keyHash string, v protocol.Voice) error {
	if uuid.Validate(id) != nil || v.Seq < 0 || v.SessionID == "" || (v.Role != "user" && v.Role != "assistant") || len(v.Text) > 256<<10 || !utf8.ValidString(v.Text) || strings.TrimSpace(v.Text) == "" {
		return ErrConversationScope
	}
	item := strconv.FormatInt(v.Seq, 10)
	// Older clients only send live frames.
	if v.Seq == 0 {
		item = uuid.NewString()
	}
	var changed string
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		route, err := s.voiceRoute(ctx, tx, id, device, keyHash, v.SessionID)
		if err != nil {
			return err
		}
		var author *runservice.AgentSource
		role := agentuse.RoleUserMsg
		if v.Role == "assistant" {
			author = &runservice.AgentSource{AgentID: route.source.AgentID, AgentVersionID: route.source.AgentVersionID}
			role = agentuse.RoleAgentMsg
		}
		var existing models.Message
		q := tx.Select("author_role", "content").Where("conversation_id=? AND voice_call_id=? AND voice_item_id=?", route.conversation.ID, id, item).Limit(1).Find(&existing)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected > 0 {
			if existing.AuthorRole != role || string(existing.Content) != v.Text {
				return ErrConversationScope
			}
			return nil
		}
		_, err = s.sendMessageTx(ctx, tx, route.actor, route.conversation, agentuse.MessageRequest{Prompt: v.Text}, author,
			messageOrigin{voiceCallID: id, voiceItemID: item})
		if err != nil {
			return err
		}
		changed = route.conversation.ID
		return nil
	})
	if err == nil && changed != "" {
		s.NotifyConversation(ctx, changed)
	}
	return err
}

// BindVoiceTask freezes the dispatch and its idempotency key together.
// The native task has already been submitted, including on replay.
func (s *Service) BindVoiceTask(ctx context.Context, id, device string, keyHash string, task protocol.Voice) (protocol.ConversationMessage, error) {
	var out protocol.ConversationMessage
	if uuid.Validate(id) != nil || uuid.Validate(task.InputID) != nil || uuid.Validate(task.RunID) != nil || len(task.Text) > 256<<10 {
		return out, ErrConversationScope
	}
	created := false
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		route, err := s.voiceRoute(ctx, tx, id, device, keyHash, task.SessionID)
		if err != nil {
			return err
		}
		call, actor, source, c := route.call, route.actor, route.source, route.conversation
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
		}, nil, messageOrigin{voiceCallID: id, voiceItemID: task.InputID})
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

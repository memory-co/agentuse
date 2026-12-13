package conversation

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// Conversation orchestration consumes execution facts in the same transaction.
// The run projection only knows this consumer interface, never message storage.
func (s *Service) ReportClientEvent(ctx context.Context, device string, envelope protocol.ClientEvent) error {
	return s.RunService.ApplyClientEvent(ctx, device, envelope, conversationEvents{s})
}

type conversationEvents struct{ service *Service }

func detailOnly(event run.ExecutionFacts) bool {
	return event.Type == "log" || event.Type == "message" || protocol.IsProcessEvent(event.Type)
}

func (c conversationEvents) Applied(ctx context.Context, tx *gorm.DB, envelope protocol.ClientEvent, event run.ExecutionFacts, completed *agentuse.Run) error {
	if detailOnly(event) {
		return nil
	}
	s := c.service
	if completed != nil {
		conversation, err := s.LookupConversation(ctx, tx, agentuse.User{Role: agentuse.RoleAdmin}, completed.ConversationID)
		if err != nil {
			return err
		}
		if len(event.DeferredQuestions) > 0 || (event.Status == "cancelled" && conversation.ParentConversationID == "") {
			return s.ProjectStatus(ctx, tx, envelope.ConversationID, s.Now().Unix())
		}
		var author string
		if err := tx.Model(&models.Message{}).Select("COALESCE(author_user_id,'')").Where("id=?", completed.FirstMessageID).Row().Scan(&author); err != nil {
			return err
		}
		toUsers := []string{}
		if author != "" {
			toUsers = append(toUsers, author)
		}
		recipients, _ := json.Marshal(toUsers)
		text := event.Output
		if text == "" && event.Error != nil {
			text = *event.Error
		}
		if text == "" && event.Status == "cancelled" {
			text = "The execution was cancelled."
		}
		if text == "" && event.Status == "failed" {
			text = "The execution failed."
		}
		message, err := s.insertMessage(ctx, tx, completed.ConversationID, agentuse.RoleAgentMsg, text, s.Now().Unix())
		if err != nil {
			return err
		}
		if err = s.attachRunOutputs(ctx, tx, *completed, message.ID); err != nil {
			return err
		}
		if err = tx.Model(&models.Message{}).Where("id=?", message.ID).Updates(map[string]any{
			"author_agent_id": completed.AgentID, "author_agent_version_id": completed.AgentVersionID,
			"reply_to_message_id": completed.FirstMessageID, "to_user_ids": string(recipients),
		}).Error; err != nil {
			return err
		}
		if err = s.RunService.LinkRunReply(ctx, tx, completed.ID, message.ID); err != nil {
			return err
		}
		if err := s.recordInboxMessage(ctx, tx, conversation, message); err != nil {
			return err
		}
	}
	return s.ProjectStatus(ctx, tx, envelope.ConversationID, s.Now().Unix())
}

func (c conversationEvents) Committed(ctx context.Context, conversation string, event run.ExecutionFacts) {
	s := c.service
	s.notifyConversation(ctx, conversation, detailOnly(event))
	if event.Type == "result" {
		if err := s.ReconcileRoundNotifications(ctx); err != nil {
			s.Log.Printf("round notification pending for %s: %v", conversation, err)
		}
		if record, err := s.GetConversation(ctx, agentuse.User{Role: agentuse.RoleAdmin}, conversation); err == nil {
			s.PublishConversationChange(ctx, record, "attachments")
		}
	}
}

package conversation

import (
	"context"
	"encoding/json"

	"github.com/memory-co/agentuse/server/internal/database"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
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
		if event.Status == "cancelled" && conversation.ParentConversationID == "" {
			return s.ProjectStatus(ctx, tx, envelope.ConversationID, s.Now().Unix())
		}
		var author string
		if err := database.Row(ctx, tx, `SELECT COALESCE(author_user_id,'') FROM messages WHERE id=?`, completed.FirstMessageID).Scan(&author); err != nil {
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
		if _, err = database.Exec(ctx, tx, `UPDATE messages SET author_agent_id=?,author_agent_version_id=?,reply_to_message_id=?,to_user_ids=? WHERE id=?`, completed.AgentID, completed.AgentVersionID, completed.FirstMessageID, string(recipients), message.ID); err != nil {
			return err
		}
		if err = s.RunService.LinkRunReply(ctx, tx, completed.ID, message.ID); err != nil {
			return err
		}
		if err := s.recordInboxMessage(ctx, tx, message); err != nil {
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

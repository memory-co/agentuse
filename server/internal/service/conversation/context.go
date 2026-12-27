package conversation

import (
	"context"
	"fmt"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/run"
)

// CompleteMessages renders only the history missing from this actual local
// session. No new cursor/table: accepted message targets are the boundary.
func (s *Service) CompleteMessages(ctx context.Context, device, conversation, message, agent, localSession string) (agentuse.MessageContext, error) {
	out := agentuse.MessageContext{CompleteMessages: []agentuse.CompleteMessage{}}
	if localSession == "" || len(localSession) > 128 {
		return out, fmt.Errorf("session_id required")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	p, err := s.RunService.DispatchedTarget(ctx, tx, device, conversation, message, agent)
	if err != nil {
		return out, err
	}
	// A known local address cannot be borrowed from another conversation/version.
	if err := run.CheckSessionRoute(tx, device, localSession, conversation, agent, p.AgentVersionID); err != nil {
		return out, err
	}
	var current, after int64
	if err = tx.Model(&models.Message{}).Select("seq").Where("id=? AND conversation_id=?", message, conversation).Row().Scan(&current); err != nil {
		return out, err
	}
	err = tx.Table("v2_run_inputs i").Joins("JOIN v2_runs r ON r.id=i.run_id").Joins("JOIN v2_messages m ON m.id=i.message_id").
		Where("r.conversation_id=? AND r.agent_id=? AND r.agent_version_id=? AND r.device_id=? AND r.session_id=?", conversation, agent, p.AgentVersionID, device, localSession).
		Where("m.seq<?", current).Select("COALESCE(MAX(m.seq),0)").Scan(&after).Error
	if err != nil {
		return out, err
	}
	messages, err := readMessages(messageQuery(ctx, tx, conversation).Where("seq>? AND seq<?", after, current).
		Where("v2_messages.source<>?", "voice_task").
		Where("NOT EXISTS(SELECT 1 FROM v2_runs r WHERE r.result_message_id=v2_messages.id AND r.device_id=? AND r.session_id=?)", device, localSession))
	if err != nil {
		return out, err
	}
	for _, m := range messages {
		authorRole, authorID := m.AuthorRole, m.AuthorUserID
		if m.AuthorRole == agentuse.RoleAgentMsg {
			authorID = m.AuthorAgentID
		} else if m.AuthorRole == agentuse.RoleExternalMsg {
			authorID = m.ExternalSenderID
		} else if m.AuthorRole == agentuse.RoleChildConversationMsg {
			authorID = m.AuthorConversationID
		}
		out.CompleteMessages = append(out.CompleteMessages, agentuse.CompleteMessage{ID: m.ID, Seq: m.Seq, AuthorRole: authorRole, AuthorID: authorID, AuthorRoundSeq: m.AuthorRoundSeq, Text: m.Content, ToAgentIDs: m.ToAgentIDs, ToUserIDs: m.ToUserIDs, Attachments: m.Attachments})
	}
	return out, nil
}

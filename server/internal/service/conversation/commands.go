package conversation

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	runservice "github.com/memory-co/agentuse/server/internal/service/run"
)

func (s *Service) CreateConversation(ctx context.Context, u agentuse.User, parent, title string, input string, toAgentIDs, toUserIDs []string, mode string, executor int, source *runservice.AgentSource) (agentuse.Conversation, *agentuse.Reply, error) {
	ss, reply, err := s.createConversation(ctx, u, parent, title, input, toAgentIDs, toUserIDs, mode, executor, source)
	if err == nil {
		s.Notifier.KickAll()
		s.NotifyConversation(ctx, ss.ID)
	}
	return ss, reply, err
}

func (s *Service) SendMessage(ctx context.Context, u agentuse.User, conversation string, input string, toAgentIDs, toUserIDs, attachmentIDs []string, replyToMessageID string) (agentuse.Reply, error) {
	reply, err := s.sendMessage(ctx, u, conversation, input, toAgentIDs, toUserIDs, attachmentIDs, replyToMessageID)
	if err == nil {
		s.MessageCommitted(ctx, conversation)
	}
	return reply, err
}

// SendItemCommentIn keeps the comment's message in the item's transaction.
func (s *Service) SendItemCommentIn(ctx context.Context, tx *gorm.DB, user agentuse.User, conversation agentuse.Conversation, body string, agents []string) (agentuse.Reply, error) {
	if conversation.IssueID == 0 || conversation.ParentConversationID != "" {
		return agentuse.Reply{}, ErrConversationScope
	}
	return s.sendMessageTx(ctx, tx, user, conversation, body, agents, nil, nil, "", nil, true)
}

// ResumeDecision uses the pinned conversation binding and the normal delivery queue.
func (s *Service) ResumeDecision(ctx context.Context, tx *gorm.DB, u agentuse.User, r agentuse.Run, text string) (string, error) {
	c, err := s.LookupConversation(ctx, tx, u, r.ConversationID)
	if err != nil {
		return "", err
	}
	reply, err := s.sendMessageTx(ctx, tx, u, c, text, []string{r.AgentID}, nil, nil, r.FirstMessageID, nil, false)
	if err != nil {
		return "", err
	}
	return reply.Message.ID, nil
}

func (s *Service) MessageCommitted(ctx context.Context, conversation string) {
	s.Notifier.KickAll()
	s.NotifyConversation(ctx, conversation)
}

// BindVoiceTask creates the normal user message and freezes its dispatch in
// one transaction. The device has already executed the native handoff.
func (s *Service) BindVoiceTask(ctx context.Context, actor agentuse.User, source agentuse.Run, task protocol.Voice) (protocol.ConversationMessage, error) {
	var out protocol.ConversationMessage
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		c, err := s.lookupConversation(ctx, tx, actor, source.ConversationID, true)
		if err != nil {
			return err
		}
		if c.UserID != actor.ID {
			return ErrConversationOwner
		}
		reply, err := s.sendMessageTx(ctx, tx, actor, c, task.Text, []string{source.AgentID}, nil, nil, "", nil, false)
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
		return s.SaveMessageDispatch(ctx, tx, out.MessageID, out.AgentID, out)
	})
	if err == nil {
		s.MessageCommitted(ctx, source.ConversationID)
	}
	return out, err
}

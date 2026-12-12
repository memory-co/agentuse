package conversation

import (
	"context"

	"gorm.io/gorm"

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

func (s *Service) MessageCommitted(ctx context.Context, conversation string) {
	s.Notifier.KickAll()
	s.NotifyConversation(ctx, conversation)
}

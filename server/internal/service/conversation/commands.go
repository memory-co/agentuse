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
	return s.SendUserMessage(ctx, u, conversation, agentuse.MessageRequest{
		Prompt: input, ToAgentIDs: toAgentIDs, ToUserIDs: toUserIDs, AttachmentIDs: attachmentIDs, ReplyToMessageID: replyToMessageID,
	})
}

func (s *Service) SendUserMessage(ctx context.Context, u agentuse.User, conversation string, req agentuse.MessageRequest) (agentuse.Reply, error) {
	reply, err := s.sendMessage(ctx, u, conversation, req)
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
	return s.sendMessageTx(ctx, tx, user, conversation, agentuse.MessageRequest{Prompt: body, ToAgentIDs: agents}, nil, messageOrigin{itemComment: true})
}

// ResumeDecision uses the pinned conversation binding and the normal delivery queue.
func (s *Service) ResumeDecision(ctx context.Context, tx *gorm.DB, u agentuse.User, r agentuse.Run, text string) (string, error) {
	c, err := s.LookupConversation(ctx, tx, u, r.ConversationID)
	if err != nil {
		return "", err
	}
	reply, err := s.sendMessageTx(ctx, tx, u, c, agentuse.MessageRequest{Prompt: text, ToAgentIDs: []string{r.AgentID}, ReplyToMessageID: r.FirstMessageID}, nil, messageOrigin{})
	if err != nil {
		return "", err
	}
	return reply.Message.ID, nil
}

func (s *Service) MessageCommitted(ctx context.Context, conversation string) {
	s.Notifier.KickAll()
	s.NotifyConversation(ctx, conversation)
}

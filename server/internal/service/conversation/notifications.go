package conversation

import (
	"context"
	"database/sql"
	"errors"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func conversationChange(conversation agentuse.Conversation, resource string, detailOnly bool) notification.Change {
	return notification.Change{WorkspaceID: conversation.WorkspaceID, Resource: resource, ID: conversation.ID,
		ParentConversationID: conversation.ParentConversationID, IssueID: conversation.IssueID, DetailOnly: detailOnly}
}

func (s *Service) PublishConversationChange(ctx context.Context, conversation agentuse.Conversation, resource string) {
	s.publishConversationChange(ctx, conversation, resource, false)
}

func (s *Service) publishConversationChange(ctx context.Context, conversation agentuse.Conversation, resource string, detailOnly bool, extraUsers ...string) {
	if !s.Changes.HasSubscribers() {
		return
	}
	if conversation.IssueID == 0 && conversation.ParentConversationID != "" {
		err := s.DB.WithContext(ctx).Model(&models.Issue{}).Select("issue_id").
			Where("workspace_id=? AND conversation_id=? AND deleted_at IS NULL", conversation.WorkspaceID, conversation.ParentConversationID).Row().Scan(&conversation.IssueID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) && s.Log != nil {
			s.Log.Printf("conversation %s linked item: %v", conversation.ID, err)
		}
	}
	if conversation.IssueID != 0 {
		s.Changes.PublishWorkspace(conversationChange(conversation, resource, detailOnly))
		return
	}
	members, err := conversationMemberIDs(ctx, s.DB, conversation)
	if err != nil {
		if s.Log != nil {
			s.Log.Printf("conversation %s notification audience: %v", conversation.ID, err)
		}
		return
	}
	s.Changes.Publish(conversationChange(conversation, resource, detailOnly), append(members, extraUsers...)...)
}

func (s *Service) NotifyConversation(ctx context.Context, id string) {
	s.notifyConversation(ctx, id, false)
}

func (s *Service) notifyConversation(ctx context.Context, id string, detailOnly bool) {
	if !s.Changes.HasSubscribers() {
		return
	}
	var conversation agentuse.Conversation
	if err := conversationQuery(ctx, s.DB).Where("conversations.id=?", id).Take(&conversation).Error; err == nil {
		s.publishConversationChange(ctx, conversation, "conversations", detailOnly)
	}
}

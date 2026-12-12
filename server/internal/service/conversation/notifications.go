package conversation

import (
	"context"
	"database/sql"
	"errors"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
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
		err := database.Row(ctx, s.DB, `SELECT issue_id FROM issues WHERE workspace_id=? AND conversation_id=? AND deleted_at IS NULL`,
			conversation.WorkspaceID, conversation.ParentConversationID).Scan(&conversation.IssueID)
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
	if conversation, err := database.ScanConversation(database.Row(ctx, s.DB, database.ConversationCols+` WHERE id=?`, id)); err == nil {
		s.publishConversationChange(ctx, conversation, "conversations", detailOnly)
	}
}

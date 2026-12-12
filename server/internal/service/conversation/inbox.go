package conversation

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func (s *Service) Inbox(ctx context.Context, user sdk.User, limit int) ([]sdk.InboxEntry, error) {
	var rows []struct {
		sdk.Conversation
		LastActivityAt, LastIncomingSeq, LastReadSeq int64
	}
	err := conversationQuery(ctx, s.DB).Select(conversationFields+",i.last_activity_at,i.last_incoming_seq,i.last_read_seq").
		Joins("JOIN inbox i ON conversations.workspace_id=i.workspace_id AND conversations.id=i.conversation_id").
		Where("i.workspace_id=? AND i.user_id=?", workspace.ID(ctx), user.ID).
		Where(database.ConversationMembership, user.ID).
		Order("i.last_activity_at DESC,i.conversation_id DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	entries := make([]sdk.InboxEntry, len(rows))
	for i, row := range rows {
		entries[i] = sdk.InboxEntry{Conversation: row.Conversation, LastActivityAt: row.LastActivityAt, Unread: row.LastIncomingSeq > row.LastReadSeq}
	}
	return entries, nil
}

func (s *Service) MarkInboxRead(ctx context.Context, user sdk.User, id string, seq int64) error {
	if seq <= 0 {
		return fmt.Errorf("message_seq must be positive")
	}
	var changed bool
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		conversation, err := s.LookupConversation(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if conversation.ParentConversationID != "" {
			return database.ErrNotFound
		}
		// Cap the cursor at the latest incoming message and update monotonically
		// so a delayed read from another tab cannot move it backward.
		result := tx.Model(&models.Inbox{}).Where("workspace_id=? AND conversation_id=? AND user_id=?", conversation.WorkspaceID, id, user.ID).
			Where("last_read_seq<? AND last_read_seq<last_incoming_seq", seq).
			Update("last_read_seq", gorm.Expr("CASE WHEN last_incoming_seq<? THEN last_incoming_seq ELSE ? END", seq, seq))
		changed = result.RowsAffected > 0
		return result.Error
	})
	if err == nil && changed {
		s.Changes.PublishUser(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "inbox"}, user.ID)
	}
	return err
}

func (s *Service) recordInboxMessage(ctx context.Context, tx *gorm.DB, message sdk.Message) error {
	// Inbox rows exist for top-level conversations only. A child reaches the
	// inbox when its report is written as a message in the parent.
	now := s.Now().UnixMilli()
	err := tx.Model(&models.Inbox{}).Where("workspace_id=? AND conversation_id=?", message.WorkspaceID, message.ConversationID).
		Updates(map[string]any{
			"last_activity_at":  gorm.Expr("CASE WHEN last_activity_at<? THEN ? ELSE last_activity_at END", now, now),
			"last_incoming_seq": gorm.Expr("CASE WHEN user_id<>? AND last_incoming_seq<? THEN ? ELSE last_incoming_seq END", message.AuthorUserID, message.Seq, message.Seq),
		}).Error
	if err != nil || s.IssueLifecycle == nil {
		return err
	}
	return s.IssueLifecycle.RecordConversationActivity(ctx, tx, message)
}

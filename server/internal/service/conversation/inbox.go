package conversation

import (
	"context"
	"fmt"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	"gorm.io/gorm"
)

func (s *Service) Inbox(ctx context.Context, user sdk.User, limit int) ([]sdk.InboxEntry, error) {
	rows, err := database.Rows(ctx, s.DB, `SELECT `+database.ConversationFields+`,i.last_activity_at,i.last_incoming_seq,i.last_read_seq
		FROM inbox i JOIN conversations ON conversations.workspace_id=i.workspace_id AND conversations.id=i.conversation_id
		WHERE i.workspace_id=? AND i.user_id=? AND `+database.ConversationMembership+`
		ORDER BY i.last_activity_at DESC,i.conversation_id DESC LIMIT ?`, workspace.ID(ctx), user.ID, user.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []sdk.InboxEntry{}
	for rows.Next() {
		var entry sdk.InboxEntry
		var incoming, read int64
		entry.Conversation, err = database.ScanConversation(rows, &entry.LastActivityAt, &incoming, &read)
		if err != nil {
			return nil, err
		}
		entry.Unread = incoming > read
		entries = append(entries, entry)
	}
	return entries, rows.Err()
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
		count, err := database.Exec(ctx, tx, `UPDATE inbox SET last_read_seq=CASE WHEN last_incoming_seq<? THEN last_incoming_seq ELSE ? END
			WHERE workspace_id=? AND conversation_id=? AND user_id=? AND last_read_seq<? AND last_read_seq<last_incoming_seq`,
			seq, seq, conversation.WorkspaceID, id, user.ID, seq)
		changed = count > 0
		return err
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
	_, err := database.Exec(ctx, tx, `UPDATE inbox SET
		last_activity_at=CASE WHEN last_activity_at<? THEN ? ELSE last_activity_at END,
		last_incoming_seq=CASE WHEN user_id<>? AND last_incoming_seq<? THEN ? ELSE last_incoming_seq END
		WHERE workspace_id=? AND conversation_id=?`, now, now,
		message.AuthorUserID, message.Seq, message.Seq, message.WorkspaceID, message.ConversationID)
	if err != nil || s.IssueLifecycle == nil {
		return err
	}
	return s.IssueLifecycle.RecordConversationActivity(ctx, tx, message)
}

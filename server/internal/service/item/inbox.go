package item

import (
	"context"
	"errors"
	"fmt"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/notification"
	"gorm.io/gorm"
)

// A follow grants read access to the item. A conversation notice still
// requires the follower's own access to the bound conversation.
const followerConversationAccess = `(wm.role='admin' OR EXISTS (
	SELECT 1 FROM conversation_member cm WHERE cm.workspace_id=c.workspace_id
	AND cm.conversation_id=COALESCE(c.parent_conversation_id,c.id) AND cm.user_id=wm.user_id))`

func (s *Service) RecordConversationActivity(ctx context.Context, tx *gorm.DB, message sdk.Message) error {
	_, err := database.Exec(ctx, tx, `UPDATE item_followers SET conversation_at=?, conversation_seq=conversation_seq+1
		WHERE workspace_id=? AND item_id=(SELECT i.issue_id FROM issues i
			WHERE i.workspace_id=? AND i.conversation_id=? AND i.deleted_at IS NULL)
		AND level='conversation' AND user_id<>? AND EXISTS (
			SELECT 1 FROM workspace_members wm
			JOIN conversations c ON c.workspace_id=wm.workspace_id AND c.id=?
			WHERE wm.workspace_id=item_followers.workspace_id AND wm.user_id=item_followers.user_id
			AND `+followerConversationAccess+`)`,
		s.Now().UnixMilli(), message.WorkspaceID, message.WorkspaceID, message.ConversationID, message.AuthorUserID, message.ConversationID)
	return err
}

func (s *Service) recordUpdateActivity(ctx context.Context, tx *gorm.DB, id int64) error {
	_, err := database.Exec(ctx, tx, `UPDATE item_followers SET updates_at=?, updates_seq=updates_seq+1 WHERE workspace_id=? AND item_id=?`, s.Now().UnixMilli(), workspace.ID(ctx), id)
	return err
}

func (s *Service) Inbox(ctx context.Context, user sdk.User) ([]sdk.ItemInboxEntry, error) {
	out := []sdk.ItemInboxEntry{}
	base := s.DB.WithContext(ctx).Table("item_followers f").
		Joins("JOIN issues i ON i.workspace_id=f.workspace_id AND i.issue_id=f.item_id").
		Joins("JOIN workspace_members wm ON wm.workspace_id=f.workspace_id AND wm.user_id=f.user_id").
		Where("f.workspace_id=? AND f.user_id=? AND i.deleted_at IS NULL", workspace.ID(ctx), user.ID).
		Session(&gorm.Session{})
	updates := base.Select(`f.item_id,i.title,'updates' AS kind,f.updates_at AS activity_at,f.updates_seq AS activity_seq,
			CASE WHEN f.updates_seq>f.updates_read THEN 1 ELSE 0 END AS unread,'' AS conversation_id`).
		Where("f.updates_seq>0")
	conversations := base.Select(`f.item_id,i.title,'conversation' AS kind,f.conversation_at AS activity_at,f.conversation_seq AS activity_seq,
			CASE WHEN f.conversation_seq>f.conversation_read THEN 1 ELSE 0 END AS unread,c.id AS conversation_id`).
		Joins("JOIN conversations c ON c.workspace_id=i.workspace_id AND c.id=i.conversation_id").
		Where("f.level='conversation' AND f.conversation_seq>0 AND " + followerConversationAccess)
	err := s.DB.WithContext(ctx).Raw(`SELECT * FROM (? UNION ALL ?) activity
		ORDER BY activity_at DESC,item_id DESC,kind LIMIT 100`, updates, conversations).Scan(&out).Error
	return out, err
}

func (s *Service) MarkInboxRead(ctx context.Context, user sdk.User, id, seq int64, kind sdk.ItemFollowLevel) error {
	if seq <= 0 {
		return errors.New("activity_seq must be positive")
	}
	var cursor, latest string
	switch kind {
	case sdk.ItemFollowUpdates:
		cursor, latest = "updates_read", "updates_seq"
	case sdk.ItemFollowConversation:
		cursor, latest = "conversation_read", "conversation_seq"
	default:
		return errors.New("invalid item activity kind")
	}
	query := fmt.Sprintf(`UPDATE item_followers SET %s=?
		WHERE workspace_id=? AND item_id=? AND user_id=? AND %s<? AND %s>=?`, cursor, cursor, latest)
	rows, err := database.Exec(ctx, s.DB, query, seq, workspace.ID(ctx), id, user.ID, seq, seq)
	if err == nil && rows > 0 {
		s.Changes.PublishUser(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "item_inbox"}, user.ID)
	}
	return err
}

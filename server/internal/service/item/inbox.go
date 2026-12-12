package item

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func (s *Service) RecordConversationActivity(ctx context.Context, tx *gorm.DB, message sdk.Message) error {
	item := tx.Model(&models.Issue{}).Select("issue_id").Where("workspace_id=? AND conversation_id=? AND deleted_at IS NULL", message.WorkspaceID, message.ConversationID)
	return tx.WithContext(ctx).Model(&models.ItemFollower{}).Where("workspace_id=? AND item_id=(?)", message.WorkspaceID, item).
		Where("level='conversation' AND user_id<>?", message.AuthorUserID).
		Where("EXISTS (SELECT 1 FROM workspace_members wm WHERE wm.workspace_id=item_followers.workspace_id AND wm.user_id=item_followers.user_id)").
		Updates(map[string]any{"conversation_at": s.Now().UnixMilli(), "conversation_seq": gorm.Expr("conversation_seq+1")}).Error
}

func (s *Service) recordUpdateActivity(ctx context.Context, tx *gorm.DB, id int64) error {
	return s.updateFollowers(tx.WithContext(ctx).Where("workspace_id=? AND item_id=?", workspace.ID(ctx), id))
}

func (s *Service) updateFollowers(q *gorm.DB) error {
	return q.Model(&models.ItemFollower{}).Updates(map[string]any{"updates_at": s.Now().UnixMilli(), "updates_seq": gorm.Expr("updates_seq+1")}).Error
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
		Where("f.level='conversation' AND f.conversation_seq>0")
	err := s.DB.WithContext(ctx).Table("(? UNION ALL ?) activity", updates, conversations).
		Order("activity_at DESC,item_id DESC,kind").Limit(100).Scan(&out).Error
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
	result := s.DB.WithContext(ctx).Model(&models.ItemFollower{}).Where("workspace_id=? AND item_id=? AND user_id=?", workspace.ID(ctx), id, user.ID).
		Where(clause.Lt{Column: cursor, Value: seq}).Where(clause.Gte{Column: latest, Value: seq}).Update(cursor, seq)
	if result.Error == nil && result.RowsAffected > 0 {
		s.Changes.PublishUser(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "item_inbox"}, user.ID)
	}
	return result.Error
}

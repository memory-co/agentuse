package item

import (
	"context"
	"errors"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrItemOwner = errors.New("only the item creator or a workspace administrator can manage the item")

func canManageItem(user sdk.User, item models.Issue) bool {
	return user.IsAdmin() || item.Owner == user.ID
}

func (s *Service) Followers(ctx context.Context, user sdk.User, id int64) (sdk.ItemFollowers, error) {
	out := sdk.ItemFollowers{Followers: []sdk.ItemFollower{}, Candidates: []sdk.ItemPerson{}}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	item, _, err := s.lookup(ctx, tx, user, nil, id)
	if err != nil {
		return out, err
	}
	out.CanManage = canManageItem(user, item)
	out.Creator.UserID = item.Owner
	if err := tx.Table("v2_users").Select("name").Where("id=?", item.Owner).Scan(&out.Creator.Name).Error; err != nil {
		return out, err
	}
	if err := tx.Table("v2_item_followers f").Select("f.user_id, u.name, f.level").
		Joins("JOIN v2_namespace_members wm ON wm.namespace=f.namespace AND wm.user_id=f.user_id").
		Joins("JOIN v2_users u ON u.id=f.user_id").Where("f.namespace=? AND f.item_id=?", item.Namespace, id).
		Order("u.name,f.user_id").Scan(&out.Followers).Error; err != nil {
		return out, err
	}
	if out.CanManage {
		if err := tx.Table("v2_namespace_members wm").Select("wm.user_id,u.name").
			Joins("JOIN v2_users u ON u.id=wm.user_id").Where("wm.namespace=?", item.Namespace).
			Where(`NOT EXISTS (SELECT 1 FROM v2_item_followers f
				WHERE f.namespace=wm.namespace AND f.item_id=? AND f.user_id=wm.user_id)`, id).
			Order("u.name,wm.user_id").Scan(&out.Candidates).Error; err != nil {
			return out, err
		}
	}
	return out, tx.Commit().Error
}

func (s *Service) SetFollower(ctx context.Context, user sdk.User, id int64, followerID string, level sdk.ItemFollowLevel) error {
	if level != "" && level != sdk.ItemFollowUpdates && level != sdk.ItemFollowConversation {
		return errors.New("invalid item follow level")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, _, err := s.lookup(ctx, tx, user, nil, id)
	if err != nil {
		return err
	}
	if user.ID != followerID && !canManageItem(user, item) {
		return ErrItemOwner
	}
	if level == "" {
		err = tx.Delete(&models.ItemFollower{}, "namespace=? AND item_id=? AND user_id=?", item.Namespace, id, followerID).Error
	} else {
		var member models.NamespaceMember
		if err := tx.Take(&member, "namespace=? AND user_id=?", item.Namespace, followerID).Error; err != nil {
			return notFound(err)
		}
		err = tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "namespace"}, {Name: "item_id"}, {Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"level"}),
		}).Create(&models.ItemFollower{Namespace: item.Namespace, ItemID: id, UserID: followerID, Level: string(level)}).Error
	}
	if err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.notify(ctx, item)
	s.Changes.PublishUser(notification.Change{WorkspaceID: item.Namespace, Resource: "issues", IssueID: id}, followerID)
	s.Changes.PublishUser(notification.Change{WorkspaceID: item.Namespace, Resource: "item_inbox"}, followerID)
	return nil
}

func (s *Service) RemoveWorkspaceFollower(ctx context.Context, tx *gorm.DB, workspaceID, userID string) error {
	return tx.WithContext(ctx).Delete(&models.ItemFollower{}, "namespace=? AND user_id=?", workspaceID, userID).Error
}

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
	if err := tx.Table("users").Select("name").Where("id=?", item.Owner).Scan(&out.Creator.Name).Error; err != nil {
		return out, err
	}
	if err := tx.Table("item_followers f").Select("f.user_id, u.name, f.level").
		Joins("JOIN workspace_members wm ON wm.workspace_id=f.workspace_id AND wm.user_id=f.user_id").
		Joins("JOIN users u ON u.id=f.user_id").Where("f.workspace_id=? AND f.item_id=?", item.WorkspaceID, id).
		Order("u.name,f.user_id").Scan(&out.Followers).Error; err != nil {
		return out, err
	}
	if out.CanManage {
		if err := tx.Table("workspace_members wm").Select("wm.user_id,u.name").
			Joins("JOIN users u ON u.id=wm.user_id").Where("wm.workspace_id=?", item.WorkspaceID).
			Where(`NOT EXISTS (SELECT 1 FROM item_followers f
				WHERE f.workspace_id=wm.workspace_id AND f.item_id=? AND f.user_id=wm.user_id)`, id).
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
		err = tx.Delete(&models.ItemFollower{}, "workspace_id=? AND item_id=? AND user_id=?", item.WorkspaceID, id, followerID).Error
	} else {
		var member models.WorkspaceMember
		if err := tx.Take(&member, "workspace_id=? AND user_id=?", item.WorkspaceID, followerID).Error; err != nil {
			return notFound(err)
		}
		err = tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "item_id"}, {Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"level"}),
		}).Create(&models.ItemFollower{WorkspaceID: item.WorkspaceID, ItemID: id, UserID: followerID, Level: string(level)}).Error
	}
	if err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	s.notify(ctx, item)
	s.Changes.PublishUser(notification.Change{WorkspaceID: item.WorkspaceID, Resource: "issues", IssueID: id}, followerID)
	s.Changes.PublishUser(notification.Change{WorkspaceID: item.WorkspaceID, Resource: "item_inbox"}, followerID)
	return nil
}

func isFollower(ctx context.Context, db *gorm.DB, user sdk.User, item models.Issue) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Table("item_followers f").
		Joins("JOIN workspace_members wm ON wm.workspace_id=f.workspace_id AND wm.user_id=f.user_id").
		Where("f.workspace_id=? AND f.item_id=? AND f.user_id=?", item.WorkspaceID, item.IssueID, user.ID).Count(&count).Error
	return count != 0, err
}

func (s *Service) RemoveWorkspaceFollower(ctx context.Context, tx *gorm.DB, workspaceID, userID string) error {
	return tx.WithContext(ctx).Delete(&models.ItemFollower{}, "workspace_id=? AND user_id=?", workspaceID, userID).Error
}

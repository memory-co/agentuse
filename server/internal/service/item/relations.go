package item

import (
	"context"
	"errors"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type listRow struct {
	models.Issue
	CreatedBy string
	Execution string
}

func (row listRow) view() sdk.Issue {
	item := view(row.Issue)
	item.CreatedBy, item.Execution = row.CreatedBy, row.Execution
	return item
}

func (s *Service) visibleItems(ctx context.Context, db *gorm.DB, user sdk.User) *gorm.DB {
	query := db.WithContext(ctx).Table("issues i").
		Select("i.*, COALESCE(c.created_by,i.owner) AS created_by, COALESCE(c.status,'') AS execution").
		Joins("LEFT JOIN conversations c ON c.id=i.conversation_id AND c.workspace_id=i.workspace_id").
		Where("i.workspace_id=? AND i.deleted_at IS NULL", workspace.ID(ctx))
	if !user.IsAdmin() {
		query = query.Where("(i.owner=? OR c.created_by=?)", user.ID, user.ID)
	}
	return query
}

func (s *Service) Related(ctx context.Context, user sdk.User, id int64) ([]sdk.Issue, error) {
	if _, _, err := s.lookup(ctx, s.DB, user, nil, id); err != nil {
		return nil, err
	}
	other := s.DB.WithContext(ctx).Table("item_relations").
		Select("CASE WHEN item_id=? THEN related_item_id ELSE item_id END", id).
		Where("workspace_id=? AND deleted_at IS NULL AND (item_id=? OR related_item_id=?)", workspace.ID(ctx), id, id)
	var rows []listRow
	if err := s.visibleItems(ctx, s.DB, user).Where("i.issue_id IN (?)", other).
		Order("i.issue_id DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]sdk.Issue, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.view())
	}
	return items, nil
}

func (s *Service) ChangeRelation(ctx context.Context, user sdk.User, id, relatedID int64, link bool) error {
	if id == relatedID {
		return errors.New("条目不能关联自身")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	records := make([]models.Issue, 0, 2)
	for _, itemID := range []int64{id, relatedID} {
		record, linked, err := s.lookup(ctx, tx, user, nil, itemID)
		if err != nil {
			return err
		}
		if linked.ID != "" && !conversation.CanManage(user, linked) {
			return conversation.ErrConversationOwner
		}
		records = append(records, record)
	}
	scope := models.ItemRelation{WorkspaceID: workspace.ID(ctx), ItemID: min(id, relatedID),
		RelatedItemID: max(id, relatedID), CreatedAt: s.Now().Unix()}
	if link {
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "item_id"}, {Name: "related_item_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"deleted_at"})}).Create(&scope).Error
	} else {
		err = tx.Model(&models.ItemRelation{}).
			Where("workspace_id=? AND item_id=? AND related_item_id=? AND deleted_at IS NULL", scope.WorkspaceID, scope.ItemID, scope.RelatedItemID).
			UpdateColumn("deleted_at", s.Now().Unix()).Error
	}
	if err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	for _, record := range records {
		s.notify(ctx, record)
	}
	return nil
}

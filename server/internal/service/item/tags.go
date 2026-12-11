package item

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

func (s *Service) Tags(ctx context.Context) ([]sdk.ItemTag, error) {
	tags := []sdk.ItemTag{}
	err := s.DB.WithContext(ctx).Model(&models.ItemTag{}).Select("id,name").
		Where("workspace_id=?", workspace.ID(ctx)).Order("name_key,id").Scan(&tags).Error
	return tags, err
}

// fillTags loads a page of authorized items in one query, keeping the list's pagination intact.
func (s *Service) fillTags(ctx context.Context, items []sdk.Issue) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(items))
	positions := make(map[int64]int, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
		positions[items[i].ID] = i
	}
	for batch := range slices.Chunk(ids, 500) {
		var rows []struct {
			ItemID int64
			sdk.ItemTag
		}
		if err := s.DB.WithContext(ctx).Table("item_tag_assignments a").Select("a.item_id, t.id, t.name").
			Joins("JOIN item_tags t ON t.workspace_id=a.workspace_id AND t.id=a.tag_id").
			Where("a.workspace_id=? AND a.item_id IN ?", workspace.ID(ctx), batch).
			Order("t.name_key,t.id").Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			i := positions[row.ItemID]
			items[i].Tags = append(items[i].Tags, row.ItemTag)
		}
	}
	return nil
}

func (s *Service) AddTag(ctx context.Context, user sdk.User, itemID int64, name string) (sdk.ItemTag, error) {
	if !utf8.ValidString(name) {
		return sdk.ItemTag{}, errors.New("tag name must be valid UTF-8")
	}
	name = norm.NFC.String(strings.TrimSpace(name))
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		return sdk.ItemTag{}, errors.New("tag name must contain 1 to 64 printable characters")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.ItemTag{}, err
	}
	defer tx.Rollback()
	item, _, err := s.lookup(ctx, tx, user, nil, itemID)
	if err != nil {
		return sdk.ItemTag{}, err
	}
	if !canManageItem(user, item) {
		return sdk.ItemTag{}, ErrItemOwner
	}
	candidate := models.ItemTag{ID: uuid.NewString(), WorkspaceID: item.WorkspaceID, Name: name, NameKey: strings.ToLower(name)}
	if err := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "workspace_id"}, {Name: "name_key"}}, DoNothing: true,
	}).Create(&candidate).Error; err != nil {
		return sdk.ItemTag{}, err
	}
	var tag models.ItemTag
	if err := tx.Take(&tag, "workspace_id=? AND name_key=?", item.WorkspaceID, candidate.NameKey).Error; err != nil {
		return sdk.ItemTag{}, err
	}
	assignment := models.ItemTagAssignment{WorkspaceID: item.WorkspaceID, ItemID: itemID, TagID: tag.ID}
	added := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&assignment)
	if added.Error != nil {
		return sdk.ItemTag{}, added.Error
	}
	if err := tx.Commit().Error; err != nil {
		return sdk.ItemTag{}, err
	}
	if added.RowsAffected > 0 {
		s.publishTagChange(item.WorkspaceID)
	}
	return sdk.ItemTag{ID: tag.ID, Name: tag.Name}, nil
}

func (s *Service) RemoveTag(ctx context.Context, user sdk.User, itemID int64, tagID string) error {
	if !sdk.ValidItemTagID(tagID) {
		return errors.New("invalid tag id")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, _, err := s.lookup(ctx, tx, user, nil, itemID)
	if err != nil {
		return err
	}
	if !canManageItem(user, item) {
		return ErrItemOwner
	}
	removed := tx.Delete(&models.ItemTagAssignment{}, "workspace_id=? AND item_id=? AND tag_id=?", item.WorkspaceID, itemID, tagID)
	if removed.Error != nil {
		return removed.Error
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	if removed.RowsAffected > 0 {
		s.publishTagChange(item.WorkspaceID)
	}
	return nil
}

func (s *Service) publishTagChange(workspaceID string) {
	// The catalog is shared. Item assignment reads still require item access.
	s.Changes.PublishWorkspace(notification.Change{WorkspaceID: workspaceID, Resource: "item_tags"})
}

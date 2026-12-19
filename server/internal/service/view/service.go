// Package view owns the storage and visibility of saved views.
package view

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/router"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalid = errors.New("invalid view kind, key, or configuration")

type Service struct{ DB *gorm.DB }

func viewWorkspace(ctx context.Context, kind string) string {
	if kind == sdk.ViewKindDecision {
		return ""
	}
	return workspace.ID(ctx)
}

func (s *Service) List(ctx context.Context, owner, kind, key string) ([]sdk.View, error) {
	spec, ok := kinds[kind]
	if !ok {
		return nil, ErrInvalid
	}
	if key != "" && spec.defaults != nil {
		if _, ok := spec.defaults[key]; !ok {
			return nil, ErrInvalid
		}
	}
	query := s.DB.WithContext(ctx).Where("namespace=? AND kind=? AND category=?", viewWorkspace(ctx, kind), kind, router.Category(ctx, kind))
	if spec.shareable {
		query = query.Where("(owner=? OR public=?)", owner, true)
	} else {
		query = query.Where("owner=?", owner)
	}
	if key != "" {
		query = query.Where("view_key=?", key)
	}
	var rows []models.View
	if err := query.Order("name,view_key,owner").Find(&rows).Error; err != nil {
		return nil, err
	}

	views := make([]sdk.View, 0, len(rows))
	saved := make(map[string]bool, len(rows))
	for _, row := range rows {
		config, err := spec.normalize(row.ViewKey, row.Owner, json.RawMessage(row.Config))
		if err != nil {
			return nil, fmt.Errorf("invalid stored configuration for %s view %q", kind, row.ViewKey)
		}
		views = append(views, savedView(row, config))
		saved[row.ViewKey] = true
	}
	for _, slot := range slices.Sorted(maps.Keys(spec.defaults)) {
		if !saved[slot] && (key == "" || key == slot) {
			config, err := json.Marshal(spec.defaults[slot])
			if err != nil {
				return nil, err
			}
			views = append(views, sdk.View{Kind: kind, Key: slot, Owner: owner, Config: config})
		}
	}
	return views, nil
}

// Save creates a named view or replaces the current user's view in a fixed slot.
func (s *Service) Save(ctx context.Context, owner string, input sdk.SaveView) (sdk.View, bool, error) {
	spec, ok := kinds[input.Kind]
	if !ok || (input.Public && !spec.shareable) {
		return sdk.View{}, false, ErrInvalid
	}

	key, name := input.Key, strings.TrimSpace(input.Name)
	generatedKey := spec.defaults == nil
	if generatedKey {
		if key != "" || name == "" || utf8.RuneCountInString(name) > 80 {
			return sdk.View{}, false, ErrInvalid
		}
		key = uuid.NewString()
	} else if _, ok := spec.defaults[key]; !ok || name != "" {
		return sdk.View{}, false, ErrInvalid
	}

	config, err := spec.normalize(key, owner, input.Config)
	if err != nil {
		return sdk.View{}, false, err
	}
	row := models.View{
		Category: input.Category, Namespace: viewWorkspace(ctx, input.Kind), Kind: input.Kind, Owner: owner, ViewKey: key,
		Name: name, Public: input.Public, Config: models.JSON(config),
	}
	query := s.DB.WithContext(ctx)
	if input.Category != "" {
		tx, err := database.Begin(ctx, s.DB)
		if err != nil {
			return sdk.View{}, false, err
		}
		defer tx.Rollback()
		if err := router.ValidateCategory(tx, row.Namespace, row.Kind, row.Category); err != nil {
			return sdk.View{}, false, err
		}
		if err := tx.Create(&row).Error; err != nil {
			return sdk.View{}, false, err
		}
		return savedView(row, config), true, tx.Commit().Error
	}
	if !generatedKey {
		query = query.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "namespace"}, {Name: "kind"}, {Name: "owner"}, {Name: "view_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"config"}),
		})
	}
	if err := query.Create(&row).Error; err != nil {
		return sdk.View{}, false, err
	}
	return savedView(row, config), generatedKey, nil
}

// Only named views have server-generated keys. Navigation slots are personal
// account settings and cannot be modified through the named-view endpoints.
func ownedViews(ctx context.Context, db *gorm.DB, owner, key string, signedIn bool) *gorm.DB {
	var named []string
	for kind, spec := range kinds {
		if spec.defaults == nil && kind != sdk.ViewKindDecision {
			named = append(named, kind)
		}
	}
	query := db.WithContext(ctx).Where("owner=? AND view_key=?", owner, key)
	if signedIn {
		return query.Where("((namespace=? AND kind IN ?) OR (namespace='' AND kind=?))", workspace.ID(ctx), named, sdk.ViewKindDecision)
	}
	return query.Where("namespace=? AND kind IN ?", workspace.ID(ctx), named)
}

func (s *Service) UpdateFilters(ctx context.Context, owner, key string, signedIn bool, input sdk.UpdateViewFilters) (sdk.View, error) {
	if len(input.Filters) == 0 || string(input.Filters) == "null" {
		return sdk.View{}, ErrInvalid
	}
	var updated sdk.View
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.View
		err := ownedViews(ctx, tx, owner, key, signedIn).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return database.ErrNotFound
		}
		if err != nil {
			return err
		}
		// Preserve presentation settings and validate against the stored kind,
		// using the same rules as creation, including when clearing filters.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(row.Config), &fields); err != nil || fields == nil {
			return ErrInvalid
		}
		fields["filters"] = input.Filters
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		config, err := kinds[row.Kind].normalize(key, owner, raw)
		if err != nil {
			return err
		}
		if err := tx.Model(&row).Where("namespace=?", row.Namespace).UpdateColumn("config", models.JSON(config)).Error; err != nil {
			return err
		}
		updated = savedView(row, config)
		return nil
	})
	return updated, err
}

func (s *Service) Delete(ctx context.Context, owner, key string, signedIn bool) error {
	result := ownedViews(ctx, s.DB, owner, key, signedIn).Delete(&models.View{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return database.ErrNotFound
	}
	return nil
}

func PersonalKind(kind string) bool {
	spec, ok := kinds[kind]
	return ok && !spec.shareable
}

func savedView(row models.View, config json.RawMessage) sdk.View {
	return sdk.View{Category: row.Category, Kind: row.Kind, Key: row.ViewKey, Owner: row.Owner, Name: row.Name, Public: row.Public, Config: config}
}

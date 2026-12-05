package workspace

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Service struct {
	DB  *gorm.DB
	Now func() time.Time
}

func (s *Service) Role(ctx context.Context, id, user string) (string, error) {
	var membership models.WorkspaceMember
	err := s.DB.WithContext(ctx).Take(&membership, "workspace_id=? AND user_id=?", id, user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = database.ErrNotFound
	}
	return membership.Role, err
}

func (s *Service) List(ctx context.Context, user string) ([]sdk.Workspace, error) {
	items := []sdk.Workspace{}
	err := s.DB.WithContext(ctx).Table("workspaces w").
		Select("w.id, w.name, m.role, w.created_at").
		Joins("JOIN workspace_members m ON m.workspace_id=w.id").
		Where("m.user_id=?", user).Order("w.name,w.id").Scan(&items).Error
	return items, err
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 191 {
		return "", errors.New("workspace name must contain 1–191 characters")
	}
	return name, nil
}

func (s *Service) Create(ctx context.Context, creator, name string) (sdk.Workspace, error) {
	name, err := validName(name)
	if err != nil {
		return sdk.Workspace{}, err
	}
	record := models.Workspace{ID: uuid.NewString(), Name: name, CreatedBy: creator, CreatedAt: s.Now().Unix()}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Workspace{}, err
	}
	defer tx.Rollback()
	if err := tx.Create(&record).Error; err != nil {
		return sdk.Workspace{}, err
	}
	if err := tx.Create(&models.WorkspaceMember{WorkspaceID: record.ID, UserID: creator, Role: sdk.RoleAdmin}).Error; err != nil {
		return sdk.Workspace{}, err
	}
	return sdk.Workspace{ID: record.ID, Name: record.Name, CreatedAt: record.CreatedAt, Role: sdk.RoleAdmin}, tx.Commit().Error
}

func (s *Service) ChangeMember(ctx context.Context, id, actor, user, role string) error {
	if role != "" && role != sdk.RoleUser && role != sdk.RoleAdmin {
		return errors.New("invalid workspace role")
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current models.WorkspaceMember
	if err := tx.Take(&current, "workspace_id=? AND user_id=? AND role=?", id, actor, sdk.RoleAdmin).Error; err != nil {
		return database.ErrNotFound
	}
	var exists int64
	if err := tx.Model(&models.User{}).Where("id=?", user).Count(&exists).Error; err != nil {
		return err
	}
	if exists != 1 {
		return database.ErrNotFound
	}
	if role != sdk.RoleAdmin {
		var others int64
		if err := tx.Model(&models.WorkspaceMember{}).Where("workspace_id=? AND role=? AND user_id<>?", id, sdk.RoleAdmin, user).Count(&others).Error; err != nil {
			return err
		}
		if others == 0 {
			return errors.New("workspace requires an administrator")
		}
	}
	if role == "" {
		err = tx.Delete(&models.WorkspaceMember{}, "workspace_id=? AND user_id=?", id, user).Error
	} else {
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "user_id"}}, DoUpdates: clause.AssignmentColumns([]string{"role"})}).
			Create(&models.WorkspaceMember{WorkspaceID: id, UserID: user, Role: role}).Error
	}
	if err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) Rename(ctx context.Context, id, actor, name string) (sdk.Workspace, error) {
	name, err := validName(name)
	if err != nil {
		return sdk.Workspace{}, err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Workspace{}, err
	}
	defer tx.Rollback()
	var current models.WorkspaceMember
	if err = tx.Take(&current, "workspace_id=? AND user_id=? AND role=?", id, actor, sdk.RoleAdmin).Error; err != nil {
		return sdk.Workspace{}, database.ErrNotFound
	}
	var record models.Workspace
	if err = tx.Take(&record, "id=?", id).Error; err != nil {
		return sdk.Workspace{}, err
	}
	if err = tx.Model(&record).Update("name", name).Error; err != nil {
		return sdk.Workspace{}, err
	}
	return sdk.Workspace{ID: id, Name: name, Role: sdk.RoleAdmin, CreatedAt: record.CreatedAt}, tx.Commit().Error
}

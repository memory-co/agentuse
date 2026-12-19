package workspace

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	scope "github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

type Service struct {
	Permissions   *permission.Service
	MemberRemoved func(namespace, user string)
	DB            *gorm.DB
	Now           func() time.Time
	SeedAssets    func(context.Context, *gorm.DB, string) error
	ItemFollowers interface {
		RemoveWorkspaceFollower(context.Context, *gorm.DB, string, string) error
	}
}

func (s *Service) Role(ctx context.Context, id, user string) (string, error) {
	var membership models.NamespaceMember
	err := s.DB.WithContext(ctx).Take(&membership, "namespace=? AND user_id=?", id, user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = database.ErrNotFound
	}
	return membership.Role, err
}

func (s *Service) List(ctx context.Context, user string) ([]sdk.Workspace, error) {
	var rows []struct {
		models.Namespace
		Role string
	}
	err := s.DB.WithContext(ctx).Table("v2_namespaces w").
		Select("w.*, m.role").
		Joins("JOIN v2_namespace_members m ON m.namespace=w.id").
		Where("m.user_id=?", user).Order("w.name,w.id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	routes, err := router.ListIn(s.DB.WithContext(ctx), ids...)
	if err != nil {
		return nil, err
	}
	items := make([]sdk.Workspace, 0, len(rows))
	for _, row := range rows {
		item := workspaceView(row.Namespace, routes[row.ID])
		item.Role = row.Role
		items = append(items, item)
	}
	return items, nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 191 {
		return "", errors.New("workspace name must contain 1–191 characters")
	}
	return name, nil
}

func (s *Service) Create(ctx context.Context, creator, name string) (sdk.Workspace, error) {
	return s.CreateNamed(ctx, creator, uuid.NewString(), name, sdk.UpdateItemDefinitionRequest{}, nil)
}

func (s *Service) CreateNamed(ctx context.Context, creator, id, name string, definition sdk.UpdateItemDefinitionRequest, meta *database.ResourceWrite) (sdk.Workspace, error) {
	name, err := validName(name)
	if err != nil {
		return sdk.Workspace{}, err
	}
	if definition.ItemCode == "" {
		definition.ItemCode = scope.DefaultItemCode
	}
	if definition.ItemName == "" {
		definition.ItemName = scope.DefaultItemName
	}
	if definition.ItemIcon == "" {
		definition.ItemIcon = scope.DefaultItemIcon
	}
	record := models.Namespace{ID: id, Name: name, CreatedBy: creator, CreatedAt: s.Now().Unix()}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Workspace{}, err
	}
	defer tx.Rollback()
	if err := tx.Create(&record).Error; err != nil {
		return sdk.Workspace{}, err
	}
	if err := tx.Create(&models.NamespaceMember{Namespace: record.ID, UserID: creator, Role: sdk.RoleAdmin}).Error; err != nil {
		return sdk.Workspace{}, err
	}
	nav, err := applyMenu(tx, id, definition, s.Now().Unix())
	if err != nil {
		return sdk.Workspace{}, err
	}
	if s.SeedAssets != nil {
		if err := s.SeedAssets(ctx, tx, record.ID); err != nil {
			return sdk.Workspace{}, err
		}
	}
	if err := meta.Save(tx, "", "namespaces", record.ID); err != nil {
		return sdk.Workspace{}, err
	}
	return workspaceView(record, nav), tx.Commit().Error
}

func (s *Service) UpdateItemDefinition(ctx context.Context, actor string, req sdk.UpdateItemDefinitionRequest) (sdk.Workspace, error) {
	return s.UpdateNamespace(ctx, actor, req, nil)
}

func (s *Service) UpdateNamespace(ctx context.Context, actor string, req sdk.UpdateItemDefinitionRequest, meta *database.ResourceWrite) (sdk.Workspace, error) {
	id := scope.ID(ctx)
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Workspace{}, err
	}
	defer tx.Rollback()
	var membership models.NamespaceMember
	if err := tx.Take(&membership, "namespace=? AND user_id=? AND role=?", id, actor, sdk.RoleAdmin).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = database.ErrNotFound
		}
		return sdk.Workspace{}, err
	}
	var record models.Namespace
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&record, "id=?", id).Error; err != nil {
		return sdk.Workspace{}, err
	}
	nav, err := applyMenu(tx, id, req, s.Now().Unix())
	if err != nil {
		return sdk.Workspace{}, err
	}
	if err := meta.Save(tx, "", "namespaces", record.ID); err != nil {
		return sdk.Workspace{}, err
	}
	return workspaceView(record, nav), tx.Commit().Error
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
	var current models.NamespaceMember
	if err := tx.Take(&current, "namespace=? AND user_id=? AND role=?", id, actor, sdk.RoleAdmin).Error; err != nil {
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
		if err := tx.Model(&models.NamespaceMember{}).Where("namespace=? AND role=? AND user_id<>?", id, sdk.RoleAdmin, user).Count(&others).Error; err != nil {
			return err
		}
		if others == 0 {
			return errors.New("workspace requires an administrator")
		}
	}
	if role == "" {
		if err := s.Permissions.RemoveMember(tx, id, user); err != nil {
			return err
		}
		if s.ItemFollowers != nil {
			if err := s.ItemFollowers.RemoveWorkspaceFollower(ctx, tx, id, user); err != nil {
				return err
			}
		}
		err = tx.Delete(&models.NamespaceMember{}, "namespace=? AND user_id=?", id, user).Error
	} else {
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "namespace"}, {Name: "user_id"}}, DoUpdates: clause.AssignmentColumns([]string{"role"})}).
			Create(&models.NamespaceMember{Namespace: id, UserID: user, Role: role}).Error
	}
	if err != nil {
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	if role == "" && s.MemberRemoved != nil {
		s.MemberRemoved(id, user)
	}
	return nil
}

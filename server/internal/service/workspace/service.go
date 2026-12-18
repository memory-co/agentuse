package workspace

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	scope "github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/permission"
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
	var membership models.WorkspaceMember
	err := s.DB.WithContext(ctx).Take(&membership, "workspace_id=? AND user_id=?", id, user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = database.ErrNotFound
	}
	return membership.Role, err
}

func (s *Service) List(ctx context.Context, user string) ([]sdk.Workspace, error) {
	var rows []struct {
		models.Workspace
		Role string
	}
	err := s.DB.WithContext(ctx).Table("workspaces w").
		Select("w.*, m.role").
		Joins("JOIN workspace_members m ON m.workspace_id=w.id").
		Where("m.user_id=?", user).Order("w.name,w.id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]sdk.Workspace, 0, len(rows))
	for _, row := range rows {
		nav, err := readNavigation(row.Navigation)
		if err != nil {
			return nil, err
		}
		item := workspaceView(row.Workspace, nav)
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
	if err := validateDefinition(&definition); err != nil {
		return sdk.Workspace{}, err
	}
	record := models.Workspace{ID: id, Name: name, CreatedBy: creator, CreatedAt: s.Now().Unix(),
		ItemCode: definition.ItemCode, ItemName: definition.ItemName, ItemIcon: definition.ItemIcon}
	nav, err := setNavigation(&record, definition.Navigation)
	if err != nil {
		return sdk.Workspace{}, err
	}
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

func workspaceView(record models.Workspace, nav []sdk.NavigationAlias) sdk.Workspace {
	return sdk.Workspace{ID: record.ID, Name: record.Name, CreatedAt: record.CreatedAt, Role: sdk.RoleAdmin,
		ItemCode: record.ItemCode, ItemName: record.ItemName, ItemIcon: record.ItemIcon, Navigation: nav}
}

func (s *Service) ItemCode(ctx context.Context, workspaceID string) (string, error) {
	var record models.Workspace
	err := s.DB.WithContext(ctx).Select("item_code").Take(&record, "id=?", workspaceID).Error
	return record.ItemCode, err
}

func (s *Service) UpdateItemDefinition(ctx context.Context, actor string, req sdk.UpdateItemDefinitionRequest) (sdk.Workspace, error) {
	return s.UpdateNamespace(ctx, actor, req, nil)
}

func validMenuName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= scope.MaxItemNameLength &&
		strings.IndexFunc(name, unicode.IsControl) < 0
}

func validateDefinition(req *sdk.UpdateItemDefinitionRequest) error {
	if !scope.ValidItemCode(req.ItemCode) {
		return errors.New("条目代码须以小写字母开头，最多 32 个字符，可包含数字和连字符，且不能与系统路径冲突")
	}
	req.ItemName = strings.TrimSpace(req.ItemName)
	if req.ItemName == "" || !validMenuName(req.ItemName) {
		return errors.New("条目名称须包含 1–40 个可显示字符")
	}
	if req.ItemIcon != "" && !scope.ValidItemIcon(req.ItemIcon) {
		return errors.New("条目图标无效")
	}
	return nil
}

func (s *Service) UpdateNamespace(ctx context.Context, actor string, req sdk.UpdateItemDefinitionRequest, meta *database.ResourceWrite) (sdk.Workspace, error) {
	if err := validateDefinition(&req); err != nil {
		return sdk.Workspace{}, err
	}
	id := scope.ID(ctx)
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return sdk.Workspace{}, err
	}
	defer tx.Rollback()
	var membership models.WorkspaceMember
	if err := tx.Take(&membership, "workspace_id=? AND user_id=? AND role=?", id, actor, sdk.RoleAdmin).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = database.ErrNotFound
		}
		return sdk.Workspace{}, err
	}
	var record models.Workspace
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&record, "id=?", id).Error; err != nil {
		return sdk.Workspace{}, err
	}
	record.ItemCode, record.ItemName = req.ItemCode, req.ItemName
	if req.ItemIcon != "" {
		record.ItemIcon = req.ItemIcon
	}
	nav, err := setNavigation(&record, req.Navigation)
	if err != nil {
		return sdk.Workspace{}, err
	}
	if err := tx.Model(&record).Select("item_code", "item_name", "item_icon", "navigation").Updates(&record).Error; err != nil {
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
		if err := s.Permissions.RemoveMember(tx, id, user); err != nil {
			return err
		}
		if s.ItemFollowers != nil {
			if err := s.ItemFollowers.RemoveWorkspaceFollower(ctx, tx, id, user); err != nil {
				return err
			}
		}
		err = tx.Delete(&models.WorkspaceMember{}, "workspace_id=? AND user_id=?", id, user).Error
	} else {
		err = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "user_id"}}, DoUpdates: clause.AssignmentColumns([]string{"role"})}).
			Create(&models.WorkspaceMember{WorkspaceID: id, UserID: user, Role: role}).Error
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

package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
)

type duplicateNameError string

func (e duplicateNameError) Error() string { return fmt.Sprintf("用户名 %q 已存在", string(e)) }

// CreateUser returns the Web one-time password and separate API token once.
func (s *Service) CreateUser(ctx context.Context, id, name, email, role string) (agentuse.User, string, string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return agentuse.User{}, "", "", err
	}
	return s.createUserWithOTP(ctx, id, name, email, role)
}

// CreateBootstrapAdmin creates the first administrator before an email is known.
func (s *Service) CreateBootstrapAdmin(ctx context.Context, email string) (agentuse.User, string, string, error) {
	if strings.TrimSpace(email) != "" {
		return s.CreateUser(ctx, "", "admin", email, agentuse.RoleAdmin)
	}
	return s.createUserWithOTP(ctx, "", "admin", pendingAdminEmail, agentuse.RoleAdmin)
}

func (s *Service) createUserWithOTP(ctx context.Context, id, name, email, role string) (agentuse.User, string, string, error) {
	password := identity.NewToken("otp_")
	hash := identity.HashSecret(password)
	u, token, err := s.createUser(ctx, id, name, email, role, hash)
	if err != nil {
		return agentuse.User{}, "", "", err
	}
	return u, token, password, nil
}

func (s *Service) createUser(ctx context.Context, id, name, email, role string, oneTimeHash string) (agentuse.User, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 191 {
		return agentuse.User{}, "", errors.New("用户名须为 1 到 191 个字符")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		id = uuid.NewString()
	} else if !identity.ValidUserID(id) {
		return agentuse.User{}, "", errors.New("用户 id 只能用字母、数字和 . _ - : @,最长 128 个字符")
	}
	if role != agentuse.RoleAdmin && role != agentuse.RoleUser {
		return agentuse.User{}, "", fmt.Errorf("未知角色 %q", role)
	}
	u := agentuse.User{ID: id, Name: name, Email: email, Role: role, CreatedAt: s.Now().Unix()}
	token := identity.NewToken("ut_")
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return agentuse.User{}, "", err
	}
	defer tx.Rollback()
	instanceRole := role
	if workspace.Bound(ctx) {
		instanceRole = agentuse.RoleUser
	}
	account := models.User{
		ID: u.ID, Name: u.Name, Role: instanceRole, Email: email, TokenHash: identity.HashSecret(token),
		OneTimePasswordHash: &oneTimeHash, CreatedAt: u.CreatedAt,
	}
	err = tx.Create(&account).Error
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			var existing int64
			tx.Rollback()
			if s.DB.WithContext(ctx).Model(&models.User{}).Where("email=?", email).Count(&existing).Error == nil && existing > 0 {
				return agentuse.User{}, "", ErrEmailInUse
			}
			if s.DB.WithContext(ctx).Model(&models.User{}).Where("id=?", id).Count(&existing).Error == nil && existing > 0 {
				return agentuse.User{}, "", fmt.Errorf("用户 id %q 已存在", id)
			}
			return agentuse.User{}, "", duplicateNameError(name)
		}
		return agentuse.User{}, "", err
	}
	if err := tx.Create(&models.WorkspaceMember{WorkspaceID: workspace.ID(ctx), UserID: u.ID, Role: role}).Error; err != nil {
		return agentuse.User{}, "", err
	}
	if err := tx.Commit().Error; err != nil {
		return agentuse.User{}, "", err
	}
	s.Changes.Publish(notification.Change{WorkspaceID: workspace.ID(ctx), Resource: "users", ID: u.ID})
	return u, token, nil
}

// ResetUserToken 给用户换一个新的登录令牌，旧的立即失效。
func (s *Service) ResetUserToken(ctx context.Context, id string) (agentuse.User, string, error) {
	token := identity.NewToken("ut_")
	u, err := s.GetUser(ctx, id)
	if err != nil {
		return agentuse.User{}, "", err
	}
	if err := s.DB.WithContext(ctx).Model(&models.User{}).Where("id=?", id).Update("token_hash", identity.HashSecret(token)).Error; err != nil {
		return agentuse.User{}, "", err
	}
	s.Changes.Publish(notification.Change{Resource: "users", ID: u.ID})
	return u, token, nil
}

func lookupUser(q *gorm.DB) (agentuse.User, error) {
	var u agentuse.User
	err := q.Model(&models.User{}).Select("id,name,role,created_at,email").Take(&u).Error
	return u, database.RecordError(err)
}

func (s *Service) GetUser(ctx context.Context, id string) (agentuse.User, error) {
	return lookupUser(s.DB.WithContext(ctx).Where("id=?", id))
}

// FirstAdmin 是最早建的管理员，服务第一次启动自动建的 admin 一般就是它。
func (s *Service) FirstAdmin(ctx context.Context) (agentuse.User, error) {
	return lookupUser(s.DB.WithContext(ctx).Where("role=?", agentuse.RoleAdmin).Order("created_at,id"))
}

func (s *Service) UserByToken(ctx context.Context, token string) (agentuse.User, error) {
	return lookupUser(s.DB.WithContext(ctx).Where("token_hash=?", identity.HashSecret(token)))
}

func (s *Service) CountUsers(ctx context.Context) (int, error) {
	var n int64
	err := s.DB.WithContext(ctx).Model(&models.User{}).Count(&n).Error
	return int(n), err
}

func (s *Service) ListUsers(ctx context.Context) ([]agentuse.User, error) {
	var out []agentuse.User
	err := database.WorkspaceUsers(ctx, s.DB).Order("u.created_at,u.name").Find(&out).Error
	return out, err
}

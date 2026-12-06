package user

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/notification"
	"gorm.io/gorm"
)

var userIDRe = regexp.MustCompile(`^[A-Za-z0-9._:@-]{1,128}$`)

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
	} else if !userIDRe.MatchString(id) {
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
	if _, err := database.Exec(ctx, s.DB, database.ResetUserTokenUpdate, identity.HashSecret(token), id); err != nil {
		return agentuse.User{}, "", err
	}
	s.Changes.Publish(notification.Change{Resource: "users", ID: u.ID})
	return u, token, nil
}

func (s *Service) GetUser(ctx context.Context, id string) (agentuse.User, error) {
	return database.ScanUser(database.Row(ctx, s.DB, database.GetUserSelect, id))
}

// FirstAdmin 是最早建的管理员，服务第一次启动自动建的 admin 一般就是它。
func (s *Service) FirstAdmin(ctx context.Context) (agentuse.User, error) {
	return database.ScanUser(database.Row(ctx, s.DB,
		database.FirstAdminSelect, agentuse.RoleAdmin))
}

func (s *Service) UserByToken(ctx context.Context, token string) (agentuse.User, error) {
	return database.ScanUser(database.Row(ctx, s.DB,
		database.UserByTokenSelect, identity.HashSecret(token)))
}

func (s *Service) UserByBrowserSession(ctx context.Context, token string) (agentuse.User, error) {
	if !strings.HasPrefix(token, browserSessionPrefix) {
		return agentuse.User{}, database.ErrNotFound
	}
	return database.ScanUser(database.Row(ctx, s.DB, database.UserByBrowserSessionSelect, identity.HashSecret(token), s.Now().Unix()))
}

func (s *Service) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := database.Row(ctx, s.DB, database.CountUsersSelect).Scan(&n)
	return n, err
}

func (s *Service) ListUsers(ctx context.Context) ([]agentuse.User, error) {
	rows, err := database.Rows(ctx, s.DB, `SELECT u.id,u.name,m.role,u.created_at,u.email FROM users u
 JOIN workspace_members m ON m.user_id=u.id WHERE m.workspace_id=? ORDER BY u.created_at,u.name`, workspace.ID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []agentuse.User{}
	for rows.Next() {
		u, err := database.ScanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

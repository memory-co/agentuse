package user

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/memory-co/agentuse/internal/identity"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	browserSessionPrefix = "bs_"
	BrowserSessionAge    = 30 * 24 * time.Hour
)

var (
	ErrEmailInUse         = errors.New("email is already registered")
	ErrInvalidEmail       = errors.New("enter a valid email address")
	ErrInvalidPassword    = errors.New("use 8 or more characters, up to 72 UTF-8 bytes")
	ErrInvalidCredentials = errors.New("email or password is incorrect")
	ErrPasswordChange     = errors.New("one-time password must be replaced")
	// Compare unknown accounts at the same cost as a password mismatch.
	unknownPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("unused"), bcrypt.DefaultCost)
)

func normalizeEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 254 {
		return "", ErrInvalidEmail
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, unicode.IsSpace) {
		return "", ErrInvalidEmail
	}
	return strings.ToLower(value), nil
}

func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < 8 || len(password) > 72 || !utf8.ValidString(password) || strings.ContainsFunc(password, unicode.IsControl) {
		return ErrInvalidPassword
	}
	return nil
}

func hashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (s *Service) InviteUser(ctx context.Context, email, role string) (agentuse.User, string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return agentuse.User{}, "", err
	}
	local, _, _ := strings.Cut(email, "@")
	name := []rune(local)
	u, _, password, err := s.CreateUser(ctx, "", string(name[:min(len(name), 191)]), email, role)
	var nameConflict duplicateNameError
	if errors.As(err, &nameConflict) {
		u, _, password, err = s.CreateUser(ctx, "", string(name[:min(len(name), 174)])+identity.NewID("-"), email, role)
	}
	if err != nil {
		return agentuse.User{}, "", err
	}
	return u, password, nil
}

// CreateAdmin is used only by first startup, when the operator may set a
// password directly instead of receiving an initial one-time password.
func (s *Service) CreateAdmin(ctx context.Context, email, password string) (agentuse.User, string, string, error) {
	if password == "" {
		return s.CreateUser(ctx, "", "admin", email, agentuse.RoleAdmin)
	}
	hash, err := hashPassword(password)
	if err != nil {
		return agentuse.User{}, "", "", err
	}
	u, token, err := s.createUser(ctx, "", "admin", email, agentuse.RoleAdmin, nil, &hash)
	return u, token, "", err
}

// PasswordLogin exchanges a valid password for a browser session. The first
// sign-in consumes the temporary password in the same transaction as activation.
func (s *Service) PasswordLogin(ctx context.Context, email, password, newPassword string) (string, error) {
	email, err := normalizeEmail(email)
	if err != nil || password == "" || len(password) > 72 {
		return "", ErrInvalidCredentials
	}
	var account models.User
	err = s.DB.WithContext(ctx).Select("id", "password_hash", "one_time_password_hash").Take(&account, "email=?", email).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if account.OneTimePasswordHash != nil && account.PasswordHash == nil &&
		subtle.ConstantTimeCompare([]byte(*account.OneTimePasswordHash), []byte(identity.HashSecret(password))) == 1 {
		if newPassword == "" {
			return "", ErrPasswordChange
		}
		if newPassword == password {
			return "", ErrInvalidPassword
		}
		hash, err := hashPassword(newPassword)
		if err != nil {
			return "", err
		}
		return s.startBrowserSession(ctx, account.ID, func(tx *gorm.DB) error {
			result := tx.Model(&models.User{}).Where("id=? AND one_time_password_hash=? AND password_hash IS NULL", account.ID, *account.OneTimePasswordHash).
				Updates(map[string]any{"password_hash": hash, "one_time_password_hash": nil})
			if result.Error == nil && result.RowsAffected == 0 {
				return ErrInvalidCredentials
			}
			return result.Error
		})
	}
	hash := unknownPasswordHash
	if account.PasswordHash != nil {
		hash = []byte(*account.PasswordHash)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || account.PasswordHash == nil || newPassword != "" {
		return "", ErrInvalidCredentials
	}
	return s.startBrowserSession(ctx, account.ID, func(tx *gorm.DB) error {
		var current int64
		if err := tx.Model(&models.User{}).Where("id=? AND password_hash=?", account.ID, *account.PasswordHash).Count(&current).Error; err != nil {
			return err
		}
		if current == 0 {
			return ErrInvalidCredentials
		}
		return nil
	})
}

// SetPassword replaces the password through the local Server CLI and revokes
// existing browser sessions in the same transaction.
func (s *Service) SetPassword(ctx context.Context, id, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result := tx.Model(&models.User{}).Where("id=?", id).
		Updates(map[string]any{"password_hash": hash, "one_time_password_hash": nil})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return database.ErrNotFound
	}
	if err := tx.Delete(&models.BrowserSession{}, "user_id=?", id).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

func (s *Service) startBrowserSession(ctx context.Context, id string, verifyAccount func(*gorm.DB) error) (string, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := verifyAccount(tx); err != nil {
		return "", err
	}
	now := s.Now()
	if err := tx.Delete(&models.BrowserSession{}, "expires_at <= ?", now.Unix()).Error; err != nil {
		return "", err
	}
	token := identity.NewToken(browserSessionPrefix)
	session := models.BrowserSession{TokenHash: identity.HashSecret(token), UserID: id, ExpiresAt: now.Add(BrowserSessionAge).Unix()}
	if err := tx.Create(&session).Error; err != nil {
		return "", err
	}
	if err := tx.Commit().Error; err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) EndBrowserSession(ctx context.Context, token string) error {
	if !strings.HasPrefix(token, browserSessionPrefix) {
		return nil
	}
	return s.DB.WithContext(ctx).Delete(&models.BrowserSession{}, "token_hash=?", identity.HashSecret(token)).Error
}

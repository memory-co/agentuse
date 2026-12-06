package user

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/mail"
	"net/url"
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
	// Reserved for CLI bootstrap and never accepted as a sign-in or invitation address.
	pendingAdminEmail    = "bootstrap-admin@agentuse.invalid"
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
	if len(value) > 254 || strings.EqualFold(value, pendingAdminEmail) {
		return "", ErrInvalidEmail
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, unicode.IsSpace) {
		return "", ErrInvalidEmail
	}
	return strings.ToLower(value), nil
}

func ActivationURL(page, email, password string) string {
	values := url.Values{"otp": {password}}
	if email == pendingAdminEmail {
		values.Set("setup", "1")
	} else {
		values.Set("email", email)
	}
	return page + "#" + values.Encode()
}

func hashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < 8 || len(password) > 72 || !utf8.ValidString(password) || strings.ContainsFunc(password, unicode.IsControl) {
		return "", ErrInvalidPassword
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
		var count int64
		if err := tx.Model(&models.User{}).Where("id=? AND password_hash=?", account.ID, *account.PasswordHash).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrInvalidCredentials
		}
		return nil
	})
}

// ActivateBootstrapAdmin binds the email, consumes the OTP and creates a browser
// session in one transaction. Existing invitations cannot use this flow.
func (s *Service) ActivateBootstrapAdmin(ctx context.Context, email, password, newPassword string) (string, error) {
	if !strings.HasPrefix(password, "otp_") || len(password) > 72 {
		return "", ErrInvalidCredentials
	}
	hash := identity.HashSecret(password)
	pending := func(db *gorm.DB) *gorm.DB {
		return db.Where("email=? AND role=? AND one_time_password_hash=? AND password_hash IS NULL", pendingAdminEmail, agentuse.RoleAdmin, hash)
	}
	var account models.User
	err := pending(s.DB.WithContext(ctx)).Select("id").Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if newPassword == "" {
		return "", ErrPasswordChange
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return "", err
	}
	if newPassword == password {
		return "", ErrInvalidPassword
	}
	passwordHash, err := hashPassword(newPassword)
	if err != nil {
		return "", err
	}
	return s.startBrowserSession(ctx, account.ID, func(tx *gorm.DB) error {
		result := pending(tx.Model(&models.User{})).Where("id=?", account.ID).
			Updates(map[string]any{"email": email, "password_hash": passwordHash, "one_time_password_hash": nil})
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
			return ErrEmailInUse
		}
		if result.Error == nil && result.RowsAffected != 1 {
			return ErrInvalidCredentials
		}
		return result.Error
	})
}

// ResetOneTimePassword invalidates both password forms and browser sessions.
// The caller is the local Server CLI, and API tokens have their own lifecycle.
func (s *Service) ResetOneTimePassword(ctx context.Context, id string) (string, error) {
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	password := identity.NewToken("otp_")
	result := tx.Model(&models.User{}).Where("id=?", id).
		Updates(map[string]any{"password_hash": nil, "one_time_password_hash": identity.HashSecret(password)})
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", database.ErrNotFound
	}
	if err := tx.Delete(&models.BrowserSession{}, "user_id=?", id).Error; err != nil {
		return "", err
	}
	if err := tx.Commit().Error; err != nil {
		return "", err
	}
	return password, nil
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

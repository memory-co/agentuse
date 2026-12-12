package user

import (
	"context"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
)

const (
	BrowserJWTKeySize = 32
	BrowserSessionAge = 24 * time.Hour
	browserIssuer     = "agentuse-server"
	browserAudience   = "agentuse-browser"
)

type browserClaims struct {
	jwt.RegisteredClaims
	AuthVersion int64 `json:"ver"`
}

func (s *Service) ConfigureBrowserJWT(key []byte) error {
	if len(key) != BrowserJWTKeySize {
		return errors.New("browser JWT signing key must be 32 bytes")
	}
	s.browserJWTKey = append([]byte(nil), key...)
	return nil
}

func (s *Service) signBrowserSession(id string, version int64) (string, error) {
	if len(s.browserJWTKey) != BrowserJWTKeySize {
		return "", errors.New("browser JWT signing is not configured")
	}
	now := s.Now()
	claims := browserClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: browserIssuer, Subject: id, Audience: jwt.ClaimStrings{browserAudience},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(BrowserSessionAge)),
		},
		AuthVersion: version,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.browserJWTKey)
}

func (s *Service) verifyBrowserSession(token string) (browserClaims, error) {
	var claims browserClaims
	if token == "" || len(token) > 2048 || len(s.browserJWTKey) != BrowserJWTKeySize {
		return claims, database.ErrNotFound
	}
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) {
		return s.browserJWTKey, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithStrictDecoding(),
		jwt.WithIssuer(browserIssuer), jwt.WithAudience(browserAudience), jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(), jwt.WithTimeFunc(s.Now))
	if err != nil || claims.Subject == "" || claims.IssuedAt == nil || claims.AuthVersion < 1 {
		return browserClaims{}, database.ErrNotFound
	}
	return claims, nil
}

func (s *Service) UserByBrowserSession(ctx context.Context, token string) (agentuse.User, error) {
	claims, err := s.verifyBrowserSession(token)
	if err != nil {
		return agentuse.User{}, err
	}
	return lookupUser(s.DB.WithContext(ctx).Where("id=? AND auth_version=? AND password_hash IS NOT NULL", claims.Subject, claims.AuthVersion))
}

// BrowserWorkspacePrincipal revalidates the signing claims and current role on
// the caller's database executor, including within an attachment transaction.
func (s *Service) BrowserWorkspacePrincipal(ctx context.Context, q *gorm.DB, token string) (id, role string, err error) {
	claims, err := s.verifyBrowserSession(token)
	if err != nil {
		return "", "", err
	}
	err = database.WorkspaceUsers(ctx, q).Select("u.id,m.role").Where("u.id=? AND u.auth_version=? AND u.password_hash IS NOT NULL", claims.Subject, claims.AuthVersion).Row().Scan(&id, &role)
	return id, role, err
}

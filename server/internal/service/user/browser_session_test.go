package user

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestBrowserJWTValidation(t *testing.T) {
	now := time.Unix(1800000000, 0)
	s := &Service{Now: func() time.Time { return now }}
	if err := s.ConfigureBrowserJWT(bytes.Repeat([]byte{1}, BrowserJWTKeySize)); err != nil {
		t.Fatal(err)
	}
	token, err := s.signBrowserSession("account", 3)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := s.verifyBrowserSession(token)
	if err != nil || claims.Subject != "account" || claims.AuthVersion != 3 {
		t.Fatal("signed JWT should identify the account and its version", err)
	}
	parts := strings.Split(token, ".")
	other, err := s.signBrowserSession("another-account", 3)
	if err != nil {
		t.Fatal(err)
	}
	parts[1] = strings.Split(other, ".")[1]
	if _, err := s.verifyBrowserSession(strings.Join(parts, ".")); err == nil {
		t.Fatal("a changed JWT payload must fail signature verification")
	}
	now = now.Add(BrowserSessionAge)
	if _, err := s.verifyBrowserSession(token); err == nil {
		t.Fatal("JWT must be rejected at its expiration")
	}
	now = now.Add(-BrowserSessionAge)
	if err := s.ConfigureBrowserJWT(bytes.Repeat([]byte{2}, BrowserJWTKeySize)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.verifyBrowserSession(token); err == nil {
		t.Fatal("JWT must be rejected after a signing key change")
	}
}

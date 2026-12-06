package controller

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func TestInviteAndActivateEmailAccount(t *testing.T) {
	e := newEnv(t, Config{})
	_, admin := e.user("root", agentuse.RoleAdmin)
	_, member := e.user("member", agentuse.RoleUser)
	post := func(token, path string, body, out any) *http.Response {
		return e.req(token, http.MethodPost, path, body, out, "Content-Type", "application/json")
	}
	path := "/api/workspaces/default/users/invitations"
	invite := inviteUserBody{Email: "  Alice@Example.com ", Role: agentuse.RoleUser}
	if code := post(member, path, invite, nil).StatusCode; code != http.StatusForbidden {
		t.Fatalf("member invitation: %d", code)
	}
	var result userInvitation
	resp := post(admin, path, invite, &result)
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Cache-Control") != "no-store" ||
		result.User.Email != "alice@example.com" || result.OneTimePassword == "" ||
		!strings.Contains(result.LoginURL, "/default/explorer#") {
		t.Fatalf("invitation response: %d, email %q", resp.StatusCode, result.User.Email)
	}
	link, err := url.Parse(result.LoginURL)
	if err != nil || link.RawQuery != "" {
		t.Fatal("unexpected invitation URL")
	}
	fragment, err := url.ParseQuery(link.Fragment)
	if err != nil || fragment.Get("email") != result.User.Email || fragment.Get("otp") != result.OneTimePassword {
		t.Fatal("invitation credentials must be in the URL fragment")
	}
	if code := post(admin, path, invite, nil).StatusCode; code != http.StatusConflict {
		t.Fatalf("duplicate email should conflict: %d", code)
	}
	var members []agentuse.User
	e.req(admin, http.MethodGet, "/api/workspaces/default/users", nil, &members)
	found := false
	for _, item := range members {
		if item.ID == result.User.ID && item.Email == result.User.Email && item.Role == agentuse.RoleUser {
			found = true
		}
	}
	if !found {
		t.Fatal("invited account is missing from the workspace")
	}
	loginPath := "/api/login/email"
	login := emailLoginBody{Email: "ALICE@example.com", Password: result.OneTimePassword}
	var state emailLoginResult
	resp = post("", loginPath, login, &state)
	if resp.StatusCode != http.StatusOK || !state.PasswordChangeRequired || cookie(resp) != nil {
		t.Fatalf("initial login: %d, change required: %t", resp.StatusCode, state.PasswordChangeRequired)
	}
	if code := e.code(result.OneTimePassword, http.MethodGet, "/api/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("one-time password was accepted as a bearer token: %d", code)
	}
	login.NewPassword = result.OneTimePassword
	if code := post("", loginPath, login, nil).StatusCode; code != http.StatusBadRequest {
		t.Fatalf("one-time password reused as the regular password: %d", code)
	}
	login.NewPassword = "a chosen password"

	// Both requests can verify the one-time password concurrently, but only
	// one can consume it and create a session.
	var wg sync.WaitGroup
	answers := make(chan *http.Response, 2)
	for range 2 {
		wg.Go(func() { answers <- post("", loginPath, login, nil) })
	}
	wg.Wait()
	close(answers)
	var session *http.Cookie
	successes := 0
	for answer := range answers {
		switch answer.StatusCode {
		case http.StatusOK:
			successes++
			session = cookie(answer)
		case http.StatusUnauthorized:
		default:
			t.Fatalf("concurrent activation: %d", answer.StatusCode)
		}
	}
	if successes != 1 || session == nil || !session.HttpOnly {
		t.Fatalf("activation created %d sessions", successes)
	}
	if code := post("", loginPath, emailLoginBody{Email: login.Email, Password: login.Password}, nil).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("one-time password replay: %d", code)
	}
	var me agentuse.User
	resp = e.req("", http.MethodGet, "/api/me", nil, &me, "Cookie", session.Name+"="+session.Value)
	if resp.StatusCode != http.StatusOK || me.ID != result.User.ID || me.Email != result.User.Email {
		t.Fatalf("browser session account: %d %+v", resp.StatusCode, me)
	}
	resp = e.req("", http.MethodPost, "/api/logout", nil, nil, "Cookie", session.Name+"="+session.Value)
	if cleared := cookie(resp); resp.StatusCode != http.StatusNoContent || cleared == nil || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("logout should clear the session cookie: %d", resp.StatusCode)
	}
	if code := e.req("", http.MethodGet, "/api/me", nil, nil).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("request without a session cookie: %d", code)
	}
	if code := e.req("", http.MethodGet, "/api/me", nil, nil, "Cookie", session.Name+"="+session.Value).StatusCode; code != http.StatusOK {
		t.Fatalf("existing JWT remains valid until expiry or account reset: %d", code)
	}
	resp = post("", loginPath, emailLoginBody{Email: login.Email, Password: login.NewPassword}, &state)
	if resp.StatusCode != http.StatusOK || state.PasswordChangeRequired || cookie(resp) == nil {
		t.Fatalf("password sign-in: %d, change required: %t", resp.StatusCode, state.PasswordChangeRequired)
	}
}

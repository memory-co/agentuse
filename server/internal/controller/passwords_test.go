package controller

import (
	"context"
	"net/http"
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
		!strings.HasSuffix(result.LoginURL, "/default/explorer") || strings.Contains(result.LoginURL, result.OneTimePassword) {
		t.Fatalf("invitation response: %d, email %q", resp.StatusCode, result.User.Email)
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
	if resp.StatusCode != http.StatusNoContent || cookie(resp).MaxAge >= 0 ||
		e.code(session.Value, http.MethodGet, "/api/me", nil) != http.StatusUnauthorized {
		t.Fatalf("logout should revoke the browser session: %d", resp.StatusCode)
	}
	resp = post("", loginPath, emailLoginBody{Email: login.Email, Password: login.NewPassword}, &state)
	if resp.StatusCode != http.StatusOK || state.PasswordChangeRequired || cookie(resp) == nil {
		t.Fatalf("password sign-in: %d, change required: %t", resp.StatusCode, state.PasswordChangeRequired)
	}
}

func TestLegacyUserEnablesEmailSignIn(t *testing.T) {
	e := newEnv(t, Config{})
	admin, token := e.user("root", agentuse.RoleAdmin)
	other, _ := e.user("other", agentuse.RoleUser)
	body := setupPasswordBody{Email: "root@example.com", Password: "a chosen password"}
	path := "/api/me/password"
	if resp := e.req(token, http.MethodPost, path, body, nil, "Content-Type", "application/json", actAsHeader, other.ID); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("setup through impersonation: %d", resp.StatusCode)
	}
	resp := e.req(token, http.MethodPost, path, body, nil, "Content-Type", "application/json")
	if resp.StatusCode != http.StatusNoContent || cookie(resp) == nil {
		t.Fatalf("setup: %d", resp.StatusCode)
	}
	u, err := e.st.UserService.UserByToken(context.Background(), token)
	if err != nil || u.ID != admin.ID || u.Email != body.Email {
		t.Fatalf("API token should still work: %+v, %v", u, err)
	}
	if code := e.code("", http.MethodPost, "/api/login", loginBody{Token: token}); code != http.StatusUnauthorized {
		t.Fatalf("legacy browser login accepted after email setup: %d", code)
	}
	if resp := e.req(token, http.MethodPost, path, body, nil, "Content-Type", "application/json"); resp.StatusCode != http.StatusConflict {
		t.Fatalf("repeating email setup: %d", resp.StatusCode)
	}
}

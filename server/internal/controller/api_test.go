package controller

import (
	"context"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/service"
	"net/http"
	"strings"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	deviceservice "github.com/memory-co/agentuse/server/internal/service/device"
)

func TestAuth(t *testing.T) {
	e := newEnv(t, Config{})
	_, adminTok := e.user("root", agentuse.RoleAdmin)
	alice, aliceTok := e.user("alice", agentuse.RoleUser)

	if c := e.code("", "GET", "/api/me", nil); c != http.StatusUnauthorized {
		t.Fatalf("no token: %d", c)
	}
	if c := e.code("ut_bad", "GET", "/api/me", nil); c != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", c)
	}
	var me agentuse.User
	if e.req(aliceTok, "GET", "/api/me", nil, &me); me.ID != alice.ID {
		t.Fatalf("me: %+v", me)
	}
	// 网页用 cookie
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/me", nil)
	req.AddCookie(e.browserSession(alice))
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != http.StatusOK {
		t.Fatalf("cookie: %d", resp.StatusCode)
	}
	if c := e.code(aliceTok, "GET", "/api/users", nil); c != http.StatusForbidden {
		t.Fatalf("user on admin api: %d", c)
	}
	if c := e.code(adminTok, "GET", "/api/users", nil); c != http.StatusOK {
		t.Fatalf("admin api: %d", c)
	}
	// 带 X-Agentuse-User 但就是自己：不算代为
	if r := e.req(aliceTok, "GET", "/api/me", nil, nil, actAsHeader, alice.ID); r.StatusCode != http.StatusOK {
		t.Fatalf("act as self: %d", r.StatusCode)
	}
	if r := e.req(adminTok, "GET", "/api/me", nil, nil, actAsHeader, "has space"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("act as invalid id: %d", r.StatusCode)
	}
}

func TestActAsUser(t *testing.T) {
	e := newEnv(t, Config{})
	_, adminTok := e.user("root", agentuse.RoleAdmin)
	alice, aliceTok, _, _ := e.st.UserService.CreateUser(context.Background(), "alice", "alice", "alice@example.test", agentuse.RoleUser)

	if r := e.req(adminTok, "GET", "/api/me", nil, nil, actAsHeader, "u_10086"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("acting user must already exist: %d", r.StatusCode)
	}
	// 代为 alice 添加的 device 挂在 alice 下
	var d agentuse.Device
	if r := e.req(adminTok, "POST", "/api/devices", map[string]string{"name": "x"}, &d, actAsHeader, alice.ID); r.StatusCode != http.StatusCreated || d.UserID != alice.ID {
		t.Fatalf("create device as alice: %d %+v", r.StatusCode, d)
	}
	// 代为用户时就是普通用户权限
	if r := e.req(adminTok, "GET", "/api/users", nil, nil, actAsHeader, alice.ID); r.StatusCode != http.StatusForbidden {
		t.Fatalf("admin api as user: %d", r.StatusCode)
	}
	// 普通用户令牌不能带
	if r := e.req(aliceTok, "GET", "/api/me", nil, nil, actAsHeader, "u_10086"); r.StatusCode != http.StatusForbidden {
		t.Fatalf("user token with header: %d", r.StatusCode)
	}
}

func TestLoginUsesEmailAndIssuesABrowserSession(t *testing.T) {
	e := newEnv(t, Config{})
	alice, token := e.user("alice", agentuse.RoleUser)
	if code := e.req("", "GET", "/api/me", nil, nil, "Cookie", cookieName+"="+token).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("API token accepted as browser cookie: %d", code)
	}
	if code := e.code("", "POST", "/api/login", map[string]string{"token": token}); code != http.StatusNotFound {
		t.Fatalf("legacy login still available: %d", code)
	}
	if resp := e.req("", "GET", "/login?token="+token, nil, nil); cookie(resp) != nil {
		t.Fatal("legacy link created a session")
	}
	if code := e.req("", "POST", "/api/login/email", "{", nil, "Content-Type", "application/json").StatusCode; code != http.StatusBadRequest {
		t.Fatalf("bad JSON: %d", code)
	}

	const password = "新密码 +%\";$()&!"
	resp := e.req("", "POST", "/api/login/email", emailLoginBody{Email: alice.Email, Password: e.oneTimePasswords[alice.ID], NewPassword: password}, nil,
		"Content-Type", "application/json", "X-Forwarded-Proto", "https")
	session := cookie(resp)
	if resp.StatusCode != http.StatusOK || session == nil || session.Secure || !session.HttpOnly || session.Value == password || session.Value == token {
		t.Fatalf("invalid session cookie: %d", resp.StatusCode)
	}
	if code := e.code(session.Value, "GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("browser session accepted as API token: %d", code)
	}
	var me agentuse.User
	if r := e.req("", "GET", "/api/me", nil, &me, "Cookie", session.String()); r.StatusCode != http.StatusOK || me.ID != alice.ID || me.Email != alice.Email {
		t.Fatalf("session account: %d %+v", r.StatusCode, me)
	}
	secure := newEnv(t, Config{PublicURL: "https://agentuse.example.com"})
	u, _ := secure.user("alice", agentuse.RoleUser)
	if !secure.browserSession(u).Secure {
		t.Fatal("cookie should be Secure with an HTTPS public address")
	}
}

func cookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == cookieName {
			return c
		}
	}
	return nil
}

func TestUsersAPI(t *testing.T) {
	e := newEnv(t, Config{PublicURL: "https://agentuse.example.com"})
	_, adminTok := e.user("root", agentuse.RoleAdmin)

	var created agentuse.CreatedUser
	if r := e.req(adminTok, "POST", "/api/users", agentuse.CreateUserRequest{ID: "u_1", Name: "alice", Email: "alice@example.test"}, &created); r.StatusCode != http.StatusCreated ||
		created.User.Role != agentuse.RoleUser || created.User.Email != "alice@example.test" ||
		!strings.HasPrefix(created.LoginURL, "https://agentuse.example.com/default/explorer#") || created.OneTimePassword == "" {
		t.Fatalf("create: %d", r.StatusCode)
	}
	if c := e.code(adminTok, "POST", "/api/users", map[string]string{"name": "no-email"}); c != http.StatusBadRequest {
		t.Fatalf("missing email: %d", c)
	}
	if c := e.code(adminTok, "POST", "/api/users", agentuse.CreateUserRequest{Name: "duplicate", Email: "ALICE@example.test"}); c != http.StatusConflict {
		t.Fatalf("duplicate email: %d", c)
	}
	if c := e.code(adminTok, "POST", "/api/users", "nope"); c != http.StatusBadRequest {
		t.Fatalf("bad json: %d", c)
	}
	old := created.Token
	if r := e.req(adminTok, "POST", "/api/users/u_1/token", nil, &created); r.StatusCode != 200 || created.Token == old {
		t.Fatalf("reset: %d %+v", r.StatusCode, created)
	}
	if c := e.code(old, "GET", "/api/me", nil); c != http.StatusUnauthorized {
		t.Fatalf("old token: %d", c)
	}
	if c := e.code(adminTok, "POST", "/api/users/nobody/token", nil); c != http.StatusNotFound {
		t.Fatalf("reset unknown: %d", c)
	}
	var users []agentuse.User
	if e.req(adminTok, "GET", "/api/users", nil, &users); len(users) != 2 {
		t.Fatalf("list: %+v", users)
	}
}

func TestHarnessesAPIIsOnlyADeviceReportView(t *testing.T) {
	e := newEnv(t, Config{})
	u, token := e.user("alice", agentuse.RoleUser)
	e.deviceWith(u, "custom-local")
	var hs []agentuse.Harness
	if r := e.req(token, "GET", "/api/harnesses", nil, &hs); r.StatusCode != 200 || len(hs) != 1 || hs[0].Name != "custom-local" {
		t.Fatal(r.StatusCode, hs)
	}
	if code := e.code(token, "POST", "/api/harnesses", map[string]string{"name": "server-config"}); code != http.StatusMethodNotAllowed {
		t.Fatal("server harness registration still enabled", code)
	}
}

// deviceWith 建一台 u 的、已上报 harnesses 的 device。
func (e *env) deviceWith(u agentuse.User, harnesses ...string) agentuse.Device {
	e.t.Helper()
	ctx := context.Background()
	d, _ := e.st.DeviceService.CreateDevice(ctx, u.ID, "laptop")
	d, _, _ = enrollDevice(e.t, e.st, d.SetupToken, "")
	var rep []deviceservice.ReportedHarness
	for _, h := range harnesses {
		rep = append(rep, deviceservice.ReportedHarness{Name: h})
	}
	e.st.DeviceService.DeviceConnected(ctx, d, rep)
	return d
}

func TestAgentsAPI(t *testing.T) {
	e := newEnv(t, Config{})
	alice, aliceTok := e.user("alice", agentuse.RoleUser)
	_, bobTok := e.user("bob", agentuse.RoleUser)
	d := e.deviceWith(alice, "claude", "codex")

	var a agentuse.Agent
	if r := e.req(aliceTok, "POST", "/api/agents", agentuse.CreateAgentRequest{ID: "coder", AgentConfig: agentuse.AgentConfig{Name: "写代码", Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: "claude"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: "claude"}}}}, &a); r.StatusCode != http.StatusCreated || a.ID != "coder" {
		t.Fatalf("create: %d %+v", r.StatusCode, a)
	}
	if c := e.code(aliceTok, "POST", "/api/agents", agentuse.CreateAgentRequest{AgentConfig: agentuse.AgentConfig{Name: "x", Manager: agentuse.AgentRuntime{DeviceID: d.ID, Harness: "ghost"}, Executors: []agentuse.AgentRuntime{{DeviceID: d.ID, Harness: "claude"}}}}); c != http.StatusBadRequest {
		t.Fatalf("bad runtime: %d", c)
	}
	if c := e.code(aliceTok, "POST", "/api/agents", "["); c != http.StatusBadRequest {
		t.Fatalf("bad json: %d", c)
	}
	if c := e.code(bobTok, "GET", "/api/agents/coder", nil); c != http.StatusNotFound {
		t.Fatalf("bob get: %d", c)
	}
	base := a.CurrentVersionID
	var v agentuse.AgentVersion
	body := map[string]any{"base_version_id": base, "name": a.Name, "description": "新说明", "manager": a.Manager, "executors": a.Executors, "assets": []any{}}
	if r := e.req(aliceTok, "POST", "/api/agents/coder/versions", body, &v); r.StatusCode != 201 || v.Version != 2 || v.Description != "新说明" {
		t.Fatalf("publish: %d %+v", r.StatusCode, v)
	}
	if c := e.code(aliceTok, "POST", "/api/agents/coder/versions", body); c != http.StatusConflict {
		t.Fatalf("stale base: %d", c)
	}
	body["base_version_id"], body["manager"] = v.ID, agentuse.AgentRuntime{DeviceID: d.ID, Harness: "codex"}
	if r := e.req(aliceTok, "POST", "/api/agents/coder/versions", body, &v); r.StatusCode != 201 || v.Version != 3 || v.Manager.Harness != "codex" {
		t.Fatalf("runtime: %d %+v", r.StatusCode, v)
	}
	if c := e.code(aliceTok, "POST", "/api/agents/coder/versions", "x"); c != http.StatusBadRequest {
		t.Fatalf("bad json: %d", c)
	}
	var list []agentuse.Agent
	if e.req(aliceTok, "GET", "/api/agents", nil, &list); len(list) != 1 {
		t.Fatalf("list: %+v", list)
	}
	if e.req(bobTok, "GET", "/api/agents", nil, &list); len(list) != 0 {
		t.Fatalf("bob list: %+v", list)
	}
	if c := e.code(aliceTok, "GET", "/api/agents/coder", nil); c != http.StatusOK {
		t.Fatalf("get: %d", c)
	}
	if c := e.code(bobTok, "DELETE", "/api/agents/coder", nil); c != http.StatusNotFound {
		t.Fatalf("bob delete: %d", c)
	}
	if c := e.code(aliceTok, "DELETE", "/api/agents/coder", nil); c != http.StatusNoContent {
		t.Fatalf("delete: %d", c)
	}
}

func enrollDevice(t *testing.T, s *service.Service, token, hostname string) (agentuse.Device, []byte, error) {
	t.Helper()
	credentials, err := securews.ImportDeviceKey(token)
	if err != nil {
		t.Fatal(err)
	}
	policy := securews.Policy{ServerNonce: "test enrollment"}
	proof, err := credentials.EnrollmentProof(policy, hostname)
	if err != nil {
		t.Fatal(err)
	}
	return s.DeviceService.Enroll(context.Background(), policy, proof)
}

func TestDevicesAPI(t *testing.T) {
	e := newEnv(t, Config{})
	_, aliceTok := e.user("alice", agentuse.RoleUser)
	_, bobTok := e.user("bob", agentuse.RoleUser)

	// 不带请求体也能建
	var v deviceView
	if r := e.req(aliceTok, "POST", "/api/devices", nil, &v); r.StatusCode != http.StatusCreated || v.Name != "" ||
		v.SetupToken == "" || v.SetupServerPin == "" || !strings.Contains(v.SetupCommand, "TOKEN='"+v.SetupToken+"'") || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected setup response: %d", r.StatusCode)
	}
	if c := e.code(aliceTok, "POST", "/api/devices", "{"); c != http.StatusBadRequest {
		t.Fatalf("bad json: %d", c)
	}
	var list []deviceView
	if e.req(aliceTok, "GET", "/api/devices", nil, &list); len(list) != 1 || list[0].SetupCommand != "" || list[0].SetupToken != "" {
		t.Fatalf("list: %+v", list)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	register := func(token, pin string) (*securews.Credentials, securews.AuthResult, error) {
		key, err := securews.ImportDeviceKey(token)
		if err != nil {
			return nil, securews.AuthResult{}, err
		}
		channel, policy, err := securews.ConnectForEnrollment(ctx, e.ts.URL, pin, key)
		if err != nil {
			return nil, securews.AuthResult{}, err
		}
		defer channel.Close()
		proof, err := key.EnrollmentProof(policy, "host")
		if err != nil {
			return nil, securews.AuthResult{}, err
		}
		if err = channel.Write(ctx, proof); err != nil {
			return nil, securews.AuthResult{}, err
		}
		var result securews.AuthResult
		err = channel.Read(ctx, &result)
		return key, result, err
	}
	original := v.SetupToken
	if _, _, err := register(original, strings.Repeat("0", 64)); err == nil {
		t.Fatal("enrollment trusted a different Server")
	}
	credentials, reg, err := register(original, v.SetupServerPin)
	if err != nil || reg.Type != "enrolled" || reg.DeviceID != v.ID {
		t.Fatal("enrollment failed", err)
	}
	if _, err := credentials.SetCertificate(reg.Certificate, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, again, err := register(original, v.SetupServerPin); err != nil || again.Type != "enrolled" || again.DeviceID != v.ID {
		t.Fatal("private key could not be imported again", err)
	}

	var after []deviceView
	if e.req(aliceTok, "GET", "/api/devices", nil, &after); after[0].SetupCommand != "" || after[0].SetupToken != "" || after[0].Name != "host" {
		t.Fatalf("after register: %+v", after)
	}
	if c := e.code("", "POST", "/api/client/register", map[string]string{"token": "legacy"}); c != http.StatusUpgradeRequired {
		t.Fatalf("reuse setup token: %d", c)
	}
	if c := e.code("", "POST", "/api/client/register", "x"); c != http.StatusUpgradeRequired {
		t.Fatalf("register bad json: %d", c)
	}
	if c := e.code("dk_retired", "GET", "/api/client/me", nil); c != http.StatusUpgradeRequired {
		t.Fatalf("device me: %d", c)
	}
	if c := e.code("", "GET", "/api/client/me", nil); c != http.StatusUpgradeRequired {
		t.Fatalf("device me without key: %d", c)
	}

	// 只能为已上报的执行器设置使用范围。
	if c := e.code(aliceTok, "PUT", "/api/devices/"+v.ID+"/harnesses/claude", harnessScopeBody{Scope: agentuse.HarnessNamespace}); c != http.StatusNotFound {
		t.Fatalf("share unreported: %d", c)
	}
	if c := e.code(aliceTok, "PUT", "/api/devices/"+v.ID+"/harnesses/claude", "x"); c != http.StatusBadRequest {
		t.Fatalf("scope bad json: %d", c)
	}
	d, _ := e.st.DeviceService.GetDevice(context.Background(), agentuse.User{Role: agentuse.RoleAdmin}, reg.DeviceID)
	e.st.DeviceService.DeviceConnected(context.Background(), d, []deviceservice.ReportedHarness{{Name: "claude"}})
	if r := e.req(aliceTok, "PUT", "/api/devices/"+v.ID+"/harnesses/claude", harnessScopeBody{Scope: agentuse.HarnessNamespace}, &v); r.StatusCode != 200 || v.Harnesses[0].Scope != agentuse.HarnessNamespace {
		t.Fatalf("scope: %d %+v", r.StatusCode, v)
	}

	for _, invalid := range []any{map[string]bool{"enabled": true}, map[string]string{}, harnessScopeBody{Scope: "public"}} {
		if c := e.code(aliceTok, "PUT", "/api/devices/"+v.ID+"/harnesses/claude", invalid); c != 400 {
			t.Fatal("invalid scope", c)
		}
	}

	// 重置：新安装命令，旧密钥失效
	if c := e.code(bobTok, "POST", "/api/devices/"+v.ID+"/reset", nil); c != http.StatusNotFound {
		t.Fatalf("bob reset: %d", c)
	}
	if r := e.req(aliceTok, "POST", "/api/devices/"+v.ID+"/reset", nil, &v); r.StatusCode != 200 || v.SetupCommand == "" || v.Status != agentuse.DevicePending || len(v.Harnesses) != 0 {
		t.Fatalf("reset: %d %+v", r.StatusCode, v)
	}
	if _, old, err := register(original, v.SetupServerPin); err != nil || old.Type != "rejected" {
		t.Fatal("old private key was not rejected", err)
	}
	if channel, _, err := securews.Authenticate(ctx, e.ts.URL, credentials); err == nil {
		channel.Close()
		t.Fatal("old certificate accepted")
	}
	if _, replacement, err := register(v.SetupToken, v.SetupServerPin); err != nil || replacement.Type != "enrolled" {
		t.Fatal("replacement failed", err)
	}

	if c := e.code("dk_retired", "GET", "/api/client/me", nil); c != http.StatusUpgradeRequired {
		t.Fatalf("old key after reset: %d", c)
	}

	if c := e.code(bobTok, "DELETE", "/api/devices/"+v.ID, nil); c != http.StatusNotFound {
		t.Fatalf("bob delete: %d", c)
	}
	if c := e.code(aliceTok, "DELETE", "/api/devices/"+v.ID, nil); c != http.StatusNoContent {
		t.Fatalf("delete: %d", c)
	}
}

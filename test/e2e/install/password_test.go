package install

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/test/e2e/e2eutil"
)

var (
	adminActivationPattern = regexp.MustCompile(`管理员设置密码链接\(只显示这一次\): (http://\S+)`)
	serverAddressPattern   = regexp.MustCompile(`agentuse 服务已启动: (http://\S+)`)
)

func adminActivation(t *testing.T, output string) url.Values {
	t.Helper()
	match := adminActivationPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		t.Fatal("administrator setup link missing")
	}
	link, err := url.Parse(match[1])
	if err != nil || link.RawQuery != "" {
		t.Fatal("administrator setup link is invalid")
	}
	values, err := url.ParseQuery(link.Fragment)
	if err != nil || values.Get("otp") == "" || (values.Get("email") == "" && values.Get("setup") != "1") {
		t.Fatal("administrator setup link is missing its activation fragment")
	}
	return values
}

func submitPassword(t *testing.T, address, email, password, next string) *http.Response {
	t.Helper()
	return submitEmailLogin(t, address, map[string]any{"email": email, "password": password, "new_password": next})
}

func submitEmailLogin(t *testing.T, address string, credentials map[string]any) *http.Response {
	t.Helper()
	body, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(address+"/api/login/email", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func activateAdmin(t *testing.T, address string, activation url.Values, password string) *http.Cookie {
	t.Helper()
	resp := submitPassword(t, address, activation.Get("email"), activation.Get("otp"), password)
	if resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 {
		t.Fatalf("setting administrator password: HTTP %d", resp.StatusCode)
	}
	return resp.Cookies()[0]
}

func TestResetAdminPasswordRequiresNewSignIn(t *testing.T) {
	e2eutil.Skip(t)
	bin := e2eutil.Binary(t, "agentuse-server")
	home := t.TempDir()
	server := e2eutil.StartServer(t, bin, home)
	first := adminActivation(t, server.Proc.Output())
	password := "first administrator password"
	session := activateAdmin(t, server.URL, first, password)
	server.Proc.Stop()

	restart := func(flags ...string) (*e2eutil.Proc, string) {
		args := []string{"start", "--addr", "127.0.0.1:0", "--db", filepath.Join(home, "server.db")}
		cmd := exec.Command(bin, append(args, flags...)...)
		cmd.Env = e2eutil.Env(home)
		process := e2eutil.Start(t, cmd)
		var address string
		e2eutil.WaitFor(t, 10*time.Second, "Server restart", func() bool {
			match := serverAddressPattern.FindStringSubmatch(process.Output())
			if match == nil {
				return false
			}
			address = match[1]
			return true
		})
		return process, address
	}
	assertSession := func(address string, session *http.Cookie, want int) {
		req, err := http.NewRequest(http.MethodGet, address+"/api/me", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("browser session: HTTP %d, want %d", resp.StatusCode, want)
		}
	}
	restarted, address := restart()
	assertSession(address, session, http.StatusOK)
	restarted.Stop()

	process, address := restart("--reset-admin-password")
	reset := adminActivation(t, process.Output())
	if reset.Get("otp") == first.Get("otp") {
		t.Fatal("reset reused the original one-time password")
	}
	if code := submitPassword(t, address, reset.Get("email"), password, "").StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("old browser password: HTTP %d", code)
	}
	assertSession(address, session, http.StatusUnauthorized)
	if strings.Contains(process.Output(), "管理员 API 令牌(只显示这一次)") {
		t.Fatal("password reset affected the API token")
	}
	newSession := activateAdmin(t, address, reset, "new administrator password")
	assertSession(address, newSession, http.StatusOK)
	assertSession(address, session, http.StatusUnauthorized)
}

func TestBootstrapAdminSetsEmailFromOneTimeLink(t *testing.T) {
	e2eutil.Skip(t)
	bin := e2eutil.Binary(t, "agentuse-server")
	home := t.TempDir()
	cmd := exec.Command(bin, "start", "--addr", "127.0.0.1:0", "--db", filepath.Join(home, "server.db"))
	cmd.Env = e2eutil.Env(home)
	process := e2eutil.Start(t, cmd)
	var address string
	e2eutil.WaitFor(t, 10*time.Second, "Server startup without administrator email", func() bool {
		match := serverAddressPattern.FindStringSubmatch(process.Output())
		if match == nil {
			return false
		}
		address = match[1]
		return true
	})
	link := adminActivation(t, process.Output())
	if link.Get("setup") != "1" || link.Has("email") {
		t.Fatal("expected a setup link with no email")
	}
	otp := link.Get("otp")
	setup := func(email, proof, newPassword string) *http.Response {
		return submitEmailLogin(t, address, map[string]any{
			"setup": true, "email": email, "password": proof, "new_password": newPassword,
		})
	}
	const email = "new-admin@example.test"
	const chosen = "a chosen administrator password"
	if resp := setup("", otp, ""); resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 0 {
		t.Fatalf("setup verification: HTTP %d", resp.StatusCode)
	}
	if code := setup(email, "otp_wrong", chosen).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("setup with invalid OTP: HTTP %d", code)
	}
	if code := setup("invalid email", otp, chosen).StatusCode; code != http.StatusBadRequest {
		t.Fatalf("setup with invalid email: HTTP %d", code)
	}
	if resp := setup(email, otp, chosen); resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 {
		t.Fatalf("setting email and password: HTTP %d", resp.StatusCode)
	}
	if code := setup("other@example.test", otp, chosen).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("setup link replay: HTTP %d", code)
	}
	if resp := submitPassword(t, address, email, chosen, ""); resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 {
		t.Fatalf("sign in with newly bound email: HTTP %d", resp.StatusCode)
	}
}

package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/memory-co/agentuse/internal/securews"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/memory-co/agentuse/internal/testdb"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	server "github.com/memory-co/agentuse/server/internal/controller"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/security"
	"github.com/memory-co/agentuse/server/internal/service"
)

// 管理命令只走 HTTP API:用 httptest 起服务，命令行建用户、列用户、重置令牌。
func TestServerAdminCommands(t *testing.T) {
	st, err := service.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	ts := httptest.NewUnstartedServer(nil)
	ts.Config.Handler = server.New(st, server.Config{PublicURL: "http://" + ts.Listener.Addr().String(), Logger: log.New(io.Discard, "", 0)})
	ts.Start()
	defer ts.Close()
	_, adminTok, _, _ := st.UserService.CreateUser(ctx, "", "admin", "admin@example.test", agentuse.RoleAdmin)
	_, userTok, _, _ := st.UserService.CreateUser(ctx, "", "bob", "bob@example.test", agentuse.RoleUser)

	dir := t.TempDir()
	cfg := filepath.Join(dir, "server-cli.json")
	t.Setenv("AGENTUSE_SERVER", "")
	t.Setenv("AGENTUSE_TOKEN", "")
	quiet(t)

	if code := Main([]string{"user", "list", "-config", cfg}); code != 1 {
		t.Fatalf("没登录应该失败: %d", code)
	}
	if code := Main([]string{"login", "-server", ts.URL, "-token", userTok, "-config", cfg}); code != 1 {
		t.Fatalf("普通用户令牌 login 应该失败: %d", code)
	}
	if code := Main([]string{"login", "-server", ts.URL, "-token", adminTok, "-config", cfg}); code != 0 {
		t.Fatalf("login: %d", code)
	}
	if code := Main([]string{"user", "create", "alice", "--email", "alice@example.test", "-id", "u_10086", "-config", cfg}); code != 0 {
		t.Fatalf("user create: %d", code)
	}
	u, err := st.UserService.GetUser(ctx, "u_10086")
	if err != nil || u.Name != "alice" || u.Role != agentuse.RoleUser {
		t.Fatalf("created: %v %+v", err, u)
	}
	if code := Main([]string{"user", "list", "-json", "-config", cfg}); code != 0 {
		t.Fatalf("user list: %d", code)
	}
	if code := Main([]string{"user", "token", "u_10086", "-config", cfg}); code != 0 {
		t.Fatalf("user token: %d", code)
	}
	if code := Main([]string{"user", "token", "nobody", "-config", cfg}); code != 1 {
		t.Fatalf("不存在的用户: %d", code)
	}
	// 参数优先于配置文件:用普通用户令牌调管理命令被拒
	if code := Main([]string{"user", "list", "-token", userTok, "-config", cfg}); code != 1 {
		t.Fatalf("普通用户令牌应该被拒: %d", code)
	}
	if code := Main([]string{"user", "create", "-id", "x"}); code != 2 {
		t.Fatalf("缺用户名应该是用法错误: %d", code)
	}
}

func quiet(t *testing.T) {
	devnull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	out, errOut := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = devnull, devnull
	t.Cleanup(func() { os.Stdout, os.Stderr = out, errOut; devnull.Close() })
}

func TestBootstrapAdmin(t *testing.T) {
	st, err := service.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	const email = "admin@example.test"
	if err := bootstrapAdmin(ctx, st, "http://h:1", email, false, false); err != nil {
		t.Fatal(err)
	}
	tok := regexp.MustCompile(`令牌\(只显示这一次\): (ut_\w+)`).FindStringSubmatch(logs.String())
	activation := func() string {
		t.Helper()
		match := regexp.MustCompile(`设置密码链接\(只显示这一次\): (http://\S+)`).FindStringSubmatch(logs.String())
		if len(match) != 2 {
			t.Fatal("administrator setup URL missing")
		}
		link, err := url.Parse(match[1])
		if err != nil || link.Host != "h:1" || link.RawQuery != "" {
			t.Fatal("invalid administrator setup URL")
		}
		fields, err := url.ParseQuery(link.Fragment)
		if err != nil || fields.Get("email") != email || fields.Get("otp") == "" {
			t.Fatal("missing activation credentials")
		}
		return fields.Get("otp")
	}
	if tok == nil {
		t.Fatal("initial API token missing")
	}
	otp := activation()
	if u, err := st.UserService.UserByToken(ctx, tok[1]); err != nil || !u.IsAdmin() || u.Email != email {
		t.Fatalf("admin: %v %+v", err, u)
	}

	oldSession, err := st.UserService.PasswordLogin(ctx, email, otp, "chosen password")
	if err != nil || oldSession == "" {
		t.Fatalf("first sign-in: %v", err)
	}

	// 再启动：什么都不做
	logs.Reset()
	if err := bootstrapAdmin(ctx, st, "http://h:1", "", false, false); err != nil || logs.Len() != 0 {
		t.Fatalf("second start: %v %q", err, logs.String())
	}
	if err := bootstrapAdmin(ctx, st, "http://h:1", "", false, true); err != nil {
		t.Fatal(err)
	}
	replacement := activation()
	if replacement == otp {
		t.Fatal("reset did not replace the one-time password")
	}
	if _, err := st.UserService.PasswordLogin(ctx, email, "chosen password", ""); err == nil {
		t.Fatal("old administrator password is still valid")
	}
	if _, err := st.UserService.UserByBrowserSession(ctx, oldSession); err == nil {
		t.Fatal("old browser session is still valid")
	}
	if _, err := st.UserService.UserByToken(ctx, tok[1]); err != nil {
		t.Fatal("password reset changed the API token", err)
	}
	if session, err := st.UserService.PasswordLogin(ctx, email, replacement, "another chosen password"); err != nil || session == "" {
		t.Fatalf("sign in after reset: %v", err)
	}
	logs.Reset()
	// -reset-admin-token:旧令牌失效
	if err := bootstrapAdmin(ctx, st, "http://h:1", "", true, false); err != nil || !strings.Contains(logs.String(), "已重置") {
		t.Fatalf("reset: %v %q", err, logs.String())
	}
	if _, err := st.UserService.UserByToken(ctx, tok[1]); err == nil {
		t.Fatal("old admin token should be invalid")
	}
}

func TestDisplayAddr(t *testing.T) {
	for in, want := range map[string]string{"[::]:8080": "localhost:8080", "0.0.0.0:80": "localhost:80", "127.0.0.1:9": "127.0.0.1:9"} {
		a, _ := net.ResolveTCPAddr("tcp", in)
		if got := displayAddr(a); got != want {
			t.Errorf("displayAddr(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestBindFailureLeavesRunningServerDeviceStateUntouched(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	t.Setenv("HOME", root)
	path := filepath.Join(root, "server.db")
	st, err := service.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	u, _, _, err := st.UserService.CreateUser(ctx, "admin", "admin", "admin@example.test", agentuse.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	id, key := "running", "test-key"
	if err = st.DB.WithContext(ctx).Create(&models.Node{Namespace: "default", ID: id, Owner: u.ID, Name: id, ClientID: &id, ClientPublicKeyHash: &key, ClientStatus: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err = Start(context.Background(), []string{"--addr", listener.Addr().String(), "--db", path, "--files-dir", filepath.Join(root, "files")}, true, securews.Enrollment{}, "", nil, true); err == nil {
		t.Fatal("second Server acquired occupied port")
	}
	var status string
	if err = st.DB.WithContext(ctx).Model(&models.Node{}).Select("client_status").Where("id=?", id).Row().Scan(&status); err != nil || status != "online" {
		t.Fatal("failed startup changed live device state", status, err)
	}
}

func TestServerUsageErrors(t *testing.T) {
	quiet(t)
	for _, args := range [][]string{
		{"user"}, {"user", "nope"}, {"user", "token"}, {"user", "create"}, {"login"}, {"start", "-bogus"},
	} {
		if code := Main(args); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

func TestStartUsesSelectedBackendAndMigratesBeforeListening(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGENTUSE_SECURITY_KEY", base64.RawURLEncoding.EncodeToString(security.RandomKey()))
	driver, dsn := testdb.Config(t)
	if driver == "sqlite" {
		dsn = filepath.Join(t.TempDir(), "server.db")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	err = Start(context.Background(), []string{"--addr", listener.Addr().String(), "--db-driver", driver, "--db", dsn, "--files-dir", t.TempDir()}, true, securews.Enrollment{}, "", nil, true)
	if err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatal("expected listener failure after database initialization", err)
	}
	db, err := database.OpenConfig(database.Config{Driver: driver, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !db.Connection().Migrator().HasTable("v2_schema_migrations") {
		t.Fatal("CLI did not initialize the selected database")
	}
}

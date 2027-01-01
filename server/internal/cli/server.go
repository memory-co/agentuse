package cli

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/clientprofile"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/securews"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	server "github.com/memory-co/agentuse/server/internal/controller"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/hub"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
	"github.com/memory-co/agentuse/server/internal/service"
	fileservice "github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/setting"
	upgradeservice "github.com/memory-co/agentuse/server/internal/service/upgrade"
	userservice "github.com/memory-co/agentuse/server/internal/service/user"
)

const serverUsage = `agentuse server —— agentuse 服务端

用法:
  agentuse start [-addr :8080] [-db 路径] [-public-url URL] [-dist 目录] [--admin-email EMAIL] [--reset-admin-password] [--reset-admin-token] [-pid-file 路径]
  agentuse server database export-v1|import-v2 迁移包.zip [-db 路径]
  agentuse server login -server URL -token 管理员 API 令牌
  agentuse server user create 用户名 --email EMAIL [-id 用户id] [-role user|admin]
  agentuse server user list [-json]
  agentuse server user token 用户id
  agentuse server upgrade [--wait] [-json]
  agentuse server upgrade check|status|history [-json]
  agentuse server version

start 是服务进程，database 仅限停服后离线迁移，迁移包含完整凭据。其余命令带用户令牌调 HTTP API，用户管理需要管理员权限,
服务地址和令牌按 -server/-token 参数 → AGENTUSE_SERVER/AGENTUSE_TOKEN → login 存的配置 的顺序找。
start 从参数、环境变量和 ~/.agentuse/settings.yaml 读取启动配置。服务端身份和签名密钥存储在数据库中。
MySQL 和 PostgreSQL 需要通过 AGENTUSE_SECURITY_KEY 提供稳定的加密密钥。
`

// Main 是服务端的 agentuse server。
func Main(args []string) int {
	return command.Dispatch("agentuse server", serverUsage, args, []command.Command{

		{Name: "database", Run: runDatabase},
		{Name: "channel", Run: runChannel},
		{Name: "login", Run: runLogin},
		{Name: "user", Run: runUser},
		{Name: "upgrade", Run: runUpgrade},
	})
}

func Start(parent context.Context, args []string, allowUpgrade bool, self securews.Enrollment, profiles string, ready chan<- struct{}, infra bool) error {
	var pending *upgradeservice.Restart
	var restartArgs []string
	err := serveServer(parent, args, allowUpgrade, self, profiles, ready, infra, func(plan upgradeservice.Restart, argv []string) { pending = &plan; restartArgs = argv })
	if err != nil || pending == nil {
		return err
	}
	if err = execServer(pending.Executable, restartArgs, os.Environ()); err == nil {
		return nil
	}
	pending.RecordFailure(err)
	if restoreErr := pending.Rollback(); restoreErr != nil {
		return fmt.Errorf("重启失败: %v; 恢复原版本失败: %w", err, restoreErr)
	}
	if restoreErr := execServer(pending.Executable, restartArgs, os.Environ()); restoreErr != nil {
		return fmt.Errorf("重启新版失败: %v; 启动恢复版本失败: %w", err, restoreErr)
	}
	return nil
}

func serveServer(parent context.Context, args []string, allowUpgrade bool, self securews.Enrollment, profiles string, ready chan<- struct{}, infra bool, onRestart func(upgradeservice.Restart, []string)) error {
	cfg, err := setting.LoadStartup(args)
	if err != nil {
		return err
	}
	var files *fileservice.Service
	switch cfg.Files.Backend {
	case "local":
		files, err = fileservice.NewLocal(cfg.Files.Directory)
	case "oss":
		files, err = fileservice.NewOSS(cfg.Files.OSS)
	case "s3":
		files, err = fileservice.NewS3(cfg.Files.S3)
	default:
		return errors.New("files-backend 必须是 local、oss 或 s3")
	}
	if err != nil {
		return err
	}

	if cfg.Database.Driver == "sqlite" && cfg.Database.DSN != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(cfg.Database.DSN), 0o700); err != nil {
			return err
		}
	}
	db, err := database.OpenConfig(cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, stop := context.WithCancel(parent)
	defer stop()
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	base := strings.TrimRight(cfg.PublicURL, "/")
	if base == "" {
		base = "http://" + displayAddr(ln.Addr())
	}
	sec := service.SecurityConfig{
		PublicURL: base, WSEncryption: cfg.WSEncryption,
		PrepareTimeout: cfg.PrepareTimeout, RunTimeout: cfg.RunTimeout,
	}
	settings := setting.Service{DB: db}
	material, err := settings.LoadSecurity(ctx, time.Now(), cfg.Security)
	if err != nil {
		return err
	}
	st, err := service.NewWithSecurity(db, sec, material, cfg.Metric)
	if err != nil {
		return err
	}
	defer func() { st.UpgradeService.Close() }()
	defer st.MetricService.Close()
	defer st.NodeService.Close()
	st.ProviderService.Disabled = !infra
	defer st.AssetService.Engine.Close()
	proxy, err := deviceproxy.New(ctx, deviceproxy.Config{
		Domain: cfg.ProxyPreviewDomain, PublicURL: cfg.PublicURL, WindowMiB: cfg.ProxyStreamWindowMiB, MaxStreams: cfg.ProxyMaxStreams,
	}, st, log.Default())
	if err != nil {
		return err
	}
	log.Printf("ServerID: %s", securews.ServerID(material.Identity.CA))
	if cfg.PIDFile != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.PIDFile), 0o700); err != nil {
			return err
		}
		pid := []byte(strconv.Itoa(os.Getpid()) + "\n")
		if err := os.WriteFile(cfg.PIDFile, pid, 0o600); err != nil {
			return err
		}
		defer func() {
			if saved, err := os.ReadFile(cfg.PIDFile); err == nil && string(saved) == string(pid) {
				_ = os.Remove(cfg.PIDFile)
			}
		}()
	}
	if err := st.ClientService.MarkAllDevicesOffline(ctx); err != nil {
		return err
	}
	if err := bootstrapAdmin(ctx, st, base, cfg.AdminEmail, cfg.ResetAdminToken, cfg.ResetAdminPassword); err != nil {
		return err
	}
	if missing := server.MissingDist(cfg.DistDir); len(missing) > 0 {
		log.Printf("%s 中以下平台的 agentuse 或 agentuse-proxy 文件缺失（%s），可能影响 Client 安装或端口预览。请重新运行 install.sh，或执行 make dist 后使用 -dist dist 启动",
			cfg.DistDir, strings.Join(missing, ", "))
	}

	svc := st
	transport := hub.New(svc, log.Default())
	svc.SetNotifier(transport)
	admin, err := st.UserService.FirstAdmin(ctx)
	if err != nil {
		return err
	}
	var local net.Listener
	var url, keyHash string
	var profile clientprofile.Profile
	if ready != nil {
		url, local, err = loopback(ln)
		if err != nil {
			return err
		}
		if local != nil {
			defer local.Close()
		}
		profile, keyHash, err = clientprofile.SelfProfile(profiles, url, securews.ServerID(material.Identity.CA))
		if err != nil {
			return err
		}
	}
	node, err := st.NodeService.EnsureSelf(ctx, self, admin.ID, keyHash, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("register Server node: %w", err)
	}
	executable, exeErr := os.Executable()
	if exeErr == nil {
		executable, exeErr = filepath.EvalSymlinks(strings.TrimSuffix(executable, " (deleted)"))
	}
	if exeErr != nil {
		executable = ""
	}
	hostname, _ := os.Hostname()
	restartRequests := make(chan upgradeservice.Restart)
	upgradeConfig := upgradeservice.Config{Context: ctx, Root: filepath.Join(cfg.StateDir, "upgrades"), Executable: executable, DistDir: cfg.DistDir, Instance: hostname, Log: log.Default()}
	if cfg.SelfUpgrade && allowUpgrade {
		upgradeConfig.Restart = func(callCtx context.Context, plan upgradeservice.Restart) error {
			select {
			case restartRequests <- plan:
				return nil
			case <-callCtx.Done():
				return callCtx.Err()
			}
		}
	}
	if err = svc.ConfigureUpgrade(upgradeConfig); err != nil {
		return err
	}
	st.AssetService.Engine.Grants = cfg.AssetAccess
	if err = st.ConfigureFiles(files); err != nil {
		return err
	}
	st.NodeService.ProcessExecutable = executable
	srv := server.New(st, server.Config{FileStore: files, ClientHandler: transport, Proxy: proxy, PublicURL: base, DistDir: cfg.DistDir, AttachmentMaxBytes: cfg.AttachmentMaxBytes, AttachmentConversationMaxBytes: cfg.AttachmentConversationMaxBytes})
	hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	if ready != nil {
		profile.DeviceID = *node.ClientID
		if err := profile.Write(filepath.Join(profiles, clientprofile.Self+".yaml")); err != nil {
			return err
		}
		if local != nil {
			go func() {
				if err := hs.Serve(local); err != nil && !errors.Is(err, http.ErrServerClosed) {
					log.Printf("local Server listener: %v", err)
					stop()
				}
			}()
		}
		close(ready)
	}
	go svc.Run(ctx)
	shutdownDone := make(chan struct{})
	go func() {
		var plan *upgradeservice.Restart
		select {
		case request := <-restartRequests:
			plan = &request
			stop()
		case <-ctx.Done():
		}
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := hs.Shutdown(sctx); err != nil {
			_ = hs.Close()
		}
		if plan != nil {
			argv := append(cfg.RestartArgs, "--config="+profiles)
			if _, port, _ := net.SplitHostPort(cfg.Addr); port == "0" {
				argv = append(argv, "--addr="+ln.Addr().String())
			}
			onRestart(*plan, argv)
		}
		close(shutdownDone)
	}()
	log.Printf("agentuse 服务已启动: %s (数据库 %s)", base, cfg.Database.Driver)
	err = hs.Serve(ln)
	stop()
	<-shutdownDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// bootstrapAdmin enrolls the first administrator and supports local credential resets.
func bootstrapAdmin(ctx context.Context, st *service.Service, base, email string, resetToken, resetPassword bool) error {
	n, err := st.UserService.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		admin, token, oneTime, err := st.UserService.CreateBootstrapAdmin(ctx, email)
		if err != nil {
			return err
		}
		log.Printf("已创建管理员 %s", admin.Name)
		log.Printf("管理员 API 令牌(只显示这一次): %s", token)
		log.Printf("管理员设置密码链接(只显示这一次): %s", userservice.ActivationURL(base+"/", admin.Email, oneTime))
		return nil
	}
	if !resetToken && !resetPassword {
		return nil
	}
	admin, err := st.UserService.FirstAdmin(ctx)
	if err != nil {
		return fmt.Errorf("找不到管理员: %w", err)
	}
	if email != "" && !strings.EqualFold(strings.TrimSpace(email), admin.Email) {
		return fmt.Errorf("管理员邮箱与现有账号不匹配")
	}
	if resetPassword {
		oneTime, err := st.UserService.ResetOneTimePassword(ctx, admin.ID)
		if err != nil {
			return err
		}
		log.Printf("管理员设置密码链接(只显示这一次): %s", userservice.ActivationURL(base+"/", admin.Email, oneTime))
	}
	if resetToken {
		_, token, err := st.UserService.ResetUserToken(ctx, admin.ID)
		if err != nil {
			return err
		}
		log.Printf("已重置管理员 API 令牌，旧令牌已失效")
		log.Printf("管理员 API 令牌(只显示这一次): %s", token)
	}
	return nil
}

func displayAddr(a net.Addr) string {
	host, port, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	if host == "" || host == "::" || host == "0.0.0.0" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

func runLogin(args []string) error {
	fs := command.NewFlags("agentuse server login")
	srvURL := fs.String("server", os.Getenv("AGENTUSE_SERVER"), "服务地址")
	token := fs.String("token", os.Getenv("AGENTUSE_TOKEN"), "管理员 API 令牌")
	path := fs.String("config", defaultClientConfig(), "保存到哪")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	if *srvURL == "" || *token == "" {
		return command.UsageErr("需要 -server 和 -token")
	}
	c := &agentuse.Client{BaseURL: strings.TrimRight(*srvURL, "/"), Token: *token}
	me, err := c.Me(context.Background(), "")
	if err != nil {
		return err
	}
	if me.Role != agentuse.RoleAdmin {
		return fmt.Errorf("%s 不是管理员，管理命令需要管理员令牌", me.Name)
	}
	if err := saveClientConfig(*path, clientConfig{Server: c.BaseURL, Token: c.Token}); err != nil {
		return err
	}
	fmt.Printf("已登录 %s(管理员 %s),配置已写入 %s\n", c.BaseURL, me.Name, *path)
	return nil
}

func runUser(args []string) error {
	if len(args) == 0 {
		return command.UsageErr("用法: agentuse server user create|list|token")
	}
	switch args[0] {
	case "create":
		return runUserCreate(args[1:])
	case "list":
		return runUserList(args[1:])
	case "token":
		return runUserToken(args[1:])
	}
	return command.UsageErr("未知命令 user %s", args[0])
}

// clientFlags 给管理命令加上 -server / -token / -config。
func clientFlags(name string) (*clientFlagSet, *flagsHolder) {
	fs := command.NewFlags(name)
	h := &flagsHolder{
		server: fs.String("server", "", "服务地址(默认 AGENTUSE_SERVER 或 login 存的配置)"),
		token:  fs.String("token", "", "用户令牌；用户管理需要管理员(默认 AGENTUSE_TOKEN 或 login 配置)"),
		config: fs.String("config", defaultClientConfig(), "login 存的配置文件"),
	}
	return &clientFlagSet{fs}, h
}

func runUserCreate(args []string) error {
	// 用户名放在最前面，后面才是参数:user create alice -id u_1
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return command.UsageErr("用法: agentuse server user create 用户名 --email EMAIL [-id 用户id] [-role user|admin]")
	}
	name := args[0]
	cf, h := clientFlags("agentuse server user create")
	id := cf.String("id", "", "用户 id,填接入方自己的 user id;不填生成 UUID")
	email := cf.String("email", "", "用户的登录邮箱")
	role := cf.String("role", agentuse.RoleUser, "角色: user / admin")
	if err := command.Parse(cf.FlagSet, args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*email) == "" {
		return command.UsageErr("创建用户需要 --email")
	}
	c, err := h.client()
	if err != nil {
		return err
	}
	res, err := c.CreateUser(context.Background(), agentuse.CreateUserRequest{ID: *id, Name: name, Email: *email, Role: *role})
	if err != nil {
		return err
	}
	fmt.Printf("已创建用户 %s(id %s,%s)\n邮箱: %s\n设置密码链接: %s\nAPI 令牌: %s\n",
		res.User.Name, res.User.ID, res.User.Role, res.User.Email, res.LoginURL, res.Token)
	return nil
}

func runUserList(args []string) error {
	cf, h := clientFlags("agentuse server user list")
	asJSON := cf.Bool("json", false, "输出 JSON")
	if err := command.Parse(cf.FlagSet, args); err != nil {
		return err
	}
	c, err := h.client()
	if err != nil {
		return err
	}
	users, err := c.ListUsers(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return command.PrintJSON(os.Stdout, users)
	}
	rows := [][]string{{"id", "用户名", "角色", "创建时间"}}
	for _, u := range users {
		rows = append(rows, []string{u.ID, u.Name, u.Role, time.Unix(u.CreatedAt, 0).Format("2006-01-02 15:04")})
	}
	command.PrintTable(os.Stdout, rows)
	return nil
}

func runUserToken(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return command.UsageErr("用法: agentuse server user token 用户id")
	}
	id := args[0]
	cf, h := clientFlags("agentuse server user token")
	if err := command.Parse(cf.FlagSet, args[1:]); err != nil {
		return err
	}
	c, err := h.client()
	if err != nil {
		return err
	}
	res, err := c.ResetUserToken(context.Background(), id)
	if err != nil {
		return err
	}
	fmt.Printf("%s(id %s)的新 API 令牌: %s(旧令牌已失效)\n", res.User.Name, res.User.ID, res.Token)
	return nil
}

// Use the API port when it accepts IPv4 loopback. A listener bound to
// another interface needs a private IPv4 listener, never the public URL.
func loopback(api net.Listener) (string, net.Listener, error) {
	addr := api.Addr().(*net.TCPAddr)
	local := net.IPv4(127, 0, 0, 1)
	if addr.IP.Equal(local) || addr.IP.Equal(net.IPv4zero) {
		return "http://127.0.0.1:" + strconv.Itoa(addr.Port), nil, nil
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	return "http://" + ln.Addr().String(), ln, nil
}

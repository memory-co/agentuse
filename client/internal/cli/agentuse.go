package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/memory-co/agentuse/client/internal/fileutil"
	services "github.com/memory-co/agentuse/client/internal/service"
	endpointservice "github.com/memory-co/agentuse/client/internal/service/endpoint"
	harnessservice "github.com/memory-co/agentuse/client/internal/service/harness"
	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	settingservice "github.com/memory-co/agentuse/client/internal/service/setting"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"golang.org/x/term"
)

const agentuseUsage = `agentuse —— 让这台电脑上的 CLI harness 从 agentuse 服务领活

用法:
  agentuse --protocol                             查看执行通道协议版本
  agentuse register [-profile 名称] [-server URL] [-server-pin 指纹]   粘贴设备私钥注册这台电脑
  agentuse start                                  启动 Client，连接 setting.yaml 选定的 Profile
  agentuse profile list | rename NAME NEW_NAME    查看或重命名 Profile
  agentuse ui [-open]                             本机 Conversation、Session 与 Run
  agentuse status                                 看本机的注册和连接状态
  agentuse harnesses [-json]                         看本机检测到哪些 harness
  agentuse conversation send <会话> --agents coder,reviewer "消息" | read | runs | wait | cancel
  agentuse context …                              执行身份、状态与附件
  agentuse page list | save | render               管理和导出数据页面
  agentuse version

register/profile/start/daemon/status/harnesses/conversation 支持 -config 指定 Profile 目录。
完整用法见 docs/client/cli.md。
`

// Main 是用户电脑上的 agentuse。
func Main(args []string) int {
	if len(args) == 1 && args[0] == "--protocol" {
		fmt.Println(protocol.ExecutionProtocol)
		return 0
	}
	return command.Dispatch("agentuse", agentuseUsage, args, []command.Command{
		{Name: "register", Run: runRegister},
		{Name: "profile", Run: runProfile},
		{Name: "start", Run: runStart},
		{Name: "daemon", Run: runDaemon},
		{Name: "ui", Run: runUI},
		{Name: "status", Run: runStatus},
		{Name: "harnesses", Run: runHarnesses},
		{Name: "conversation", Run: runConversation},
		{Name: "context", Run: runContext},
		{Name: "page", Run: runPage},
	})
}

func runRegister(args []string) error {
	fs := command.NewFlags("agentuse register")
	cfgPath := fs.String("config", endpointservice.DefaultPath(), "Profile 目录")
	server := fs.String("server", "", "服务地址，默认读取 Profile 的 server 字段")
	profile := fs.String("profile", "", "Profile 名称，默认按 Server 和 namespace 生成")
	pin := fs.String("server-pin", "", "Server CA 指纹（HTTP 首次注册且未预置指纹时必填）")
	workspaceID := fs.String("workspace", "", "预期的 Server 工作区 ID")
	token := fs.String("token", "", "Ed25519 私钥正文，默认安全读取标准输入")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	if *server == "" && *profile == "" {
		return command.UsageErr("需要 --profile 或 --server")
	}
	registrations := endpointservice.Service{Path: *cfgPath}
	if *server == "" {
		if _, err := registrations.GetProfile(*profile); err != nil {
			return fmt.Errorf("读取 Profile 失败（新建时请提供 --server）: %w", err)
		}
	}
	if *profile == "" && strings.HasPrefix(*server, "http://") && *pin == "" {
		return command.UsageErr("HTTP 注册需要可信的 -server-pin")
	}
	if *token == "" {
		var raw []byte
		var err error
		fd := int(os.Stdin.Fd())
		if term.IsTerminal(fd) {
			fmt.Fprint(os.Stderr, "粘贴设备私钥正文，然后按回车: ")
			raw, err = term.ReadPassword(fd)
			fmt.Fprintln(os.Stderr)
		} else {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, securews.MaxDeviceKeyText+1))
		}
		if err != nil {
			return fmt.Errorf("读取设备私钥: %w", err)
		}
		if len(strings.TrimSpace(string(raw))) == 0 {
			return command.UsageErr("需要输入设备私钥正文")
		}
		*token = string(raw)
	}
	cfg, err := registrations.RegisterProfile(context.Background(), *profile, *server, *pin, *token, *workspaceID)
	if err != nil {
		return fmt.Errorf("注册失败: %w", err)
	}
	fmt.Printf("注册成功: device %s，Profile 已写入 %s。重启 Client 后生效。\n", cfg.DeviceID, filepath.Join(*cfgPath, cfg.Name+".yaml"))
	return nil
}

func loadDaemonConfig(path string) (runservice.Config, error) {
	cfg, err := services.LoadConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, fmt.Errorf("这台电脑还没注册(%s 不存在):请在节点页面的 Client 管理中添加 Client,复制安装命令运行", path)
	}
	return cfg, err
}

// Independent of executable location, user, config, UI port and session root.
var clientInstanceName = "net.agentuse.client"

func runStart(args []string) error  { return runClient(args, true) }
func runDaemon(args []string) error { return runClient(args, false) }
func runClient(args []string, allowLocal bool) error {
	for {
		var pending *clientUpgrade
		err := serveClient(args, allowLocal, func(upgrade *clientUpgrade) { pending = upgrade })
		if pending == nil {
			return err
		}
		// All endpoint workers, local services and the Client lock have stopped.
		// Exec preserves the PID and the parent service manager.
		if err := pending.installAndExec(); err != nil {
			log.Printf("Client 升级失败: %v", err)
		}
	}
}

func serveClient(args []string, allowLocal bool, restart func(*clientUpgrade)) error {
	fs := command.NewFlags("agentuse daemon")
	cfgPath := fs.String("config", endpointservice.DefaultPath(), "Profile 目录")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	release, err := fileutil.LockInstance(clientInstanceName)
	if err != nil {
		return fmt.Errorf("获取 Client 实例锁失败: %w", err)
	}
	defer release()
	// Startup uses the full profile snapshot, independent of the interactive CLI's default server.
	settings, err := settingservice.New(filepath.Join(filepath.Dir(*cfgPath), "setting.yaml"))
	if err != nil {
		return err
	}
	cfg := runservice.Config{ConfigPath: *cfgPath, Settings: settings.Get()}
	ctx, stop := command.SignalContext()
	defer stop()
	sessions, err := startSessions(cfg)
	if err != nil {
		return err
	}

	unlock, err := fileutil.Lock(filepath.Join(sessions.Root, ".client.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	manager, err := services.New(*cfgPath, sessions)
	if err != nil {
		return err
	}
	if !allowLocal {
		profiles, err := manager.Endpoints.Registrations()
		if err != nil || !slices.ContainsFunc(profiles, func(p endpointservice.Profile) bool { return p.DeviceID != "" }) {
			manager.Close()
			if err != nil {
				return err
			}
			return fmt.Errorf("这台电脑还没注册，请在节点页面的 Client 管理中添加 Client")
		}
	}
	if clientUpgradeSupported() {
		manager.Upgrade = func(ctx context.Context, target string, beforeRestart func() error) error {
			upgrade, err := prepareClientUpgrade(ctx, target)
			if err != nil {
				return err
			}
			if err := beforeRestart(); err != nil {
				upgrade.cleanup()
				return err
			}
			restart(upgrade)
			stop()
			return nil
		}
	}
	if err = manager.Recover(ctx); err != nil {
		return err
	}
	if err = manager.Reconcile(ctx); err != nil {
		return err
	}
	if err = sessions.RecoverSessions(ctx); err != nil {
		return err
	}
	manager.FailOnEndpointError = !allowLocal
	closeUI, err := startLocalUI(cfg, sessions, manager, manager)
	if err != nil {
		return err
	}
	defer closeUI()
	if err = manager.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}

	return nil
}

func runStatus(args []string) error {
	fs := command.NewFlags("agentuse status")
	cfgPath := fs.String("config", endpointservice.DefaultPath(), "Profile 目录")
	profile := fs.String("profile", "", "指定 Profile 名称")
	endpointID := fs.String("endpoint", "", "本机页面显示的 endpoint ID")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	cfg, err := loadDaemonConfig(*cfgPath)
	if *profile != "" {
		if *endpointID != "" {
			return command.UsageErr("--profile 和 --endpoint 只能指定一个")
		}
		p, e := (endpointservice.Service{Path: *cfgPath}).GetProfile(*profile)
		if e != nil {
			return e
		}
		*endpointID = p.ID()
	}
	if *endpointID != "" {
		cfg, err = services.LoadConfigForServer(*cfgPath, *endpointID)
	}
	if err != nil {
		return err
	}
	conn := "正常(密钥有效)"
	ep, err := (endpointservice.Service{Path: *cfgPath}).GetProfile(cfg.ProfileName)
	if err != nil {
		return err
	}
	if ep.DeviceID == "" {
		conn = "未注册"
	} else if _, err := endpointservice.CheckKey(context.Background(), ep); err != nil {
		conn = "失败: " + err.Error()
	}
	command.PrintTable(os.Stdout, [][]string{
		{"Profile", cfg.ProfileName},
		{"服务", cfg.Server},
		{"device", cfg.DeviceID},
		{"工作区", cfg.WorkspaceID},
		{"endpoint", cfg.EndpointID},
		{"配置", *cfgPath},
		{"服务连通", conn},
		{"后台服务", ServiceStatus()},
		{"本机页面", localUIAddress(cfg)},
	})
	return nil
}

func runHarnesses(args []string) error {
	fs := command.NewFlags("agentuse harnesses")
	cfgPath := fs.String("config", endpointservice.DefaultPath(), "Profile 目录")
	asJSON := fs.Bool("json", false, "输出 JSON")
	install := fs.String("install", "", "导入用于本机调试的框架 ZIP")
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	cfg := harnessservice.Config{ConfigPath: *cfgPath}
	if *install != "" {
		reader, err := os.Open(*install)
		if err != nil {
			return err
		}
		defer reader.Close()
		local := harnessservice.Service{Root: harnessservice.HarnessRoot(cfg)}
		if _, err := local.Import(reader); err != nil {
			return err
		}
	}
	harnesses := harnessservice.ListHarnesses(cfg)
	if *asJSON {
		return command.PrintJSON(os.Stdout, harnesses)
	}
	rows := [][]string{{"名字", "命令", "版本"}}
	for _, a := range harnesses {
		path, ver := a.Path, a.Version
		switch {
		case a.Disabled:
			path, ver = "-", "已在配置里禁用"
		case !a.Found:
			path, ver = "-", "未安装"
		}
		rows = append(rows, []string{a.Name, path, ver})
	}
	command.PrintTable(os.Stdout, rows)
	return nil
}

func localUIAddress(cfg runservice.Config) string {
	if cfg.UIAddress() == "" {
		return "已关闭"
	}
	if b, e := os.ReadFile(localPath("ui.addr")); e == nil {
		return strings.TrimSpace(string(b))
	}
	return "http://" + cfg.UIAddress() + "（未启动）"
}

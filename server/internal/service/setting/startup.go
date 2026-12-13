// Package setting manages Server startup configuration and persisted settings.
package setting

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/metric"
)

type Startup struct {
	AssetAccess                    map[string]asset.Grant
	Metric                         metric.Config
	StateDir                       string
	Addr                           string
	PublicURL                      string
	DistDir                        string
	ProxyPreviewDomain             string
	PreviewSecurity                PreviewSecurity
	ProxyStreamWindowMiB           int
	ProxyMaxStreams                int
	Database                       database.Config
	Files                          FileStorage
	Security                       SecurityOptions
	WSEncryption                   *bool
	PrepareTimeout                 time.Duration
	RunTimeout                     time.Duration
	AttachmentMaxBytes             int64
	AttachmentConversationMaxBytes int64
	AdminEmail                     string
	ResetAdminToken                bool
	ResetAdminPassword             bool
	PIDFile                        string
	SelfUpgrade                    bool
	RestartArgs                    []string
}

type FileStorage struct {
	Backend   string
	Directory string
	S3        file.S3Config
	OSS       file.OSSConfig
}

func LoadStartup(args []string) (Startup, error) {
	home, _ := os.UserHomeDir()
	return loadStartup(args, filepath.Join(home, ".agentuse"))
}

func loadStartup(args []string, directory string) (Startup, error) {
	cfg := Startup{StateDir: directory}

	fs := command.NewFlags("agentuse-server start")
	fs.StringVar(&cfg.Metric.Driver, "metric-driver", command.EnvOr("AGENTUSE_METRIC_DRIVER", "database"), "指标存储：database、prometheus 或 remote")
	fs.StringVar(&cfg.Metric.Retention, "metric-retention", command.EnvOr("AGENTUSE_METRIC_RETENTION", "7d"), "本地指标保留时间")
	fs.StringVar(&cfg.Metric.WriteURL, "metric-remote-write-url", command.EnvOr("AGENTUSE_METRIC_REMOTE_WRITE_URL", ""), "Prometheus Remote Write 地址")
	fs.StringVar(&cfg.Metric.ReadURL, "metric-remote-read-url", command.EnvOr("AGENTUSE_METRIC_REMOTE_READ_URL", ""), "Prometheus Remote Read 地址")
	fs.StringVar(&cfg.Metric.QueryURL, "metric-query-url", command.EnvOr("AGENTUSE_METRIC_QUERY_URL", ""), "兼容 Prometheus 查询 API 的服务根地址")
	fs.StringVar(&cfg.Metric.Tenant, "metric-tenant", command.EnvOr("AGENTUSE_METRIC_TENANT", ""), "时序数据库租户 X-Scope-OrgID")
	cfg.Metric.Token = os.Getenv("AGENTUSE_METRIC_TOKEN")
	fs.StringVar(&cfg.Addr, "addr", command.EnvOr("AGENTUSE_ADDR", ":8080"), "监听地址")
	fs.StringVar(&cfg.Database.Driver, "db-driver", command.EnvOr("AGENTUSE_DB_DRIVER", "sqlite"), "元数据数据库：sqlite、mysql 或 postgres")
	fs.StringVar(&cfg.Database.DSN, "db", command.EnvOr("AGENTUSE_DB", filepath.Join(directory, "server.db")), "SQLite 文件路径，或 MySQL/PostgreSQL DSN")
	fs.StringVar(&cfg.PublicURL, "public-url", os.Getenv("AGENTUSE_PUBLIC_URL"), "公开访问地址或反向代理地址；覆盖 ~/.agentuse/settings.yaml 的 public_url")
	fs.StringVar(&cfg.DistDir, "dist", command.EnvOr("AGENTUSE_DIST", filepath.Join(directory, "dist")), "各平台 agentuse 二进制所在目录(agentuse-<os>-<arch>)")
	fs.StringVar(&cfg.Security.ImportDir, "security-import-dir", command.EnvOr("AGENTUSE_SECURITY_IMPORT_DIR", directory), "旧版 settings.yaml 和 security/ 所在目录")
	fs.BoolVar(&cfg.Security.RecoverMissing, "recover-server-security", false, "数据库没有安全记录且旧材料已丢失时，明确生成缺失的密钥")
	fs.StringVar(&cfg.Files.Directory, "files-dir", command.EnvOr("AGENTUSE_FILES_DIR", filepath.Join(directory, "files")), "fileService 本地存储目录")
	fs.StringVar(&cfg.Files.Backend, "files-backend", command.EnvOr("AGENTUSE_FILES_BACKEND", "local"), "fileService 后端: local|oss|s3")
	fs.StringVar(&cfg.Files.S3.Endpoint, "s3-endpoint", os.Getenv("AGENTUSE_S3_ENDPOINT"), "S3 兼容服务地址")
	fs.StringVar(&cfg.Files.S3.Bucket, "s3-bucket", os.Getenv("AGENTUSE_S3_BUCKET"), "S3 bucket")
	fs.StringVar(&cfg.Files.S3.Region, "s3-region", command.EnvOr("AGENTUSE_S3_REGION", "us-east-1"), "S3 region")
	fs.StringVar(&cfg.Files.S3.Prefix, "s3-prefix", os.Getenv("AGENTUSE_S3_PREFIX"), "S3 对象前缀")
	fs.StringVar(&cfg.Files.OSS.Endpoint, "oss-endpoint", os.Getenv("AGENTUSE_OSS_ENDPOINT"), "阿里云 OSS 服务地址")
	fs.StringVar(&cfg.Files.OSS.Region, "oss-region", os.Getenv("AGENTUSE_OSS_REGION"), "阿里云 OSS 地域")
	fs.StringVar(&cfg.Files.OSS.Bucket, "oss-bucket", os.Getenv("AGENTUSE_OSS_BUCKET"), "阿里云 OSS bucket")
	fs.StringVar(&cfg.Files.OSS.Prefix, "oss-prefix", os.Getenv("AGENTUSE_OSS_PREFIX"), "阿里云 OSS 对象前缀")
	envInt := func(key string, def int64) int64 {
		v := os.Getenv(key)
		if v == "" {
			return def
		}
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil {
			return -1
		}
		return n
	}
	fs.BoolVar(&cfg.PreviewSecurity.Sandbox, "security-preview-sandbox", false, "为主站路径预览启用 CSP 沙箱，默认关闭")
	fs.BoolVar(&cfg.PreviewSecurity.NoReferrer, "security-preview-no-referrer", false, "为主站路径预览启用 no-referrer，默认使用 same-origin")
	fs.StringVar(&cfg.ProxyPreviewDomain, "proxy-preview-domain", os.Getenv("AGENTUSE_PROXY_PREVIEW_DOMAIN"), "设备端口的独立预览域名，留空使用主站 /proxy/")
	fs.IntVar(&cfg.ProxyStreamWindowMiB, "proxy-stream-window-mib", int(envInt("AGENTUSE_PROXY_STREAM_WINDOW_MIB", proxywire.DefaultWindowMiB)), "设备代理单流接收窗口 MiB")
	fs.IntVar(&cfg.ProxyMaxStreams, "proxy-max-streams", int(envInt("AGENTUSE_PROXY_MAX_STREAMS", proxywire.DefaultStreams)), "单台设备代理的并发流上限")
	fs.Int64Var(&cfg.AttachmentMaxBytes, "attachment-max-bytes", envInt("AGENTUSE_ATTACHMENT_MAX_BYTES", 100<<20), "单附件字节上限")
	fs.Int64Var(&cfg.AttachmentConversationMaxBytes, "attachment-conversation-max-bytes", envInt("AGENTUSE_ATTACHMENT_CONVERSATION_MAX_BYTES", 1<<30), "会话附件总字节上限")
	fs.StringVar(&cfg.AdminEmail, "admin-email", os.Getenv("AGENTUSE_ADMIN_EMAIL"), "可选：预先绑定管理员邮箱，省略时通过设置链接填写")
	fs.BoolVar(&cfg.ResetAdminToken, "reset-admin-token", false, "启动时给管理员换一个新令牌并打印(令牌丢了用)")
	fs.BoolVar(&cfg.ResetAdminPassword, "reset-admin-password", false, "为管理员生成重新设置网页登录密码的链接")
	fs.StringVar(&cfg.PIDFile, "pid-file", "", "将本进程 PID 保存到指定文件，正常退出时删除")
	fs.BoolVar(&cfg.SelfUpgrade, "self-upgrade", true, "允许原地替换 Server 二进制并重启")
	if err := command.Parse(fs, args); err != nil {
		return Startup{}, err
	}
	local, err := loadStartSettings(filepath.Join(directory, "settings.yaml"))
	if err != nil {
		return Startup{}, err
	}
	cfg.AssetAccess = local.AssetAccess
	explicit := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	for _, option := range []struct {
		flag, env, value string
		target           *string
	}{
		{"metric-driver", "AGENTUSE_METRIC_DRIVER", local.Metric.Driver, &cfg.Metric.Driver},
		{"metric-retention", "AGENTUSE_METRIC_RETENTION", local.Metric.Retention, &cfg.Metric.Retention},
		{"metric-remote-write-url", "AGENTUSE_METRIC_REMOTE_WRITE_URL", local.Metric.WriteURL, &cfg.Metric.WriteURL},
		{"metric-remote-read-url", "AGENTUSE_METRIC_REMOTE_READ_URL", local.Metric.ReadURL, &cfg.Metric.ReadURL},
		{"metric-query-url", "AGENTUSE_METRIC_QUERY_URL", local.Metric.QueryURL, &cfg.Metric.QueryURL},
		{"metric-tenant", "AGENTUSE_METRIC_TENANT", local.Metric.Tenant, &cfg.Metric.Tenant},
		{"addr", "AGENTUSE_ADDR", local.Addr, &cfg.Addr},
		{"db-driver", "AGENTUSE_DB_DRIVER", local.Database.Driver, &cfg.Database.Driver},
		{"db", "AGENTUSE_DB", local.Database.DSN, &cfg.Database.DSN},
		{"public-url", "AGENTUSE_PUBLIC_URL", local.PublicURL, &cfg.PublicURL},
		{"proxy-preview-domain", "AGENTUSE_PROXY_PREVIEW_DOMAIN", local.Proxy.PreviewDomain, &cfg.ProxyPreviewDomain},
	} {
		if !explicit[option.flag] && os.Getenv(option.env) == "" && option.value != "" {
			*option.target = option.value
		}
	}

	for _, option := range []struct {
		flag, env string
		value     bool
		target    *bool
	}{
		{"security-preview-sandbox", "AGENTUSE_SECURITY_PREVIEW_SANDBOX", local.Security.Preview.Sandbox, &cfg.PreviewSecurity.Sandbox},
		{"security-preview-no-referrer", "AGENTUSE_SECURITY_PREVIEW_NO_REFERRER", local.Security.Preview.NoReferrer, &cfg.PreviewSecurity.NoReferrer},
	} {
		if explicit[option.flag] {
			continue
		}
		*option.target = option.value
		if value := os.Getenv(option.env); value != "" {
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return Startup{}, fmt.Errorf("%s must be a boolean: %w", option.env, err)
			}
			*option.target = parsed
		}
	}
	if local.Proxy.StreamWindowMiB != nil && !explicit["proxy-stream-window-mib"] && os.Getenv("AGENTUSE_PROXY_STREAM_WINDOW_MIB") == "" {
		cfg.ProxyStreamWindowMiB = *local.Proxy.StreamWindowMiB
	}
	if local.Proxy.MaxStreams != nil && !explicit["proxy-max-streams"] && os.Getenv("AGENTUSE_PROXY_MAX_STREAMS") == "" {
		cfg.ProxyMaxStreams = *local.Proxy.MaxStreams
	}
	cfg.WSEncryption = local.Security.WSEncryption
	cfg.PrepareTimeout, err = securityDuration("prepare_timeout", local.Security.PrepareTimeout)
	if err != nil {
		return Startup{}, err
	}
	cfg.RunTimeout, err = securityDuration("run_timeout", local.Security.RunTimeout)
	if err != nil {
		return Startup{}, err
	}
	cfg.Security.Key, err = securityKey(cfg.Database.Driver)
	if err != nil {
		return Startup{}, err
	}

	cfg.Files.OSS.AccessKey = os.Getenv("OSS_ACCESS_KEY_ID")
	cfg.Files.OSS.SecretKey = os.Getenv("OSS_ACCESS_KEY_SECRET")
	cfg.Files.OSS.Token = os.Getenv("OSS_SESSION_TOKEN")
	cfg.Files.S3.AccessKey = os.Getenv("AWS_ACCESS_KEY_ID")
	cfg.Files.S3.SecretKey = os.Getenv("AWS_SECRET_ACCESS_KEY")
	if cfg.AttachmentMaxBytes <= 0 || cfg.AttachmentConversationMaxBytes <= 0 || cfg.AttachmentMaxBytes > (1<<63-1)-(1<<20) {
		return Startup{}, errors.New("附件容量必须是有效正整数")
	}
	cfg.RestartArgs = restartArguments(fs)
	return cfg, nil
}

func securityDuration(name, value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration < time.Second {
		return 0, fmt.Errorf("security.%s must be a positive duration of at least 1s", name)
	}
	return duration, nil
}

func restartArguments(fs *flag.FlagSet) []string {
	args := []string{"start"}
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "reset-admin-token" && f.Name != "reset-admin-password" && f.Name != "recover-server-security" {
			args = append(args, "--"+f.Name+"="+f.Value.String())
		}
	})
	return args
}

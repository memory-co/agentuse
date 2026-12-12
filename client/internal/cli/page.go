package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const pageUsage = `agentuse page render FILE.jsx|NAME --output report.png [--from now-7d --to now --width 1200]
支持 png、svg、pdf、json。可重复传入 --param key=value。临时 JSX 可用 --asset ID@版本 指定数据源。普通用户设置 AGENTUSE_SERVER、AGENTUSE_TOKEN 和 --workspace。
活动 Run 可用 context page render FILE.jsx --output report.png，数据源须已关联到智能体。`

func runPage(args []string) error {
	return renderPage(args, os.Getenv("AGENTUSE_CONTEXT"), os.Getenv("AGENTUSE_CONTEXT_RUN"))
}

func pageTime(s string, now time.Time) (int64, error) {
	if s == "now" {
		return now.Unix(), nil
	}
	if strings.HasPrefix(s, "now-") {
		raw := s[4:]
		if strings.HasSuffix(raw, "d") {
			d, err := time.ParseDuration(strings.TrimSuffix(raw, "d") + "h")
			if err != nil || d < 0 || d > 31*time.Hour {
				return 0, errors.New("时间范围无效")
			}
			return now.Add(-24 * d).Unix(), nil
		}
		d, err := time.ParseDuration(raw)
		if err != nil {
			return 0, err
		}
		return now.Add(-d).Unix(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	return t.Unix(), err
}

func renderPage(args []string, path, run string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(pageUsage)
		return nil
	}
	if len(args) < 2 || args[0] != "render" {
		return command.UsageErr("%s", pageUsage)
	}
	fs := command.NewFlags("page render")
	out := fs.String("output", "", "输出路径")
	format := fs.String("format", "", "png, svg, pdf, json")
	width := fs.Int("width", 1200, "宽度")
	from := fs.String("from", "now-1h", "开始时间")
	to := fs.String("to", "now", "结束时间")
	server := fs.String("server", os.Getenv("AGENTUSE_SERVER"), "服务地址")
	space := fs.String("workspace", "", "工作区")
	req := sdk.RenderRequest{Params: map[string]string{}}
	fs.Func("param", "页面参数 key=value", func(arg string) error {
		key, value, ok := strings.Cut(arg, "=")
		if !ok || key == "" {
			return errors.New("参数格式为 key=value")
		}
		req.Params[key] = value
		return nil
	})
	fs.Func("asset", "数据源 ID@版本", func(arg string) error {
		id, ver, ok := strings.Cut(arg, "@")
		version, err := strconv.ParseInt(ver, 10, 64)
		if !ok || id == "" || err != nil || version < 1 {
			return errors.New("数据源格式为 ID@版本")
		}
		if path != "" || !strings.HasSuffix(args[1], ".jsx") {
			return errors.New("已保存页面和活动 Run 使用已绑定的数据源")
		}
		req.Assets = append(req.Assets, sdk.AssetRef{AssetID: id, AssetVersion: version})
		return nil
	})
	if err := command.Parse(fs, args[2:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *out == "" {
		return command.UsageErr("%s", pageUsage)
	}
	if *format == "" {
		*format = strings.ToLower(strings.TrimPrefix(filepath.Ext(*out), "."))
	}
	switch *format {
	case "png", "svg", "pdf", "json":
	default:
		return command.UsageErr("输出格式无效")
	}
	ctx, cancel := command.SignalContext()
	defer cancel()
	var client *sdk.Client
	var root *os.Root
	var err error
	if path != "" {
		c, e := runservice.OpenExecutionContext(ctx, path, run)
		if e != nil {
			return e
		}
		client, err = c.ConversationClient(ctx)
		if err != nil {
			return err
		}
		root, err = os.OpenRoot(c.Workspace)
		if err != nil {
			return err
		}
		defer root.Close()
	} else {
		token := os.Getenv("AGENTUSE_TOKEN")
		if *server == "" || token == "" {
			return errors.New("请配置 AGENTUSE_SERVER 和 AGENTUSE_TOKEN")
		}
		client = sdk.New(*server, token).WithWorkspace(*space)
	}
	now := time.Now()
	req.Width = *width
	if req.From, err = pageTime(*from, now); err != nil {
		return err
	}
	if req.To, err = pageTime(*to, now); err != nil {
		return err
	}
	if strings.HasSuffix(args[1], ".jsx") {
		open := os.Open
		if root != nil {
			open = root.Open
		}
		f, e := open(args[1])
		if e != nil {
			return e
		}
		defer f.Close()
		source, e := io.ReadAll(io.LimitReader(f, (256<<10)+1))
		if e != nil {
			return e
		}
		if len(source) > 256<<10 {
			return errors.New("JSX 超过 256 KiB")
		}
		req.Source = string(source)
	} else {
		if root != nil {
			return errors.New("活动 Run 只允许提交临时 JSX")
		}
		req.Name = args[1]
	}
	body, err := client.RenderPage(ctx, req, *format)
	if err != nil {
		return err
	}
	defer body.Close()
	create := os.OpenFile
	if root != nil {
		create = root.OpenFile
	}
	f, err := create(*out, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

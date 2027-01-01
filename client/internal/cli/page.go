package cli

import (
	"encoding/json"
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

const pageUsage = `agentuse client page list                                      列出可见页面
agentuse client page save FILE.jsx --name NAME --title TITLE [--publish] [--base-version N] [--access JSON]
agentuse client page render FILE.jsx|NAME --output report.png [--from now-7d --to now --width 1200]
普通用户设置 AGENTUSE_SERVER、AGENTUSE_TOKEN，可指定 --workspace。提交 JSX 时可重复传入 --asset ID@版本。
`

const contextPageUsage = `agentuse harness context page list                                       列出当前会话创建的页面
agentuse harness context page save FILE.jsx --name NAME --title TITLE [--publish] [--base-version N] [--access JSON]
agentuse harness context page render FILE.jsx --output report.png [--from now-7d --to now --width 1200]
使用工作目录内的 JSX 和智能体已绑定的数据源。保存时自动记录当前会话，返回 page_path。渲染结果可用 agentuse harness context attachment upload report.png 交付。
`

const pageOptions = `save 默认创建私有草稿，--publish 同时发布。修改时指定最新 version 作为 --base-version，省略 --access 保留原授权。
创建时共享已发布版本示例 --access '[{"subject":{"kind":"NamespaceMembers"},"role":"viewer"}]'
运行中的智能体仅能在创建页面时授予 viewer 权限。
render 支持 png、svg、pdf、json，输出文件必须不存在。可重复传入 --param key=value。`

func runPage(args []string) error {
	path := os.Getenv("AGENTUSE_CONTEXT")
	run := os.Getenv("AGENTUSE_CONTEXT_RUN")
	if run == "" {
		run = os.Getenv("AGENTUSE_RUN")
	}
	return pageCommand(args, path, run, path != "")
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

func pageCommand(args []string, path, run string, bound bool) error {
	usage := pageUsage + pageOptions
	if bound {
		usage = contextPageUsage + pageOptions
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	if bound && path == "" {
		return command.UsageErr("需要执行上下文")
	}
	action := args[0]
	fs := command.NewFlags("page " + action)
	server, space := os.Getenv("AGENTUSE_SERVER"), ""
	if !bound {
		fs.StringVar(&server, "server", server, "服务地址")
		fs.StringVar(&space, "workspace", "", "工作区")
	}
	args = args[1:]
	var input sdk.PageInput
	var target, out, format, from, to string
	req := sdk.RenderRequest{Params: map[string]string{}}
	if action == "save" || action == "render" {
		if len(args) == 0 {
			return command.UsageErr("%s", usage)
		}
		target, args = args[0], args[1:]
		if !strings.HasSuffix(target, ".jsx") && (action == "save" || bound) {
			return command.UsageErr("请指定 .jsx 文件")
		}
		if !bound && strings.HasSuffix(target, ".jsx") {
			fs.Func("asset", "数据源 ID@版本", func(arg string) error {
				id, ver, ok := strings.Cut(arg, "@")
				v, err := strconv.ParseInt(ver, 10, 64)
				if !ok || id == "" || err != nil || v < 1 {
					return errors.New("数据源格式为 ID@版本")
				}
				input.Assets = append(input.Assets, sdk.AssetRef{AssetID: id, AssetVersion: v})
				return nil
			})
		}
	}
	switch action {
	case "list":
	case "save":
		fs.StringVar(&input.Name, "name", "", "页面标识")
		fs.StringVar(&input.Title, "title", "", "标题")
		fs.Func("access", "页面共享授权 JSON 数组", func(arg string) error {
			if input.Access != nil || json.Unmarshal([]byte(arg), &input.Access) != nil || input.Access == nil {
				return errors.New("--access 必须为一个授权数组，且只能指定一次")
			}
			return nil
		})
		fs.Int64Var(&input.BaseVersion, "base-version", 0, "当前版本")
		fs.BoolVar(&input.Publish, "publish", false, "保存并发布")
	case "render":
		fs.StringVar(&out, "output", "", "输出路径")
		fs.StringVar(&format, "format", "", "png, svg, pdf, json")
		fs.IntVar(&req.Width, "width", 1200, "宽度")
		fs.StringVar(&from, "from", "now-1h", "开始时间")
		fs.StringVar(&to, "to", "now", "结束时间")
		fs.Func("param", "页面参数 key=value", func(arg string) error {
			key, value, ok := strings.Cut(arg, "=")
			if !ok || key == "" {
				return errors.New("参数格式为 key=value")
			}
			req.Params[key] = value
			return nil
		})
	default:
		return command.UsageErr("%s", usage)
	}
	if err := command.Parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return command.UsageErr("%s", usage)
	}
	if action == "save" && (input.Name == "" || strings.TrimSpace(input.Title) == "" || input.BaseVersion < 0) {
		return command.UsageErr("%s", usage)
	}
	if action == "render" {
		if out == "" {
			return command.UsageErr("%s", usage)
		}
		if format == "" {
			format = strings.ToLower(strings.TrimPrefix(filepath.Ext(out), "."))
		}
		switch format {
		case "png", "svg", "pdf", "json":
		default:
			return command.UsageErr("输出格式无效")
		}
	}
	ctx, cancel := command.SignalContext()
	defer cancel()
	var client *sdk.Client
	var root *os.Root
	var err error
	if bound {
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
		if server == "" || token == "" {
			return errors.New("请配置 AGENTUSE_SERVER 和 AGENTUSE_TOKEN")
		}
		client = sdk.New(server, token).WithWorkspace(space)
	}
	if action == "list" {
		rows, err := client.ListPages(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if strings.HasSuffix(target, ".jsx") {
		input.Source, err = readPageSource(root, target)
		if err != nil {
			return err
		}
	} else {
		req.Name = target
	}
	if action == "save" {
		saved, err := client.SavePage(ctx, input)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(saved)
	}
	req.Source, req.Assets = input.Source, input.Assets
	now := time.Now()
	if req.From, err = pageTime(from, now); err != nil {
		return err
	}
	if req.To, err = pageTime(to, now); err != nil {
		return err
	}
	body, err := client.RenderPage(ctx, req, format)
	if err != nil {
		return err
	}
	defer body.Close()
	create := os.OpenFile
	if root != nil {
		create = root.OpenFile
	}
	f, err := create(out, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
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

func readPageSource(root *os.Root, target string) (string, error) {
	open := os.Open
	if root != nil {
		open = root.Open
	}
	f, err := open(target)
	if err != nil {
		return "", err
	}
	defer f.Close()
	source, err := io.ReadAll(io.LimitReader(f, (256<<10)+1))
	if err != nil {
		return "", err
	}
	if len(source) > 256<<10 {
		return "", errors.New("JSX 超过 256 KiB")
	}
	return string(source), nil
}

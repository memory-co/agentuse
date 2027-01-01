package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
)

const contextUsage = `agentuse harness context —— 执行身份、状态、文件与对话协作

用法:
  agentuse harness context status                    查询执行身份和状态
  agentuse harness context attachment list [--conversation ID|parent] 列出附件
  agentuse harness context attachment download PATH  下载到 workspace 内的对应相对路径
  agentuse harness context attachment download --id ID 下载消息引用的固定版本
  agentuse harness context attachment upload FILE    上传输出文件，自动关联当前 conversation/run
  agentuse harness context page help                 列出、保存、发布页面和渲染图表
  agentuse harness context node help                 登记当前运行的进程或容器
  agentuse harness context port help                 查看临时预览端口命令
  agentuse harness context item help                 查看创建条目、正文版本和更新操作
  agentuse harness context conversation help         查看当前对话可用的协作命令
  agentuse harness context --help                    查看可用能力
`
const humanContextUsage = `agentuse agentuse harness context —— 访问或进入本机执行上下文

用法:
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] status
  agentuse harness context [--path CONTEXT_JSON] attachment list
  agentuse harness context [--path CONTEXT_JSON] attachment download PATH
  agentuse harness context [--path CONTEXT_JSON] attachment download --id ID
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] attachment upload FILE
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] page COMMAND
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] node report ...
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] port COMMAND
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] item COMMAND
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] conversation COMMAND
  agentuse harness context [--path CONTEXT_JSON] [--run RUN_UUID] enter

--path 默认读取 AGENTUSE_CONTEXT。远端 attachment/conversation/item/node/port/page 操作由 Client 守护进程使用当前活动 run 的授权；历史 status 可离线查看。
status/upload/enter 未指定 run 时由原生适配器的 status 确认当前执行；历史 run 需要显式 --run。
enter 打开已绑定该 run 的 shell，里面可直接使用 agentuse harness context。
`

func ContextMain(args []string) int  { return command.ExitCode(contextCommand(args, true)) }
func runContext(args []string) error { return contextCommand(args, false) }
func contextCommand(args []string, bound bool) error {
	usage := humanContextUsage
	if bound {
		usage = contextUsage
	}
	fs := command.NewFlags("agentuse harness context")
	path := os.Getenv("AGENTUSE_CONTEXT")
	run := ""
	var selectedPath, selectedRun *string
	if !bound {
		selectedPath = fs.String("path", path, "Client 生成的 context.json")
		selectedRun = fs.String("run", "", "显式选择实际 run UUID")
	}
	showHelp := func(w io.Writer) {
		fmt.Fprint(w, usage)
	}
	fs.Usage = func() { showHelp(os.Stderr) }
	flags, rest := []string{}, []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "conversation" || arg == "attachment" || arg == "item" || arg == "node" || arg == "port" || arg == "page" {
			rest = append(rest, args[i:]...)
			break
		}
		if arg == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && (arg == "--path" || arg == "-path" || arg == "--run" || arg == "-run") && !bound {
				i++
				if i == len(args) {
					return command.UsageErr("%s 缺少值", arg)
				}
				flags = append(flags, args[i])
			}
		} else {
			rest = append(rest, arg)
		}
	}
	if err := command.Parse(fs, flags); err != nil {
		return err
	}
	if !bound {
		path, run = *selectedPath, *selectedRun
	}
	if run == "" && path != "" && path == os.Getenv("AGENTUSE_CONTEXT") {
		run = os.Getenv("AGENTUSE_CONTEXT_RUN")
		if run == "" {
			run = os.Getenv("AGENTUSE_RUN")
		}
	}
	if len(rest) > 0 && rest[0] == "page" {
		return pageCommand(rest[1:], path, run, true)
	}
	if len(rest) > 0 && rest[0] == "node" {
		ctx, stop := command.SignalContext()
		defer stop()
		return runContextNode(ctx, path, run, rest[1:])
	}
	if len(rest) > 0 && rest[0] == "port" {
		ctx, stop := command.SignalContext()
		defer stop()
		return runContextPort(ctx, path, run, rest[1:])
	}
	if len(rest) > 0 && rest[0] == "item" {
		ctx, stop := command.SignalContext()
		defer stop()
		return runContextItem(ctx, path, run, rest[1:])
	}
	if len(rest) > 0 && rest[0] == "conversation" {
		ctx, stop := command.SignalContext()
		defer stop()
		return runContextConversation(ctx, path, run, rest[1:])
	}
	if len(rest) == 0 || rest[0] == "help" {
		showHelp(os.Stdout)
		return nil
	}
	attachmentConversation, attachmentID := "", ""
	if rest[0] == "attachment" {
		kept := []string{rest[0]}
		for i := 1; i < len(rest); i++ {
			arg := rest[i]
			if arg == "--" {
				kept = append(kept, rest[i+1:]...)
				break
			}
			if arg == "--conversation" {
				i++
				if i == len(rest) {
					return command.UsageErr("--conversation 缺少值")
				}
				attachmentConversation = rest[i]
			} else if strings.HasPrefix(arg, "--conversation=") {
				attachmentConversation = strings.TrimPrefix(arg, "--conversation=")
			} else if arg == "--id" {
				i++
				if i == len(rest) || rest[i] == "" {
					return command.UsageErr("--id 缺少附件 ID")
				}
				attachmentID = rest[i]
			} else if strings.HasPrefix(arg, "-") {
				return command.UsageErr("未知 attachment 参数 %s", arg)
			} else {
				kept = append(kept, arg)
			}
		}
		rest = kept
	}
	switch rest[0] {
	case "status":
		if len(rest) != 1 {
			return command.UsageErr("agentuse harness context status 不接受额外参数")
		}
	case "attachment":
		if len(rest) < 2 {
			return command.UsageErr("agentuse harness context attachment list | download PATH | upload FILE")
		}
		if attachmentID != "" && (rest[1] != "download" || len(rest) != 2) {
			return command.UsageErr("使用 agentuse harness context attachment download --id ID 下载固定版本")
		}
		switch rest[1] {
		case "list":
			if len(rest) != 2 {
				return command.UsageErr("agentuse harness context attachment list 不接受额外参数")
			}
		case "download", "upload":
			if rest[1] == "upload" && attachmentConversation != "" {
				return command.UsageErr("只能上传到当前 conversation")
			}
			if len(rest) != 3 && attachmentID == "" {
				return command.UsageErr("agentuse harness context attachment %s 需要一个文件路径", rest[1])
			}
		default:
			return command.UsageErr("未知 attachment 命令 %s", rest[1])
		}
	case "enter":
		if bound {
			return command.UsageErr("使用 agentuse harness context enter 进入上下文")
		}
	default:
		return command.UsageErr("未知 context 命令 %s", rest[0])
	}
	ctx, stop := command.SignalContext()
	defer stop()
	var selected *runservice.ExecutionContext
	var err error
	if rest[0] == "attachment" && (rest[1] == "list" || rest[1] == "download") && attachmentConversation == "" && run == "" {
		selected, err = runservice.OpenConversationContext(ctx, path)
	} else {
		selected, err = runservice.OpenExecutionContext(ctx, path, run)
	}
	if err != nil {
		return err
	}
	if attachmentConversation != "" {
		selected, err = selected.RelatedFiles(ctx, attachmentConversation)
		if err != nil {
			return err
		}
	}
	switch rest[0] {
	case "status":
		return json.NewEncoder(os.Stdout).Encode(selected)
	case "attachment":
		switch rest[1] {
		case "list":
			files, err := selected.Attachments(ctx)
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"attachments": files})
		case "download":
			var file runservice.ContextAttachment
			if attachmentID != "" {
				file, err = selected.DownloadAttachmentByID(ctx, attachmentID)
			} else {
				file, err = selected.DownloadAttachment(ctx, rest[2])
			}
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(file)
		case "upload":
			file, err := selected.UploadAttachment(ctx, rest[2])
			if err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(file)
		default:
			return command.UsageErr("未知 attachment 命令 %s", rest[1])
		}

	case "enter":
		if bound || len(rest) != 1 {
			return command.UsageErr("使用 agentuse harness context enter 进入上下文")
		}
		return enterContext(ctx, selected)
	default:
		return command.UsageErr("未知 context 命令 %s", rest[0])
	}
}

func enterContext(_ context.Context, selected *runservice.ExecutionContext) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
		if runtime.GOOS == "windows" {
			shell = "cmd.exe"
		}
	}
	// syscall.Exec preserves duplicate environment entries, unlike exec.Cmd.
	// Remove inherited bindings before adding the explicitly selected context.
	environment := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "AGENTUSE_CONTEXT", "AGENTUSE_CONTEXT_RUN", "AGENTUSE_RUN", "PATH":
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, "AGENTUSE_CONTEXT="+selected.Path(), "AGENTUSE_CONTEXT_RUN="+selected.RunID,
		"AGENTUSE_RUN="+selected.RunID, "PATH="+selected.BinPath()+string(os.PathListSeparator)+os.Getenv("PATH"))
	return contextShell(shell, selected.Workspace, environment)
}

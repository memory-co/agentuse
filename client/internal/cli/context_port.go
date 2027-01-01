package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const portUsage = `agentuse harness context port —— 使用当前 Run 的身份管理私有 HTTP 预览
  agentuse harness context port open PORT --node NODE_ID [--name NAME] [--ttl MINUTES]   在执行设备开启或续期，默认 60 分钟
  agentuse harness context port list                                     查看当前智能体及其直接子会话的端口
  agentuse harness context port close PORT_ID                            按返回的 id 关闭预览

仅供活动 Run 使用，操作按 AI 记录。只能预览本机 127.0.0.1 上的 HTTP 服务。
`

func runContextPort(ctx context.Context, path, run string, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(portUsage)
		return nil
	}
	var req sdk.OpenRunPortRequest
	switch args[0] {
	case "open":
		if len(args) < 2 {
			return command.UsageErr("agentuse harness context port open PORT --node NODE_ID [--name NAME] [--ttl MINUTES]")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > 65535 {
			return command.UsageErr("端口范围为 1 到 65535")
		}
		req.Port = n
		fs := command.NewFlags("agentuse harness context port open")
		fs.StringVar(&req.NodeID, "node", "", "agentuse harness context node report 返回的 node_id")
		fs.StringVar(&req.Name, "name", "", "预览名称")
		req.TTLMinutes = fs.Int("ttl", 60, "有效期（分钟）")
		if err := command.Parse(fs, args[2:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || req.NodeID == "" || *req.TTLMinutes < 1 || *req.TTLMinutes > 1440 {
			return command.UsageErr("agentuse harness context port open PORT --node NODE_ID [--name NAME] [--ttl 1..1440]")
		}
	case "list":
		if len(args) != 1 {
			return command.UsageErr("agentuse harness context port list")
		}
	case "close":
		if len(args) != 2 || args[1] == "" {
			return command.UsageErr("agentuse harness context port close PORT_ID")
		}
	default:
		return command.UsageErr("%s", portUsage)
	}
	c, err := runservice.OpenExecutionContext(ctx, path, run)
	if err != nil {
		return err
	}
	client, err := c.ConversationClient(ctx)
	if err != nil {
		return err
	}
	var out any
	switch args[0] {
	case "open":
		out, err = client.OpenRunPort(ctx, c.ConversationID, req)
	case "list":
		out, err = client.ListRunPorts(ctx, c.ConversationID)
	case "close":
		out, err = client.CloseRunPort(ctx, c.ConversationID, args[1])
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

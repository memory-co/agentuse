package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const nodeUsage = `agentuse harness context node —— 登记本次执行启动的服务
  agentuse harness context node report --type process --pid PID [--name NAME]
  agentuse harness context node report --type container --container-id ID [--provider docker|podman] [--name NAME]

使用实际监听的进程 PID 或容器 ID。返回的 node_id 用于 agentuse harness context port open PORT --node NODE_ID。
`

func runContextNode(ctx context.Context, path, run string, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(nodeUsage)
		return nil
	}
	if args[0] != "report" {
		return command.UsageErr("%s", nodeUsage)
	}
	var req sdk.ReportRunNodeRequest
	fs := command.NewFlags("agentuse harness context node report")
	fs.StringVar(&req.Type, "type", "", "process 或 container")
	fs.StringVar(&req.Name, "name", "", "节点名")
	fs.StringVar(&req.Provider, "provider", "", "容器引擎")
	fs.StringVar(&req.ContainerID, "container-id", "", "容器 ID")
	pid := fs.Int("pid", 0, "监听进程 ID")
	if err := command.Parse(fs, args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || !(req.Type == "process" && *pid > 0 && *pid <= 2147483647 && req.ContainerID == "" && req.Provider == "" || req.Type == "container" && *pid == 0 && req.ContainerID != "" && (req.Provider == "" || req.Provider == "docker" || req.Provider == "podman")) {
		return command.UsageErr("%s", nodeUsage)
	}
	req.PID = int32(*pid)
	c, err := runservice.OpenExecutionContext(ctx, path, run)
	if err != nil {
		return err
	}
	client, err := c.ConversationClient(ctx)
	if err != nil {
		return err
	}
	out, err := client.ReportRunNode(ctx, c.ConversationID, req)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const issueContextUsage = `context issue — manage the Issue bound to this coordination run

  context issue read [--version N]
  context issue versions [--before N]
  context issue messages
  context issue updates [--before N]
  context issue edit-body --base-version N [--messages ID,ID] BODY
  context issue publish --messages ID,ID [--update UPDATE_ID] SUMMARY

Use confirmed goals, scope, constraints and acceptance criteria for the body.
After reviewing completed work, publish a concise Update citing saved messages.
Pass --update to edit an existing Update about the same outcome.
`

func runContextIssue(ctx context.Context, path, run string, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(os.Stdout, issueContextUsage)
		return nil
	}
	op := args[0]
	fs := command.NewFlags("context issue " + op)
	fs.Usage = func() { fmt.Fprint(os.Stderr, issueContextUsage) }
	var version, before, base int64
	var ids, updateID string
	switch op {
	case "read":
		fs.Int64Var(&version, "version", 0, "正文版本")
	case "messages":
	case "versions", "updates":
		fs.Int64Var(&before, "before", 0, "上一页返回的游标")
	case "edit-body":
		fs.Int64Var(&base, "base-version", 0, "读到的当前正文版本")
		fs.StringVar(&ids, "messages", "", "引用消息 ID，逗号分隔")
	case "publish":
		fs.StringVar(&updateID, "update", "", "修改已有 Update 的 ID")
		fs.StringVar(&ids, "messages", "", "引用消息 ID，逗号分隔")
	default:
		return command.UsageErr("未知的 context issue 子命令 %s", op)
	}
	if err := command.Parse(fs, args[1:]); err != nil {
		return err
	}
	if version < 0 || before < 0 {
		return command.UsageErr("版本和游标须为非负整数")
	}
	write := op == "edit-body" || op == "publish"
	if !write && fs.NArg() != 0 {
		return command.UsageErr("%s 不接受位置参数", op)
	}
	text := strings.Join(fs.Args(), " ")
	if op == "edit-body" && (base <= 0 || fs.NArg() == 0) {
		return command.UsageErr("需要 --base-version N 和正文")
	}
	if op == "publish" && (strings.TrimSpace(text) == "" || strings.TrimSpace(ids) == "") {
		return command.UsageErr("需要 --messages ID,ID 和摘要")
	}
	if !utf8.ValidString(text) {
		return command.UsageErr("正文须为 UTF-8")
	}
	c, err := runservice.OpenExecutionContext(ctx, path, run)
	if err != nil {
		return err
	}
	client, detail, err := c.IssueClient(ctx)
	if err != nil {
		return err
	}
	id := detail.Issue.ID
	if id == 0 {
		return fmt.Errorf("当前协作会话没有关联问题")
	}
	messageIDs := []string{}
	for entry := range strings.SplitSeq(ids, ",") {
		if item := strings.TrimSpace(entry); item != "" {
			messageIDs = append(messageIDs, item)
		}
	}
	var out any
	switch op {
	case "read":
		if version == 0 {
			out = detail
		} else {
			out, err = client.GetIssueVersion(ctx, id, version)
		}
	case "versions":
		out, err = client.ListIssueVersions(ctx, id, before)
	case "updates":
		out, err = client.ListIssueUpdates(ctx, id, before)
	case "messages":
		out, err = client.ListIssueMessages(ctx, id)
	case "edit-body":
		out, err = client.EditIssueBody(ctx, id, sdk.IssueBodyRequest{BaseVersion: base, Body: text, MessageIDs: messageIDs})
	case "publish":
		out, err = client.PublishIssueUpdate(ctx, id, updateID, sdk.IssueUpdateRequest{Summary: text, MessageIDs: messageIDs})
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

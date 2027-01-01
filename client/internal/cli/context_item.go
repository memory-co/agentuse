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

const itemContextUsage = `agentuse harness context item — manage the item bound to the current conversation

  agentuse harness context item create --title TITLE -- BODY  (only on an explicit create-item request)

  agentuse harness context item read [--version N]
  agentuse harness context item versions [--before N]
  agentuse harness context item messages
  agentuse harness context item updates [--before N]
  agentuse harness context item edit-body --base-version N [--messages ID,ID] BODY
  agentuse harness context item publish --messages ID,ID [--update UPDATE_ID] SUMMARY

Use confirmed goals, scope, constraints and acceptance criteria for the body.
After reviewing completed work, publish a concise Update citing saved messages.
Pass --update to edit an existing Update about the same outcome.
`

func runContextItem(ctx context.Context, path, run string, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(os.Stdout, itemContextUsage)
		return nil
	}
	op := args[0]
	fs := command.NewFlags("agentuse harness context item " + op)
	fs.Usage = func() { fmt.Fprint(os.Stderr, itemContextUsage) }
	var version, before, base int64
	var ids, updateID, title string
	switch op {
	case "create":
		fs.StringVar(&title, "title", "", "条目标题")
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
		return command.UsageErr("未知的 agentuse harness context item 子命令 %s", op)
	}
	if err := command.Parse(fs, args[1:]); err != nil {
		return err
	}
	if version < 0 || before < 0 {
		return command.UsageErr("版本和游标须为非负整数")
	}
	write := op == "create" || op == "edit-body" || op == "publish"
	if !write && fs.NArg() != 0 {
		return command.UsageErr("%s 不接受位置参数", op)
	}
	text := strings.Join(fs.Args(), " ")
	if op == "create" && (strings.TrimSpace(title) == "" || !utf8.ValidString(title) || strings.TrimSpace(text) == "") {
		return command.UsageErr("需要 --title 标题和正文")
	}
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
	if op == "create" {
		client, err := c.ConversationClient(ctx)
		if err != nil {
			return err
		}
		item, err := client.CreateItem(ctx, sdk.CreateItemRequest{ConversationID: c.ConversationID, Title: title, Body: text})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(item)
	}
	client, detail, err := c.ItemClient(ctx)
	if err != nil {
		return err
	}
	id := detail.Item.ID
	if id == 0 {
		return fmt.Errorf("当前协作会话没有关联条目")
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
			out, err = client.GetItemVersion(ctx, id, version)
		}
	case "versions":
		out, err = client.ListItemVersions(ctx, id, before)
	case "updates":
		out, err = client.ListItemUpdates(ctx, id, before)
	case "messages":
		out, err = client.ListItemMessages(ctx, id)
	case "edit-body":
		out, err = client.EditItemBody(ctx, id, sdk.ItemBodyRequest{BaseVersion: base, Body: text, MessageIDs: messageIDs})
	case "publish":
		out, err = client.PublishItemUpdate(ctx, id, updateID, sdk.ItemUpdateRequest{Summary: text, MessageIDs: messageIDs})
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

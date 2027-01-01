package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	runservice "github.com/memory-co/agentuse/client/internal/service/run"
	"github.com/memory-co/agentuse/internal/command"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const conversationContextUsage = `agentuse harness context conversation — coordinate direct child conversations

Available in a collaborative root conversation:
  agentuse harness context conversation plan get
  agentuse harness context conversation plan set --file plan.md
  agentuse harness context conversation executors
  agentuse harness context conversation create [--title TITLE] --executor N [--users IDS] MESSAGE
  agentuse harness context conversation list
  agentuse harness context conversation read CHILD_ID [--round N]
  agentuse harness context conversation send CHILD_ID MESSAGE
  agentuse harness context conversation resolve CHILD_ID --round N

Your plan is shared with workspace readers. Keep a short Markdown summary of
objectives, assignments, acceptance criteria, progress and next steps. Use a
workspace-relative UTF-8 file (64 KiB max). An empty file clears your plan.

Each child is dedicated to one original objective and its deliverables. Create a
new child for every new independent objective, even when the Agent, repository,
or tools are the same, or an existing child is idle or finished. The same Agent
may execute multiple children. Keep each child ID with its original objective.
Use send only for clarification, additional requirements, corrections, review
feedback, or retries for that original objective. If the scope is unclear, prefer
a new child and pass the relevant facts and artifact references in its assignment.

Delegate work, briefly report the assigned children, and end this run immediately.
Do not poll, sleep, or repeatedly read/list to wait for children. Server sends a
notification when a child round containing your delegated work completes.
Read the notified round and confirm the original objective is met before using
resolve with that round number. Only the creating coordinator may resolve the
child, and the reported round must still be the latest one.
`
const childConversationUsage = `Execute the assigned task directly; child conversations cannot create children.
If blocked or clarification is needed, explain it in your final response and end
this round normally. Server notifies the creating coordinator after rounds that
include work they assigned. Reply to direct user requests in this conversation.
Use the status and attachment execution tools as needed.
`
const singleConversationUsage = "Execute directly in single mode; conversation delegation commands are not available.\n"

func contextConversationHelp(ctx context.Context, path string) string {
	c, err := runservice.OpenConversationContext(ctx, path)
	if err != nil {
		return conversationContextUsage
	}
	d, err := c.ConversationInfo(ctx)
	if err != nil {
		return singleConversationUsage
	}
	if d.Conversation.ParentConversationID != "" {
		return childConversationUsage
	}
	if d.Conversation.Mode != "collaborative" {
		return singleConversationUsage
	}
	return conversationContextUsage
}

func runContextConversation(ctx context.Context, path, run string, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(os.Stdout, contextConversationHelp(ctx, path))
		return nil
	}
	op := args[0]
	fs := command.NewFlags("agentuse harness context conversation " + op)
	title, users, planFile := "", "", ""
	var executor int
	var round int64
	switch op {
	case "executors", "list":
	case "plan":
		fs.StringVar(&planFile, "file", "", "工作目录内的 Markdown 文件")
	case "read", "resolve":
		fs.Int64Var(&round, "round", 0, "指定子会话轮次")
	case "create":
		fs.StringVar(&title, "title", "", "子会话标题")
		fs.IntVar(&executor, "executor", 0, "执行者编号")
		fs.StringVar(&users, "users", "", "用户 ID，逗号分隔")
	case "send":
		fs.StringVar(&users, "users", "", "用户 ID，逗号分隔")
	default:
		return command.UsageErr("未知 conversation 命令 %s", op)
	}
	// Flags may follow a child ID; -- preserves text that begins with a dash.
	flags, values := []string{}, []string{}
	for i := 1; i < len(args); i++ {
		v := args[i]
		if v == "--" {
			values = append(values, args[i+1:]...)
			break
		}
		if strings.HasPrefix(v, "-") {
			flags = append(flags, v)
			if !strings.Contains(v, "=") && v != "--help" && v != "-h" {
				i++
				if i == len(args) {
					return command.UsageErr("%s 缺少值", v)
				}
				flags = append(flags, args[i])
			}
		} else {
			values = append(values, v)
		}
	}
	fs.Usage = func() { fmt.Fprint(os.Stderr, contextConversationHelp(ctx, path)) }
	if err := command.Parse(fs, flags); err != nil {
		return err
	}
	if op == "plan" && (len(values) != 1 || !(values[0] == "get" && fs.NFlag() == 0 || values[0] == "set" && planFile != "")) {
		return command.UsageErr("agentuse harness context conversation plan get | plan set --file plan.md")
	}
	if (op == "executors" || op == "list") && len(values) != 0 {
		return command.UsageErr("%s 不接受位置参数", op)
	}
	if op == "read" && len(values) != 1 {
		return command.UsageErr("%s 需要 CHILD_ID", op)
	}
	if op == "resolve" && (len(values) != 1 || round <= 0) {
		return command.UsageErr("resolve CHILD_ID --round N（N 必须为正整数）")
	}
	if op == "create" && (executor < 1 || len(values) == 0) {
		return command.UsageErr("create --executor N MESSAGE")
	}
	if op == "send" && len(values) < 2 {
		return command.UsageErr("send CHILD_ID MESSAGE")
	}
	roundSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "round" {
			roundSet = true
		}
	})
	if roundSet && round <= 0 {
		return command.UsageErr("--round 必须为正整数")
	}
	c, err := runservice.OpenExecutionContext(ctx, path, run)
	if err != nil {
		return err
	}
	if op == "plan" {
		client, plan, err := c.PlanClient(ctx)
		if err != nil {
			return err
		}
		if values[0] == "get" {
			return json.NewEncoder(os.Stdout).Encode(plan)
		}
		markdown, err := readCoordinationPlan(c.Workspace, planFile)
		if err != nil {
			return err
		}
		if err = client.SetCoordinationPlan(ctx, c.ConversationID, markdown); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]bool{"saved": true})
	}
	client, err := c.ConversationClient(ctx)
	if err != nil {
		return err
	}
	d, err := client.GetConversation(ctx, "", c.ConversationID)
	if err != nil {
		return err
	}
	if d.Conversation.Mode != "collaborative" || d.Conversation.ParentConversationID != "" {
		return fmt.Errorf("只有多线程会话可管理直接子会话。子会话正常结束本轮后会自动通知协调者")
	}
	ids := func(s string) []string {
		out := []string{}
		for _, id := range strings.Split(s, ",") {
			if id = strings.TrimSpace(id); id != "" {
				out = append(out, id)
			}
		}
		return out
	}
	var result any
	switch op {
	case "executors":
		result, err = client.ListConversationExecutors(ctx, c.ConversationID)
	case "list":
		result, err = client.ListChildren(ctx, "", c.ConversationID)
	case "create":
		result, err = client.CreateConversation(ctx, "", sdk.CreateConversationRequest{Executor: executor, ParentConversationID: c.ConversationID, Title: title, Prompt: strings.Join(values, " "), ToUserIDs: ids(users)})
	case "read":
		if round > 0 {
			result, err = client.GetConversationRound(ctx, "", values[0], round)
		} else {
			result, err = client.GetConversation(ctx, "", values[0])
		}
	case "send":
		result, err = client.SendMessage(ctx, "", values[0], sdk.MessageRequest{Prompt: strings.Join(values[1:], " "), ToAgentIDs: []string{c.AgentID}, ToUserIDs: ids(users)})
	case "resolve":
		result, err = client.ResolveChildConversation(ctx, values[0], round)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func readCoordinationPlan(workspace, path string) (string, error) {
	f, err := os.OpenInRoot(workspace, path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sdk.MaxCoordinationPlanBytes+1))
	if err != nil {
		return "", err
	}
	markdown := string(data)
	if len(markdown) > sdk.MaxCoordinationPlanBytes || !utf8.ValidString(markdown) || strings.ContainsRune(markdown, 0) {
		return "", fmt.Errorf("协调计划须为不超过 64 KiB 的 UTF-8 文本，且不能包含空字符")
	}
	return markdown, nil
}

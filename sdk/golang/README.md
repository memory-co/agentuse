# agentuse(Go)

agentuse 的 Go 客户端，只用标准库。总体说明见 [sdk](../README.md)。

```bash
go get github.com/memory-co/agentuse/sdk/golang@main
```

```go
import agentuse "github.com/memory-co/agentuse/sdk/golang"

c := agentuse.New("http://agentuse.internal:8080", os.Getenv("AGENTUSE_TOKEN")) // admin 令牌，全局一个
uid := "u_10086"                                                                 // 已加入当前空间的 AgentUse 用户 ID

// 连接我的电脑：仅向设备所属用户展示 d.SetupCommand，供复制到目标电脑执行
d, err := c.CreateDevice(ctx, uid, "my-laptop")

// 电脑上线后，确认可选的执行器。登记人默认可用。
devices, err := c.ListRuntimeDevices(ctx, uid)

// 建一个 agent,运行时是这台电脑上的 claude;以后 PublishAgentVersion 发布完整新配置，agent 身份不变
runtime := agentuse.AgentRuntime{DeviceID: d.ID, Harness: "claude"}
a, err := c.CreateAgent(ctx, uid, agentuse.CreateAgentRequest{
    ID: "code-helper",
    AgentConfig: agentuse.AgentConfig{Name: "写代码", Manager: runtime, Executors: []agentuse.AgentRuntime{runtime}},
})

// 用这个 agent 发起任务，等它回完(用 ctx 控制超时)
r, err := c.CreateConversation(ctx, uid, agentuse.CreateConversationRequest{ToAgentIDs: []string{a.ID}, Prompt: "修一下 README 的错别字"})
wctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
defer cancel()
detail, err := c.WaitConversation(wctx, uid, r.Conversation.ID, 2*time.Second)
fmt.Println(string(detail.Messages[len(detail.Messages)-1].Content))

// 每条消息显式指定执行者；适配器 accepted 决定插话或新 run
reply, err := c.SendMessage(ctx, uid, r.Conversation.ID, agentuse.MessageRequest{Prompt: "再把 CHANGELOG 也改一下", ToAgentIDs: []string{a.ID}})
if err == nil {
	fmt.Println(reply.RunInputs)
}
```

可通过 `c.HTTPClient` 自定义超时和代理。快捷方法继续使用原有的 `agentuse` 类型，生成方法使用 `api` 包的类型。

## 生成的 HTTP 接口

使用 `github.com/memory-co/agentuse/sdk/golang/api` 中的参数和响应类型。以下示例用当前令牌读取指定空间的收件箱、视图和 PDF 的前 4 KiB。

```go
httpAPI := c.WithNamespace("default").API("")
inbox, err := httpAPI.ListInbox(ctx)
if err != nil { return err }
views, err := httpAPI.ListViews(ctx, api.ListViewsParams{Kind: "issue"})
if err != nil { return err }
fmt.Println(len(inbox), len(views))

res, err := httpAPI.PreviewAttachmentPDF(ctx, api.PreviewAttachmentPDFParams{
    ID: conversationID, AttachmentID: attachmentID, Range: "bytes=0-4095",
})
if err != nil { return err }
defer res.Body.Close()
_, err = io.Copy(dst, res.Body)
```

用 `api.Ptr(int64(0))` 等值显式设置可选参数。上传表单传 `api.Upload{Filename: name, Reader: reader}`。下载、PDF 和多格式页面渲染返回 `*http.Response`，调用方关闭 `Body`。`api.Version` 为本次生成的目标版本。

## 附件

先用 `CreateConversationRequest{}` 建空会话，上传文件后 `SendMessage` 开始。附件是 conversation 的独立资源，大小限制和权限见 [attachments API](../../docs/server/conversations.md)。

```go
f, err := os.Open("input.csv")
if err != nil { return err }
defer f.Close()
a, err := c.UploadAttachment(ctx, user, conversationID, "input.csv", f)
if err != nil { return err }
r, err := c.DownloadAttachment(ctx, user, conversationID, a.ID)
if err != nil { return err }
defer r.Close()
_, err = io.Copy(destination, r)
```

`ListAttachments(ctx, user, conversationID, limit, cursor)` 返回 `AttachmentPage`，用 `NextCursor` 继续取下一页；limit 为 0 时使用服务端默认值。另有 `GetAttachment`、`DeleteAttachment`。上传流由调用者关闭，下载流必须消费或关闭。下载响应头在 `Header` 中。

## 多 agent

```go
ss, err := c.CreateConversation(ctx, user, agentuse.CreateConversationRequest{})
if err != nil { return err }
reply, err := c.SendMessage(ctx, user, ss.Conversation.ID, agentuse.MessageRequest{
    Prompt: "分别看看实现与风险", ToAgentIDs: []string{"coder", "reviewer"},
})
if err != nil { return err }
detail, err := c.WaitMessageRuns(ctx, user, ss.Conversation.ID, reply.Message.ID, time.Second)
```

Reply.RunInputs 是受理后的输入事实，消息创建时 Reply.Runs 和 Reply.RunInputs 均为空。实际 UUID 及补充输入归属由 Client accepted 确认；等待时逐一检查消息目标、输入关联和 run 终态，明确拒绝见 Message.AgentErrors。另有 GetRun、WaitRun、CancelRun、ReplyRunRequest。新模式 WaitConversation 默认等全部执行终态，可传 WaitOptions{ReturnOnWaiting:true}。

消息使用 `to_agent_ids` 和 `to_user_ids`，可同时指定；返回值始终包含这两组数组。只接受新字段，不保留旧字段别名。

```go
// 只发给已有会话读取权限的用户，不启动 Agent。
r, err := c.SendMessage(ctx, uid, conversationID, agentuse.MessageRequest{
    Prompt: "请查看结果", ToUserIDs: []string{uid},
})
```

`ListRunAttachments(ctx, user, conversationID, runID, limit, cursor)` 和 `AllRunAttachments(ctx, user, conversationID, runID)` 只读取该 run 上传到会话的输出文件。设备密钥上传必须设置 `Client.RunID`，Server 校验 run 属于该设备、会话且仍在活动中；用户通过 API 上传输入无需 run ID。执行中的 AI 使用 [context 文件命令](../../docs/client/context.md)，无需自行配置 SDK。

逐条消息通过 `attachment_ids` 选择本次文件；未提供则没有附件。Message 返回 `attachments` 元数据快照，Attachment 的 `relative_path` 是当前 conversation 内的路径，用户上传归入 `user_input/`。文件树与接口见 [对话文件](../../docs/server/conversation-files.md)。

## 模式与子对话

创建时 mode 为 single（默认）或 collaborative，创建后不可改。两种模式均支持多个 Agent。子对话由协作 Agent 通过 context conversation create 创建，固定 single；parent_agent_id 由实际来源决定，人类请求不能代填父对话创建。

```go
r, err := c.CreateConversation(ctx, uid, agentuse.CreateConversationRequest{Mode: agentuse.ConversationModeCollaborative, Prompt: "拆分任务并汇总", ToAgentIDs: []string{"planner"}})
children, err := c.ListChildren(ctx, uid, r.Conversation.ID)
// 所有节点无活跃执行时，显式删除整个子树。
err = c.DeleteConversationTree(ctx, uid, r.Conversation.ID)
```

设备工具使用 Source/source 携带实际 conversation_id、agent_id、session_id、run_id，由 Server 验证；不另申请工作令牌。向父反馈和最终回复的回传规则见 [Conversation 文档](../../docs/server/conversations.md#模式与嵌套)。

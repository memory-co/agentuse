## 会话设计

**Conversation 的出发点，是在网页上还原各类 Harness 的原生 session 对话体验。** 在终端用 Codex、Claude Code 或 Pi 时，你可以交代一个目标，看着 Agent 执行，在它需要确认时回答，拿到结果后沿着原来的上下文继续追问。在网页里打开一条对话，也应该能这样继续。

原生 session 仍由执行设备上的 Harness 管理。Client 通过适配器把各 Harness 支持的执行进展、提问和结果呈现在同一个网页界面，用户的回答再送回发起提问的 Harness。

当同一件事需要多个人参与、多个 Agent 接力，或用户把从探索开始的对话绑定到事项时，就需要一份大家都能接着看的记录。**Conversation 就是工作区里这条可以共同继续的对话。** 各 Agent 使用自己的原生 session，参与者从探索或事项进入时，看到的是同一条对话里的发言和结果。

### 1. 系统拓扑

[![会话系统拓扑。网页、SDK 和 CLI 通过 HTTP 使用 Server，执行设备上的 Client 主动通过 WebSocket 连接。](./topology.svg)](./topology.svg)

Server 保存会话、消息、轮次和已上报的执行记录，并按消息中固定的 Agent 版本、设备和 Harness 派发。Client 在设备上选择对应的原生 session、提交输入，并通过 WebSocket 上报 `accepted`、执行事件和 `result`。`session_id` 标识 Client 的原生执行会话，与共享的 `conversation_id` 是不同的标识。

### 2. 一条消息如何变成执行和回复

一条 **Message** 是对话中的一次发言，一次 **Run** 是 Harness 确认受理的实际执行。一条发言可以交给多个 Agent，执行中的 Agent 也可能接收一条补充发言。

[![M1 分别进入 coder 的 R1 和 reviewer 的 R2，补充消息 M2 也被 coder 受理到 R1。run_inputs 连接消息与实际执行。](./execution.svg)](./execution.svg)

1. **先保存消息。** `messages.to_agent_ids` 指定要执行的 Agent。用户收件人或普通备注会写入历史。消息的作者、收件人和引用回复相互独立，`reply_to_message_id` 只指向同一会话的消息。
2. **受理时建立关联。** Client 上报适配器实际返回的 `run_id` 和 `input_id`，Server 才写入 `runs` 和 `run_inputs`。同一条 M1 可以被不同 Agent 受理到 R1 和 R2。同一个 R1 也可以继续受理 M2。补充消息进入现有 Run 还是新 Run，以适配器的受理结果为准。
3. **最终回复写回历史。** Server 原子保存结果、更新执行状态，并在有最终回复时用 `runs.result_message_id` 指向新消息。回复的 `reply_to_message_id` 指向该 Run 的首条输入。原生审批和提问的回答走该 Run 的 request/reply 接口。

一个 **Round** 是同一会话中的连续消息区间。一轮可以包含多条消息和多个 Run。第一条发给 Agent 的输入开启轮次，所有相关投递与运行收束后固定起止序号。离线、等待人工回复和仍未确认的投递都会让该轮继续保持开放。

### 3. 父子会话与回报

[![协作根可以委派多个 single 子会话。包含协调者委派的轮次结束后回报一次。只有用户直接输入的轮次不回报父侧。](./nesting.svg)](./nesting.svg)

- **最多两层。** 顶层可在创建时选择 `single` 直接执行，或 `collaborative` 协调。只有顶层协作会话中已校验的 Agent 可以创建 `single` 子会话。Server 从来源写入 `parent_conversation_id` 和 `parent_agent_id`。一个子会话对应一个独立目标，澄清或返工可以继续使用它。
- **按轮回报。** 一轮包含创建者 Agent 的委派时，Server 在该轮收束后向父会话写一条 `child_conversation` 通知，指定子会话和轮次。只有用户直接对话的一轮留在子会话。委派与用户输入同轮时，该轮仍回报一次。
- **协调者审核后决定下一步。** 协调者按轮次读取子会话，目标达成可标记完成，需要修正就发补充消息。子结果先保存，父通知可补送并按轮次去重。如果父会话绑定的事项已关闭，通知仍写入父历史，暂不派发给 Agent。

事项和会话可独立创建，绑定要求工作区和所有者一致，绑定后是一对一关系。事项是否开放约束绑定会话能否继续派活，执行进度由投递和 Run 独立决定。子事项层级与执行子会话层级也各自独立。

### 4. 数据库表

以下是 v4 基线 `0001_v4` 的核心表与关联。点击表名可查看对应的 Go 模型，版本变更见[迁移定义](../../../server/internal/database/migrations.go)。

| 表 | 主键与关键关联 | 职责 |
| --- | --- | --- |
| [`conversations`](../../../server/internal/database/conversations.go) | `id`、`workspace_id`。子会话记录 `parent_conversation_id`、`parent_agent_id` | 标题、归属、模式和当前状态 |
| [`messages`](../../../server/internal/database/messages.go) | `id`。会话内 `(conversation_id, seq)` 唯一 | 正文、作者、收件人、固定派发路由 `agent_targets`、回复和附件快照 |
| [`conversation_rounds`](../../../server/internal/database/conversation_rounds.go) | `(conversation_id, seq)`。`start_message_seq`、`end_message_seq` | 固定轮次的消息区间，每条会话最多一个活动轮次 |
| [`runs`](../../../server/internal/database/runs.go) | `id`，即 `run_id`。`conversation_id`、`first_message_id`、可空的 `result_message_id` | 执行身份、设备与原生 session、状态和结果 |
| [`run_inputs`](../../../server/internal/database/run_inputs.go) | `(run_id, input_id)`，通过 `message_id` 指向原消息 | 记录已受理输入，连接 Message 和 Run |
| [`run_events`](../../../server/internal/database/run_events.go) | `id`。按 `(device_id, session_id, event_seq)` 去重 | 执行事件和原始载荷，可按 Run 分页读取 |
| [`run_requests`](../../../server/internal/database/run_requests.go) | `request_id`，关联 `run_id` | 执行器的审批、提问及用户回答 |
| [`run_controls`](../../../server/internal/database/run_controls.go) | `seq`，关联 `run_id` | 发给 Client 的回答、取消等控制记录 |
| [`attachments`](../../../server/internal/database/attachments.go) | `id`、`conversation_id`、`relative_path` | 会话文件元数据，字节由文件存储管理 |
| [`issues`](../../../server/internal/database/issues.go) | `issue_id`，可空且唯一的 `conversation_id` | 可选的一对一绑定及事项开关状态 |

父通知落在 `messages`，用 `(conversation_id, author_conversation_id, author_round_seq)` 保证同一子轮次最多写一次。消息派发目标与受理关系分别保存在 `messages.agent_targets` 和 `run_inputs`。

### 5. 接口

下表的业务路径统一加前缀 `/api/workspaces/{workspace_id}`。完整请求、响应和授权规则见 Server 的交互式 [API 文档](../../server/api.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 创建或列出会话 | `POST /conversations`、`GET /conversations`。列子会话加 `?parent_conversation_id={id}`，创建子会话时在请求体传父 ID |
| 读取会话与指定轮次 | `GET /conversations/{id}`，可加 `?view=summary` 或 `?round={seq}` |
| 发消息 | `POST /conversations/{id}/messages`，显式提交收件人及选用的附件 |
| 为本地 session 补齐共享历史 | `GET /conversations/{id}/messages/{message_id}/agents/{agent_id}/context?session_id={session_id}`，由 Client 在提交本次输入前调用 |
| 重命名、结束、重开或删除 | `PATCH /conversations/{id}`、`POST /conversations/{id}/resolve` 或 `/reopen`、`DELETE /conversations/{id}`。删除带子会话的树需显式传 `recursive=true` |
| 读 Run 和事件 | `GET /conversations/{id}/runs/{run_id}`，详细事件走同路径下的 `/events` 分页 |
| 取消或回答原生提问 | `POST /conversations/{id}/runs/{run_id}/cancel`、`POST /conversations/{id}/runs/{run_id}/requests/{request_id}/reply` |
| 读写会话文件 | `GET / POST /conversations/{id}/attachments`、`GET / PUT /conversations/{id}/files/{path...}` |
| 绑定事项 | `PUT /issues/{issue_id}/conversation`、`GET /conversations/{id}/issue` |

协调者使用 `context conversation create`、`read CHILD_ID --round N`、`send` 和 `resolve CHILD_ID --round N` 调用同一套会话接口。Client 用 `/api/client/ws` 投递和上报，浏览器用工作区的 `/browser/ws` 接收资源变更通知。

### 相关文档

- [探索使用说明](../../server/explorer/use/readme.md) · [探索的数据结构](../../server/explorer/schema/readme.md) · [事项使用说明](../../server/issues/use/readme.md)
- [会话 API、SDK 和字段手册](../../server/conversations.md) · [会话文件](../../server/conversation-files.md)
- [设备设计与 Harness](../device/readme.md)
- [历史设计 · 共享会话](../../../designs/v3/server-conversation.md) · [历史设计 · 嵌套协作](../../../designs/v3/server-conversation-nest.md)

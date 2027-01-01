## conversationService · 会话服务

**Conversation 的出发点，是在网页上还原各类 Harness 的原生 session 对话体验。** 在终端用 Codex、Claude Code 或 Pi 时，你可以交代一个目标，看着 Agent 执行，在它需要确认时回答，拿到结果后沿着原来的上下文继续追问。在网页里打开一条对话，也应该能这样继续。

原生 session 仍由执行设备上的 Harness 管理。Client 通过适配器把各 Harness 支持的执行进展、提问和结果呈现在同一个网页界面，用户的回答再送回发起提问的 Harness。

当同一件事需要多个人参与、多个 Agent 接力，或用户把从探索开始的对话绑定到问题时，就需要一份大家都能接着看的记录。**Conversation 就是工作区里这条可以共同继续的对话。** 各 Agent 使用自己的原生 session，参与者从探索或问题进入时，看到的是同一条对话里的发言和结果。

### 1. 系统拓扑

[![会话系统拓扑。网页、SDK 和 CLI 通过 HTTP 使用 Server，执行设备上的 Client 主动通过 WebSocket 连接。](./topology.svg)](./topology.svg)

Server 保存会话、消息、轮次和已上报的执行记录，并按消息中固定的 Agent 版本、设备和 Harness 派发。Client 在设备上选择对应的原生 session、提交输入，并通过 WebSocket 上报 `accepted`、执行事件和 `result`。`session_id` 标识 Client 的原生执行会话，与共享的 `conversation_id` 是不同的标识。

#### 外部群聊

[聊天渠道服务](../channelService/readme.md)按群匹配新消息。每个渠道下的每个外部群对应一个顶层会话。外部发言以 `source=channel`、`author_role=external` 存入同一条时间线，参与收件箱未读统计，不创建轮次或智能体任务。

#### 语音通话与任务同步

浏览器通过现有通知 WebSocket 连接 Server，Server 复用设备 WebSocket 转发音频。只有设备上的 Codex 适配器通过 WebRTC 访问模型。浏览器在重连、相关设备状态变化或会话重新空闲时检查可用性。音频不入库。队列拥塞时可丢弃音频帧，始终为挂断或错误保留位置。

Server 核验会话和设备所有者后，按已完成的 Run 固定本次通话的来源。挂断只释放媒体。设备上已经受理的任务仍通过 [harnessctl 语音协议](../../../harnessctl/README.md#22-voice--设备侧实时语音可选) 同步。

1. 适配器把通话、输入和 Run 的 ID 写入同一条 `accepted`。Client 从持久化游标补送 `voice.task`，无需浏览器在线。
2. Server 核对工作区、设备、公钥指纹和原生 session，在一个事务里保存消息、派发内容和输入映射。同一个输入重试只返回原派发内容，冲突的重试会被拒绝。
3. Client 保存关联并走普通 Run 上报流程。收到 Server 确认后才推进游标，不重复向模型提交。处理到 `voice.drained` 时清理临时路由，删除会话也会清理残留记录。

#### 语音和文字共用消息流

- [Codex 适配器](../../../harnessctl/harness/codex/lib/voice.py) 收到 `transcript/done` 后，把每个最终分段写入设备事件文件。用户与智能体都保留原始发言。临时增量和音频不写入消息。
- Server 在设备握手中声明 `voice_history`。[Client](../../../client/internal/service/run/server_connection.go) 只从事件文件按顺序发送最终转写、已受理的任务和结束标记。转写与结束标记均等待 Server 确认后再推进游标。旧 Client 仅在通话在线期间保存收到的字幕，不能断线补送。
- [conversationService](../../../server/internal/service/conversation/voice.go) 校验工作区、设备、公钥指纹、原生会话和授权来源。用户身份取自通话，智能体及版本取自来源 Run。按 `(voice_call_id, voice_item_id)` 去重，转写的 `voice_item_id` 为日志行结束偏移。重放同一条只保存一次，连续两次说同样的话会保留两条。
- 文字、转写和任务输入分别标记为 `text`、`voice`、`voice_task`。转写没有派发目标，不创建 Run。原生委派按 `input_id` 绑定，转写事件没有对应的委派 ID。界面把委派输入放在 Run 详情，避免在时间线重复显示用户气泡。任务输入不额外触发收件箱通知。
- 转写和文字按 `messages.seq` 排列，使用相同的工作区阅读权限与会话删除规则。挂断后清理临时路由，不删除历史发言。

### 2. 消息与轮次

一条 **Message** 是对话中的一次发言。Server 先保存消息，再按 `messages.to_agent_ids` 向目标 Agent 派发。普通备注和只发给用户的消息保留在对话历史中。作者、收件人和引用回复各有独立字段，`reply_to_message_id` 只指向同一会话的消息。

执行器受理后，runService 记录实际执行。生成最终回复时，conversationService 将回复写回会话历史。[Run 生命周期与数据表](../runService/readme.md)

一个 **Round** 是同一会话中的连续消息区间。一轮可以包含多条消息和多个 Run。第一条发给 Agent 的输入开启轮次，所有相关投递与运行收束后固定起止序号。离线、等待人工回复和仍未确认的投递都会让该轮继续保持开放。

### 3. 父子会话与回报

[![协作根可以委派多个 single 子会话。包含协调者委派的轮次结束后回报一次。只有用户直接输入的轮次不回报父侧。](./nesting.svg)](./nesting.svg)

- **最多两层。** 顶层可在创建时选择 `single` 直接执行，或 `collaborative` 协调。只有顶层协作会话中已校验的管理者可以创建 `single` 子会话，并为它选择当前智能体版本的一个执行者。Server 从来源写入 `parent_conversation_id` 和 `parent_agent_id`。一个子会话对应一个独立目标，澄清或返工沿用同一个执行者。要切换执行者时另建子会话。
- **按轮回报。** 一轮包含创建者 Agent 的委派时，Server 在该轮收束后向父会话写一条 `child_conversation` 通知，指定子会话和轮次。只有用户直接对话的一轮留在子会话。委派与用户输入同轮时，该轮仍回报一次。
- **协调者审核后决定下一步。** 协调者按轮次读取子会话，目标达成可标记完成，需要修正就发补充消息。子结果先保存，父通知可补送并按轮次去重。如果父会话绑定的问题已关闭，通知仍写入父历史，暂不派发给 Agent。

问题和会话可以先各自创建，再建立关联。会话响应提供关联的 `item_id`。问题关闭后，绑定的会话暂停新的派发。[条目服务及绑定接口](../itemService/readme.md)

#### 协调计划

每个管理者在协作父会话中有一份共享的 Markdown 计划。比如同一会话里，开发管理者记录“子会话 A 负责接口，选执行者 2 因为它有测试库，验收条件是分页测试通过”，评审管理者另存自己的检查清单。子会话回报后，管理者在下一次 Run 中读取自己的计划，核对实际结果，更新验收结论和下一步。

- [协调计划读写](../../../server/internal/service/conversation/plans.go)使用当前 Run 的会话和 Agent 身份定位绑定。在多线程会话中，只有父会话里对应管理者的活动 Run 可以写入。单线程会话、子会话和用户不能写入。
- 管理者用 `agentuse harness context conversation plan get` 读取，用 `agentuse harness context conversation plan set --file plan.md` 整份替换。文件位于工作目录内，使用 UTF-8，最多 64 KiB。初始值为空，空文件清空计划，只保留最新版。
- 工作区成员在父会话的「会话资料 → 协调计划」按管理者查看非空计划。更新会通知侧栏刷新，不产生消息或未读提醒。只写可共享的任务摘要，不写密钥和私有推理过程。
- Server 按子会话轮次和回报消息判断派发进度。编辑或清空计划不影响派发、验收和条目评论回填。

### 会话成员与收件箱

工作区成员可以阅读工作区内所有顶层会话和子会话的消息、文件及运行事件，无需加入会话或关联条目。顶层会话的创建者是所有者，可在「会话成员」中添加或移除同一工作区的成员。会话成员可以发言和上传文件，子会话继承顶层会话的成员关系。`to_user_ids` 指定单条消息的用户收件人。所有者和工作区管理员可以管理会话状态及执行操作。关联条目后，工作区成员还可以通过条目动态 @ 智能体。

[收件箱服务](../inboxService/readme.md)为每个成员保留一条顶层会话记录。加入时不补发旧消息。本人发言会更新排序，其他成员的消息和 Agent 最终回复会产生未读提醒。每个子会话在轮次结束时单独提醒，直接追问的结果也会投递。写回父会话的自动回报不会重复计数。

浏览器打开父会话时只确认父会话中看到的消息。打开子会话时，按已展示轮次的结束序号确认该子会话的结果。还有任一来源未读，父会话的红点就会保留。事务提交后通过 WebSocket 通知浏览器刷新。移除成员会清理该人的条目和通知，工作区内的阅读权限保持不变。

### 4. 数据库表

点击表名可查看对应的 Go 模型。[数据库初始化](../../../server/internal/database/0001_baseline.go)创建会话成员表和收件箱表。

| 表 | 主键与关键关联 | 职责 |
| --- | --- | --- |
| [`conversations`](../../../server/internal/database/models/conversations.go) | `id`、`namespace`。子会话记录 `parent_conversation_id`、`parent_agent_id` | 标题、归属、模式和当前状态 |
| [`conversation_member`](../../../server/internal/database/models/conversation_member.go) | `(namespace, conversation_id, user_id)` | 顶层会话的所有者、参与成员及加入时间 |
| [`inbox`](../../../server/internal/database/models/inbox.go) | `namespace, user_id, resource_type, resource_id` | 收件箱服务维护每个成员的顶层会话入口、活动时间与未读数 |
| [`inbox_notification`](../../../server/internal/database/models/inbox.go) | 收件箱主键加 `source_type, source_id, event_type` | 每个来源的待阅提醒及最新序号，读完即删 |
| [`conversation_voice_calls`](../../../server/internal/database/models/conversation_voice_calls.go) | `id`, `conversation_id`, `source_run_id` | 通话期间的授权来源和输入到消息的映射，不含音频或字幕 |
| [`conversation_agent_bindings`](../../../server/internal/database/models/conversation_agent_bindings.go) | `(conversation_id, agent_id)` | 固定 Agent 版本、管理者或执行者编号、设备、CLI 和模型。管理者的 `coordination_plan` 可独立更新 |
| [`conversation_run_delegations`](../../../server/internal/database/models/conversation_run_delegations.go) | `(parent_run_id, child_conversation_id, child_round_seq)` | 父 Run 委派到子会话的指定轮次，回报后补上 `report_message_id`，供[条目评论](../../../server/internal/service/item/comment_replies.go)跟踪后续评审并回填回复 |
| [`messages`](../../../server/internal/database/models/messages.go) | `id`。会话内 `(conversation_id, seq)` 唯一 | 正文、作者、收件人、来源和语音标识、固定派发路由 `agent_targets`、回复和附件快照 |
| [`conversation_rounds`](../../../server/internal/database/models/conversation_rounds.go) | `(conversation_id, seq)`。`start_message_seq`、`end_message_seq` | 固定轮次的消息区间，每条会话最多一个活动轮次 |

父通知落在 `messages`，用 `(conversation_id, author_conversation_id, author_round_seq)` 保证同一子轮次最多写一次。消息派发目标与受理关系分别保存在 `messages.agent_targets` 和 `run_inputs`。

消息附件固定引用一个文件版本，文件记录、路径版本和字节存储由[文件服务](../fileService/readme.md)管理。

### 5. 接口

下表的业务路径统一加前缀 `/apis/agentuse.net/v1/namespaces/{namespace}`。完整请求、响应和授权规则见 Server 的交互式 [API 文档](../../server/api.md)。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 创建或列出会话 | `POST /conversations`、`GET /conversations`。列子会话加 `?parent_conversation_id={id}`，创建子会话时在请求体传父 ID 和执行者编号 `executor` |
| 管理者读取、覆盖自己的计划，写入请求体为 `{"markdown":"…"}` | `GET /conversations/{id}/plan`、`PUT /conversations/{id}/plan` |
| 工作区成员查看所有非空计划 | `GET /conversations/{id}/plans` |
| 管理者查看执行者及本对话运行统计 | `GET /conversations/{id}/executors` |
| 读取会话与指定轮次 | `GET /conversations/{id}`，可加 `?view=summary` 或 `?round={seq}` |
| 成员 | `GET /conversations/{id}/members`。所有者用 `GET /conversations/{id}/member-candidates` 查找可添加的人，用 `PUT` 或 `DELETE /conversations/{id}/members/{user_id}` 添加或移除 |
| 收件箱 | `GET /conversations/inbox` 返回顶层会话及 `unread_count`。`GET /conversations/{id}/unread-children` 返回当前成员有未读结果的子会话 ID |
| 确认已读 | `PUT /conversations/{id}/read` 提交已看到的 `message_seq`，路径使用实际打开的父会话或子会话 ID |
| 发消息 | `POST /conversations/{id}/messages`，显式提交收件人及选用的附件 |
| 为本地 session 补齐共享历史 | `GET /conversations/{id}/messages/{message_id}/agents/{agent_id}/context?session_id={session_id}`，由 Client 在提交本次输入前调用 |
| 重命名、结束、重开或删除 | `PATCH /conversations/{id}`、`POST /conversations/{id}/resolve` 或 `/reopen`、`DELETE /conversations/{id}`。删除带子会话的树需显式传 `recursive=true` |
| 读写会话文件 | `GET / POST /conversations/{id}/attachments`、`GET / PUT / DELETE /conversations/{id}/files/{path...}` |

管理者使用 `agentuse harness context conversation executors`、`create --executor N MESSAGE`、`read CHILD_ID --round N`、`send` 和 `resolve CHILD_ID --round N` 调用同一套会话接口。Client 用 `/api/client/ws` 投递和上报，浏览器用工作区的 `/apis/agentuse.net/v1/namespaces/{namespace}/browser/ws` 接收资源变更通知。

### 相关文档

- [探索使用说明](../../server/explorer/use/readme.md) · [探索的数据结构](../../server/explorer/schema/readme.md) · [问题使用说明](../../server/issues/use/readme.md)
- [会话 API、SDK 和字段手册](../../server/conversations.md) · [会话文件](../../server/conversation-files.md)
- [设备设计与 Harness](../clientService/readme.md)
- [历史设计 · 共享会话](../../../designs/v3/server-conversation.md) · [历史设计 · 嵌套协作](../../../designs/v3/server-conversation-nest.md)

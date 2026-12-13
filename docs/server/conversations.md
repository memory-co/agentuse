# Conversation 接口与命名

Server 使用 conversation 表示共享对话：保存消息、消息收件人、附件以及关联的 run。Client 的 session 表示本地 harness 执行会话；一个 conversation 可以涉及多个 Client、session 和 run。

Server 对话接口统一使用 `/apis/agentuse.net/v1/namespaces/{namespace}/conversations`。`{namespace}` 填工作区标识，以下业务请求使用 `Accept: application/vnd.agentuse.dto+json`。旧的 `/api/sessions`、`/api/session` 不注册、不跳转，也不提供兼容别名。运行中 Server 的 `/api/docs` 和 `/api/openapi.json` 提供业务接口的字段定义。

会话与消息 DTO 见 [sdk/golang/types.go](../../sdk/golang/types.go)，Run、事件与分页 DTO 见 [sdk/golang/runs.go](../../sdk/golang/runs.go)。请求与回包的路由绑定及前端类型见 [DTO 源码索引](api.md#dto-源码索引)。

[会话服务设计](../platform/conversationService/readme.md)说明系统拓扑、消息、轮次和父子协作。[执行服务设计](../platform/runService/readme.md)说明派发、受理和 Run 数据表。

## 语音消息

对话快照的 `messages` 同时返回文字和通话转写，按 `seq` 排列。双方的正式转写会保存到对话，工作区成员可见。音频不保存。

| `source` | 含义 | 展示方式 |
|---|---|---|
| `text` | 普通文字及 Run 结果 | 原有消息样式 |
| `voice` | 用户或智能体的一段最终转写 | 按作者展示，标记麦克风 |
| `voice_task` | 语音模型交给执行器的任务输入 | 通过 Run 的输入详情查看 |

`voice_call_id` 标识一次通话，`voice_item_id` 标识通话中的一条记录。两者由服务端填写。相同的文字可以是不同发言，请使用消息 ID 区分。

## HTTP 接口

下表路径以 `/apis/agentuse.net/v1/namespaces/{namespace}` 为前缀。

同一工作区的用户可以读取全部会话、子会话、附件和运行事件。加入会话后可在个人收件箱中跟踪并参与讨论。设备执行票据仍限于获授权的会话和操作。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET / POST | `/conversations` | 顶层列表 / 创建对话 |
| GET | `/conversations?parent_conversation_id=P` | 直接子对话列表 |
| GET | `/conversations/{id}?round=N` | 读取指定轮次的消息及执行范围 |
| GET / DELETE | `/conversations/{id}` | 读取完整快照 / 删除对话 |
| PATCH | `/conversations/{id}` | 使用 `{"title":"新名称"}` 重命名当前对话 |
| POST | `/conversations/{id}/messages` | 发送消息，明确指定收件人与附件 |
| POST | `/conversations/{id}/resolve` | 用户标记完成。创建者 Agent 可用活动 run 的执行票据和 `?round=N` 确认子会话完成 |
| POST | `/conversations/{id}/reopen` | 用户重新打开会话 |
| GET | `/conversations/{id}/runs/{run_id}` | 读取 run 及事件，`view=metadata` 改为读取运行、输入和问题 |
| GET | `/conversations/{id}/runs/{run_id}/events` | 按事件 ID 升序读取，使用 `cursor` 接在上一页之后，`limit` 默认 20，最大 50 |
| GET | `/conversations/{id}/runs/{run_id}/events/{event_id}` | 下载该次运行的单条完整事件 JSON |
| POST | `/conversations/{id}/runs/{run_id}/cancel` | 取消 run |
| POST | `/conversations/{id}/runs/{run_id}/requests/{request_id}/reply` | 回答原生执行请求 |
| GET | `/conversations/{id}/messages/{message_id}/agents/{agent_id}/context` | Client 补齐共享历史；查询参数 `session_id` 指定实际本地 session |
| GET / POST | `/conversations/{id}/attachments` | 列出 / 上传附件 |
| GET / DELETE | `/conversations/{id}/attachments/{attachment_id}` | 附件元数据 / 删除未引用附件 |
| GET | `/conversations/{id}/attachments/{attachment_id}/content` | 下载附件内容 |
| GET / PUT / DELETE | `/conversations/{id}/files/{path...}` | 按路径读取、写入或隐藏版本化会话文件 |

父会话与子会话都可在完整会话页的标题旁重命名。仅会话所有者或工作区管理员可重命名。服务端去除标题首尾空白后保存并返回会话对象。重命名只更新 `title`。

会话页面用 `GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}?view=summary` 读取消息、轮次和运行摘要。可与 `round=N` 一起使用。打开运行详情后，页面才读取该 run 的明细和事件，事件翻页时用返回的 `next_cursor` 继续读取。长于 4096 字元的事件返回 `payload_preview`，可单独下载完整 JSON。省略 `view` 时，会话快照和 run 详情沿用原有完整响应。

## 多 Agent 共享消息示例

先用 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations` 和请求体 `{}` 创建空会话，再向该会话的 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages` 发送：

```json
{"prompt":"分别看看实现和风险","to_agent_ids":["coder","reviewer"],"to_user_ids":["alice"]}
```

前提是这些 Agent 可用于当前用户，用户收件人是会话成员或工作区管理员。只有 Agent 收件人触发执行，两组都为空时只保存备注。返回包含 `message`、`runs`、`run_inputs`，有 Agent 收件人时额外返回 `round`；实际 run ID 在 Client 的 accepted 后才确定。命令行操作见 [Client conversation 命令](../client/cli.md#conversation远端会话)。

## 模式与嵌套

创建时可指定 `mode: "single" | "collaborative"`，省略默认 single，创建后不可修改。single 在当前对话中完成任务；collaborative 的 Agent 负责拆分、协调和汇总，在本机 `context conversation` 命令中创建子对话。两种模式都支持多个 Agent。

协调者按用户期望的最终结果划分子会话。独立目标分别创建子会话，即使由同一执行者处理。需要更换执行者时，新建子会话并移交相关上下文。原目标内的方案选择、执行、验证、澄清、返工和重试都沿用原子会话。

一轮结束只表示该轮输入和执行已经收束。若仍需用户选择，协调者在提问前把子会话 ID、轮次、选项和后续工作写入共享计划，保留子会话为未结案状态。若用户只要求报告，验收报告即可结案。明确终止时记录实际进度，避免把未执行的步骤记为成功。

协调者通过延期决策续跑时，Server 检查提问所在 Run 的输入。仅当唯一输入是该协调者的直接子会话报告、子会话仍空闲且报告仍是最新一轮时，才在续跑上下文中提示该子会话 ID、轮次和 `send` 命令。协调者仍需核对计划、当前进度和操作权限。若子会话直接发问并已自动恢复，父会话无需重复派发。

子对话必须为 single，最多两层。`parent_conversation_id` 指向协作父对话，`parent_agent_id` 由 Server 从已验证的创建 Agent 来源自动填写，不能在请求中指定。管理者通过 `GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/executors` 获取当前智能体版本的执行者编号和该对话树的运行统计。用请求字段 `executor` 选择编号，Server 为子对话固定该运行时，并在首条消息中设置当前智能体为收件人。人类创建顶层对话，不能手工指定父对话代建子对话。

```json
{"mode":"collaborative","title":"改进搜索","prompt":"请分工实现并汇总","to_agent_ids":["planner"]}
```

查询 `GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations?parent_conversation_id=P` 列出直接子对话。父子关系、mode、标题和状态均位于普通 `conversation` 对象中。前端左侧导航可展开子会话，协作会话右侧独立显示子会话列表；子页面通过顶部标题栏中、标题前的左箭头返回父会话；桌面同时显示“返回父会话”，小屏幕保留图标和可访问名称。“文件”按钮或消息附件打开文件管理器弹层，各会话文件树互相独立。删除有子会话的根节点必须显式 `DELETE /apis/agentuse.net/v1/namespaces/{namespace}/conversations/P?recursive=true`，所有节点均不能有活跃执行或待派发输入。

子会话的结果只保存在子会话中。整轮所有 Agent 输入和执行结束后，Server 自动向父会话生成一条通知：

```json
{
  "author_role": "child_conversation",
  "author_conversation_id": "child-uuid",
  "author_round_seq": 1,
  "to_agent_ids": ["creating-parent-agent"],
  "to_user_ids": [],
  "attachments": [],
  "content": "Child conversation finished round 1. Read this round and review its results."
}
```

这条消息的作者是子会话，author_agent_id、author_agent_version_id 和 author_user_id 为空。它走普通消息分配，固定唤起创建子会话的 parent_agent_id，不依赖创建时的父 run 存活。前端默认折叠通知，只显示子会话来源、轮次和结束状态；展开后可查看详情、收件人及本轮结果链接，减少与协调者回复的重复。子会话保留各 Agent 的原始回复。没有 Client 主动向父发消息的命令或 API。

每个 conversation 有本地递增的 rounds。第一条含 Agent 收件人的输入开始一轮；尚未结束时的追加输入属于同一轮。所有 run 和投递均已收束时固定 end_message_seq/finished_at，每轮只生成一次父通知。失败、取消和已确认拒绝也会结束；离线、unknown 和原生人工等待不会。空会话、备注、仅用户收件人、文件上传、标记完成不产生轮次通知。

子 Agent 缺少信息时在最终回复中说明问题并正常结束，协调者收到通知后读取该轮，再通过普通 send 指定子 Agent 发出答案，开始下一轮。整轮结束不等于任务成功，需要检查所有消息、runs、run_inputs 和消息上的 agent_errors。

协调者审核结果并确认子会话的原目标已经达成后，可通过 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/resolve?round=N` 标记该子会话为 `resolved`。Server 要求执行者是 `parent_agent_id`，当前 run 属于该父会话，`N` 是子会话最新且已结束并回报的一轮。存在更新轮次或子会话仍忙时返回 `409`。用户点击「标记完成」时直接调用同一接口，省略 `round`。

`GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations/C?round=N` 只返回该轮范围内的消息、关联投递、run、事件和问题，rounds 只有该轮；不存在返回 404，非法轮次返回 400。消息范围在结束后固定，不混入下一轮。conversation 的状态和 parent_delivery 仍是当前投影。页面的轮次视图只读，可返回完整会话。

已结束子轮次的 parent_delivery / parent_message_id / parent_delivery_error 是只读投影：pending 表示待补送，delivered 表示父消息与目标分配已保存，failed 表示创建 Agent 已删除。delivered 不代表父 Agent 已处理。子结果先提交，父侧故障不回滚它；Server 重启或重放会按轮次补送，同一来源轮次不重复通知。

附件仍留在各自文件树，协调者显式读取子产物，不能复用子附件 ID。删除尚有待送轮次的子会话会被拒绝；显式删除整个父子树时可一并清理。

设备协作请求使用设备密钥，并携带 `X-Agentuse-Conversation`、`X-Agentuse-Agent`、`X-Agentuse-Session`、`X-Agentuse-Run`。Server 校验已上报的真实执行来源；协作根 Agent 只可管理自己的直接子对话，子 Agent 只能读自身，不得主动给父会话发消息。文件读取额外允许显式访问直接相关的父/子文件树。命令自动绑定这些来源，AI 不需手填身份或凭据。

## Client 共享历史补齐

`GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages/{message_id}/agents/{agent_id}/context?session_id=LOCAL_SESSION_ID` 用在 Client 选定实际本地 session、准备向 harnessctl send 本次输入之前。该接口使用设备密钥，目标消息/Agent 必须已经投递给本设备；请求携带 Client 的本地 session_id，不能借用其他会话或 Agent 版本的 session。

返回 `{"complete_messages": [...]}`，作为本次输入的历史背景：

- 已有 session：从该设备、Agent 固定版本、session 最后一条已受理输入之后，补到本次消息之前。
- 新 session：补齐本次消息之前的共享历史。
- 排除本次消息，以及由同一设备/session 生成的最终回复；其他 Agent 的消息仍可补入。

例如：A 已收到 M1，B 随后回复 M2，再给 A 发 M3。Client 处理 M3 前查询此接口，把 A 尚未看过的 M2 排成可读背景，与本次 M3 一起送入模型。它直接使用既有 accepted 关联确定边界，查询本身不推进边界、不创建 run；无需 AI 轮询消息，也不增加历史游标或 WebSocket 消息类型。

响应保留作者、正文、收件人和附件路径等结构化信息，Client 负责排版。`child_conversation` 历史通知保留来源与轮次，供协调者执行 `context conversation read CHILD_ID --round N`；这里不复制子会话的完整结果或文件内容。

## 字段

创建结果使用 `conversation`，读取详情同样使用 `conversation`：

```json
{
  "conversation": { "id": "conversation-uuid", "status": "idle" },
  "messages": [],
  "runs": [],
  "run_inputs": [],
  "questions": [],
  "events": [],
  "rounds": []
}
```

Message、Attachment、Run、Question 和 ConversationEvent 用 `conversation_id` 表示 Server 对话归属。`session_id` 只有一个，由 Client 生成；Run 和 ConversationEvent 记录这个相同的值以关联本地执行，Client 上下文和 WebSocket 也使用同名字段。Server 不生成自己的 session，也不提供 `client_session_id` 别名。

Message 的 author_role 为 user/agent/child_conversation。content 是正文字符串；用户填 author_user_id，Agent 填 author_agent_id 和固定 author_agent_version_id，子会话通知填 author_conversation_id 和 author_round_seq。author_name 由用户、Agent 固定版本或子会话标题关联读取；消息不包含执行结果包装或 run_id。child_conversation 作者及轮次均由 Server 生成，发送接口不接受伪造。

发送消息可用 reply_to_message_id 回复同一 conversation 中的消息。消息通过 `to_agent_ids`、`to_user_ids` 指定收件人，`attachment_ids` 指定本条消息的文件。只有 Agent 收件人触发执行；实际 run UUID 由 Client 的 accepted 事件返回。附件操作见 [对话文件](conversation-files.md)。

网页输入框中输入 `@`，可以按名字或 ID 搜索会话成员和可用智能体。点击候选项，或用上下键移动后按回车或 Tab 确认。可连续选择多个收件人，最多选择 8 个智能体。选中的成员写入 `to_user_ids`，智能体写入 `to_agent_ids`。删除正文中的提及会同时移除对应的收件人。只提及成员不会启动执行。

继续对话时，输入框预填当前用户上次发送文字消息时提及的智能体。若在子会话中还没发过文字消息，则预填委派的智能体。直接输入正文即可继续追问，第一步输入 `@` 可改选收件人，清空预填内容后可以只记一条消息。发送失败会保留草稿和收件人。

这是输入框的默认选择：发送时仍显式提交 `to_agent_ids`。API 省略收件人仍按空数组处理，不由 Server 隐式继承。

## SDK

| 操作 | Go | Node.js | Python |
|---|---|---|---|
| 列表 | `ListConversations` | `listConversations` | `list_conversations` |
| 创建 | `CreateConversation` | `createConversation` | `create_conversation` |
| 详情 | `GetConversation` | `getConversation` | `get_conversation` |
| 删除 | `DeleteConversation` | `deleteConversation` | `delete_conversation` |
| 完成 | `ResolveConversation` | `resolveConversation` | `resolve_conversation` |
| 重开 | `ReopenConversation` | `reopenConversation` | `reopen_conversation` |
| 等待 | `WaitConversation` | `waitConversation` | `wait_conversation` |
| 直接子对话 | `ListChildren` | `listChildren` | `list_children` |
| 指定轮次 | `GetConversationRound` | `getConversationRound` | `get_conversation_round` |
| 删除子树 | `DeleteConversationTree` | `deleteConversationTree` | `delete_conversation_tree` |

Go 类型为 `Conversation`、`ConversationRound`、`ConversationDetail`、`ConversationEvent`、`CreateConversationRequest` 和 `CreateConversationResponse`，创建和详情通过 `.Conversation` 读取对话。Node/Python JSON 使用 `.conversation` / `["conversation"]`。旧方法、类型和响应字段不保留别名。

## 存储与更新

数据库基线 `0001_resource_inbox` 使用 `conversations` 表。消息、投递、run、事件、请求和控制记录使用 `conversation_id`。原生执行归属继续使用 `session_id`。会话文件通过 `file_use` 的作用域关联会话，见[文件服务](../platform/fileService/readme.md)。

创建对话省略 prompt 即创建空对话。创建或发消息包含 Agent 收件人时，成功结果额外含 `round`，可保留 `round.seq` 用于固定读取/等待。mode 只接受 single/collaborative；不接受 input、defer_start 或旧消息字段；向原生 harness 投递的输入格式由 Client 负责。

首次切换到此基线时使用空库，后续结构升级由 gormigrate 管理，见[数据库配置与升级](database.md)。附件总量配置使用 `--attachment-conversation-max-bytes` / `AGENTUSE_ATTACHMENT_CONVERSATION_MAX_BYTES`。设计约束见 [Server conversation 设计](../../designs/v3/server-conversation.md)。


## 执行与受理输入

消息保存后即存在；实际 run 和 run_inputs 只在 Client 上报 accepted 后产生，因此发送消息的响应中这两个数组均为空。run_inputs 每项只有 run_id、input_id、message_id、created_at，表示一条消息实际进入了哪个 run，不包含投递状态或执行终态。同一条消息可发给多个 Agent；补充消息也可以进入已有 run。

网页每个 run 只有一个明确的详情入口。打开 Run 后集中查看已受理输入，展开原消息和附件；输入关联不会在每条消息下面重复显示状态标签。读取单个 run 返回 run、inputs 和 events。

对话中的「推理过程」在运行中默认展开，执行结束后自动折叠。点击状态或执行用时可随时切换。页面使用 `GET /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/runs/{run_id}/events?view=process`，按顺序展示 `thinking.process` 和 `pretty.trace`。连续的思考片段合并为一个区块，同类连续操作合为可展开的一组。运行中自动加载后续页，并按 `message_id` 显示最新的 `message` 快照作为进度更新，结束后隐藏这些预览。适配器将 `message` 的最终快照汇总到 `result.output`，由会话显示成回复正文。 [harnessctl 事件契约](../../harnessctl/EVENT.md)

切换到「原始日志」可按页查看全部事件，包括类型、topic、状态和时间。标题优先使用 `data.title`、`title`、`message`、`text` 等已有字段，展开单条记录可查看 JSON。

Run 的摘要行直接显示执行器、模型和四项 token 用量，点击后查看完整计量、输入和事件。`model` 表示 harnessctl `result.model` 回报的实际执行模型。用户未指定模型时，也会记录 harness 实际使用并回报的默认模型；配置中的别名不会覆盖原生结果。尚未取得结果或未回报模型时为 `null`，页面显示“未知”。失败和取消同样保留已确认的模型。

Run 的 `usage` 直接来自本次 `result.usage`，没有回报时为 `null`；对象中每个未回报的计数也为 `null`。页面摘要显示 `—`，详情显示“未回报”；原生明确回报的 `0` 显示为 `0`。

| 字段 | 含义 |
|---|---|
| `input_tokens` | 总输入 token，已包含缓存部分 |
| `output_tokens` | 输出 token |
| `cache_read_tokens` | 读取缓存的输入 token |
| `cache_write_tokens` | 写入缓存的输入 token |

四项是本次 run 的原生计量，不按受理消息数累加，也不混入其他 run 或子会话的用量。缓存读写是输入的细分，不能再额外加到输入数上；不从原始日志推测未回报的数据。原始 `result` 和事件保留完整内容。

初始化失败或明确拒绝不会生成 run；错误位于消息的 agent_errors，以 agent_id 为键，每项包含 error 和可选的 uncertain。uncertain=true 表示受理结果尚待确认，不等于失败或完成。等待消息完成必须检查全部 Agent 目标的受理关联和对应 run 的终态，不能因为 runs 为空就提前返回。

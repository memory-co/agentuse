# AgentUse SDK

三套 SDK 用于网站后端。客户端提供会话等待、上传下载等快捷方法，也可以通过 `api` 调用从 [Server OpenAPI](../server/internal/controller/openapi.go) 生成的 HTTP 接口。

| 语言 | 完整 API 入口 | 类型与方法 |
|---|---|---|
| [Python ≥ 3.8](python/README.md) | `client.api()` | [agentuse.api](python/agentuse/api.py) |
| [Node.js ≥ 18 / TypeScript](nodejs/README.md) | `client.api()` | [generated.d.ts](nodejs/generated.d.ts) |
| [Go ≥ 1.25](golang/README.md) | `client.API("")` | [api](golang/api/generated.go) |

三套 SDK 都只用语言自带的运行库。无需在业务项目中安装代码生成工具。

## 身份和空间

- 默认以令牌持有人的身份访问 `default` 空间。Python 和 Node.js 在构造客户端时设置 `namespace`，Go 用 `WithNamespace`。
- 管理员可在支持代用户调用的接口上使用 `client.api(user_id)`、`client.api(userId)` 或 `client.API(userID)`。SDK 发送 `X-Agentuse-User`，目标用户必须已经存在并加入该空间。请先创建或邀请成员，再保存网站账号与 AgentUse 用户 ID 的对应关系。
- 个人视图、设备执行器范围和端口等操作请使用操作者本人的令牌。管理员令牌和注册命令只应交给有权使用它们的人。
- 每个生成方法对应一个 OpenAPI `operationId`。SDK 按空间选择资源路径并请求 DTO 表示。工作区别名合并到同一个方法，WebSocket 握手和已停用的设备注册接口不在 HTTP SDK 中。

## 常用接口

| 功能 | Python | Node.js | Go |
|---|---|---|---|
| 收件箱 | `list_inbox` | `listInbox` | `ListInbox` |
| 未读子会话 | `list_unread_children` | `listUnreadChildren` | `ListUnreadChildren` |
| 确认已读 | `mark_inbox_read` | `markInboxRead` | `MarkInboxRead` |
| 条目 | `list_issues` | `listIssues` | `ListIssues` |
| 更新视图条件 | `update_view_filters` | `updateViewFilters` | `UpdateViewFilters` |
| 页面 | `list_pages` | `listPages` | `ListPages` |
| 设备端口 | `list_device_ports` | `listDevicePorts` | `ListDevicePorts` |
| 查看智能体授权 | `get_agent_access` | `getAgentAccess` | `GetAgentAccess` |
| 附件预览能力 | `preview_attachment` | `previewAttachment` | `PreviewAttachment` |
| 资产 ZIP 目录 | `preview_asset_zip` | `previewAssetZip` | `PreviewAssetZIP` |

路径、查询和 `Range` 请求头作为方法参数传入。JSON 请求放在 `body`，表单上传用 `file`。文本预览按字节传 `offset` 和 `limit`，ZIP 按 `dir` 和 `cursor` 取目录，PDF 必须指定单个字节范围。下载、PDF 和页面导出返回流，调用方负责读取并释放。

## 更新与验证

在仓库根目录执行以下命令。业务代码直接使用仓库中的生成结果。

| 命令 | 用途 |
|---|---|
| `make sdk-generate` | 从实际注册的 Server 路由生成各语言类型、方法和契约摘要，同步包版本 |
| `make sdk-check` | 在内存中重新生成并逐文件比较，发现差异时返回非零退出码 |
| `make sdk-test` | 先检查生成结果，再运行 Go 测试并启动临时 Server，验证三种客户端和空间隔离 |
| `make sdk-types` | 严格编译 TypeScript 接入示例，需先在 `server/frontend` 执行 `npm ci` |

[生成器](codegen/generate.py) 调用 `go run ./server/cmd/agentuse-openapi`。`openapi.sha256` 记录路径和模型的摘要，用于捕获类型系统不能表达的约束变化。修改 Server 契约后，运行生成命令并一起提交结果。

SDK 目标版本取自 [Chart.yaml](../deploy/helm/agentuse/Chart.yaml) 的 `appVersion`。准备新版本时同步更新该值并重新生成。Go 使用仓库版本标签，Python 和 Node.js 使用不带 `v` 的版本号。发布工作流核对标签和生成结果，包发布仍由维护者单独执行。

## 快捷方法

| 网站上的功能 | 方法(Python / Node / Go) |
|---|---|
| 「连接我的电脑」 | `create_device` / `createDevice` / `CreateDevice`,把返回的 `setup_command` 给用户复制 |
| 看电脑在不在线 | `list_devices` / `listDevices` / `ListDevices` |
| 查看可供智能体选择的执行器 | `list_runtime_devices` / `listRuntimeDevices` / `ListRuntimeDevices` |
| 登记人设置执行器范围（`private` 或 `namespace`） | `set_device_harness_scope` / `setDeviceHarnessScope` / `SetDeviceHarnessScope` |
| 建一个 agent(起名字，绑定运行时：某台电脑上的某个 harness,以后可以切换) | `create_agent` / `createAgent` / `CreateAgent`;修改配置用 `publish_agent_version` / `publishAgentVersion` / `PublishAgentVersion`，提交完整配置与 `base_version_id` |
| 用某个 agent 发起一次任务 | `create_conversation` / `createConversation` / `CreateConversation` |
| 接着回复 | `send_message` / `sendMessage` / `SendMessage`；由原生适配器决定插话或排队 |
| 看进度和结果 | `get_conversation` / `getConversation` / `GetConversation`,或 `wait_conversation` 轮询到 `idle` |

更改执行器使用范围时，请使用设备登记人本人的令牌，省略代用户身份。管理员不能代为公开其他成员的执行器。

非 2xx 响应统一抛(Go 里返回)一个带 `status` 和服务端 `error` 说明的错误。

## 会话附件

设计见 [conversation 文件](../designs/v3/conversation-files.md)，HTTP 约定见 [attachments](../docs/server/conversations.md)。三种 SDK 同步增加 `Attachment` 类型和以下方法，仍按第一个用户参数发送 `X-Agentuse-User`：

| 操作 | Python / Node / Go |
|---|---|
| 上传一个文件流、指定文件名 | `upload_attachment` / `uploadAttachment` / `UploadAttachment` |
| 分页列出 conversation 附件，接收 limit/cursor | `list_attachments` / `listAttachments` / `ListAttachments` |
| 取附件元数据 | `get_attachment` / `getAttachment` / `GetAttachment` |
| 下载附件，返回可关闭的响应流 | `download_attachment` / `downloadAttachment` / `DownloadAttachment` |
| 删除附件 | `delete_attachment` / `deleteAttachment` / `DeleteAttachment` |

以上方法均显式传 conversation_id；get/download/delete 再传 attachment_id。列表返回 `{attachments, next_cursor}`，upload/get 返回 Attachment，delete 不返回内容。Go upload 接收 `io.Reader` 和 filename、download 返回 `io.ReadCloser`（另带响应头）；Python 接收二进制文件对象、返回可关闭的二进制响应；Node 接收文件流、返回含 headers 的流响应，调用方负责消费或关闭。传输取消与错误处理沿用各 SDK 约定。upload 必须流式生成 multipart，不能先缓冲整个文件或转 base64；download 不自动落盘。

创建请求省略 prompt 即创建空 conversation，返回中的 message 可缺省；调用者先上传输入附件，再发送消息选择 attachment_ids。创建时 mode 为 single（默认）或 collaborative；不提供 defer_start 或原生 input 包装字段。

## 多 agent 共享 conversation

所有 conversation 使用同一个共享消息模型，仅在创建时通过 `mode` 选择普通模式或协作模式。发送消息用 to_agent_ids 和 to_user_ids 指定 Agent 与用户收件人，返回 message、runs、run_inputs；保存消息时不创建执行或输入，实际 run 和 run_inputs 由 client accepted 决定。只有 Agent 收件人会触发执行；用户必须已有会话读取权限。两组省略时均返回 []，只保存笔记，不默认调用上次 agent。

三个 SDK 增加 get/cancel/wait run、wait message runs、reply run request 方法。等待一条消息完成需要逐一检查目标 Agent 的 run_inputs 和对应 run 终态，或消息 agent_errors 中的明确拒绝；accepted 前没有 run_inputs，不能只等最初返回的新 runs 或把空数组当完成。WaitConversation 对新模式默认等全部执行结束；returnOnWaiting / return_on_waiting / Go WaitOptions 可选择在提问时返回。

Agent 和资产独立发布。通过 Go 的 `PublishAsset`、Node.js 的 `publishAsset` 或 Python 的 `publish_asset` 上传文件、技能 ZIP、数据库或代码库配置。在 Agent 配置中用 `"assets":[{"asset_id":"替换为资产ID","asset_version":1}]` 固定版本。资产发布新版本后，已绑定的 Agent 保持原版本。[智能体服务](../docs/platform/agentService/readme.md) · [资产服务](../docs/platform/assetService/readme.md)

Message 使用 author_role=user/agent/child_conversation 和纯字符串 content。用户与 Agent 分别填写 author_user_id / author_agent_id；子会话通知填写 author_conversation_id / author_round_seq，不带 Agent 作者。reply_to_message_id 引用同一 conversation 的消息，执行结果在 Run 中。session_id 只由 Client 生成，Server 记录同一个值；不存在 client_session_id。

协作根 Agent 使用 context conversation 创建 single 子对话。每个子会话整轮结束后，Server 自动向创建者 parent_agent_id 发送 child_conversation 通知，包含 author_conversation_id 与 author_round_seq；各 Agent 结果保留在子对话。SDK 提供 ListChildren/listChildren/list_children、GetConversationRound/getConversationRound/get_conversation_round 和显式删除子树方法。创建/发送 Agent 输入会返回 round；详情含 rounds。设备工具使用实际执行 Source/source，不增加工作令牌。详见 [Conversation](../docs/server/conversations.md#模式与嵌套)。

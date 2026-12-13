## runService · 执行服务

当用户在会话里给 Agent 发一条消息时，输入可能正在排队，也可能被正在工作的 Agent 接着处理。**Run 记录 Harness 已经受理的实际执行。** 网页据此展示进展、等待回答的提问和最终结果。会话服务负责对话历史和轮次。[conversationService · 会话服务](../conversationService/readme.md)

### 1. 从派发到回复

[![M1 分别进入 coder 的 R1 和 reviewer 的 R2，补充消息 M2 也被 coder 受理到 R1。run_inputs 连接消息与实际执行。](./execution.svg)](./execution.svg)

1. **派发。** 消息固定每个目标的 Agent 版本、设备和 Harness。Server 按目标设备及其连接容量选择可投递的输入。Harness 受理之前，消息保留派发记录。
2. **受理。** Client 上报 `accepted` 时带回实际的 `run_id` 和 `input_id`，Server 写入 `runs` 和 `run_inputs`。如图，一条 M1 可进入不同 Agent 的 R1、R2，R1 也可以继续受理 M2。适配器的受理结果决定补充输入进入哪个 Run。
3. **交互与完成。** Client 在原生 `session_id` 下上报执行事件。用户可以回答原生提问或请求取消，执行终态以 Client 的 `result` 为准。需要生成最终回复时，runService 保存结果，conversationService 写入回复，两者在同一事务提交。`runs.result_message_id` 指向回复，回复的 `reply_to_message_id` 指向首条输入。

普通提问可以随 `result.deferred_questions` 结束当前 Run。会话保持待决策，回答后在同一原生会话里启动新 Run，审批始终使用原生回复。详见[决策服务](../decisionService/readme.md)。

同一设备和原生 session 下，事件按 `event_seq` 去重。断线重连时沿用原输入标识，并根据已保存的收据恢复。一次会话轮次可以包含多个 Run。[设备连接与运行容量](../deviceService/readme.md) · [本机命令和事件协议](../harnessctl/readme.md)

### 2. 数据库表

| 表 | 主键与关键关联 | 职责 |
| --- | --- | --- |
| [`runs`](../../../server/internal/database/models/runs.go) | `id` 即 `run_id`，关联 `conversation_id`、`first_message_id` 和可空的 `result_message_id` | 原生 session、执行身份、状态和结果 |
| [`run_inputs`](../../../server/internal/database/models/run_inputs.go) | `(run_id, input_id)`，`message_id` 指向原消息 | 已受理的 Message 与 Run 关联 |
| [`run_file_outputs`](../../../server/internal/database/models/run_file_outputs.go) | `file_use_id`，关联 `workspace_id`、`run_id` | 固定每个 Run 产出的文件版本 |
| [`run_events`](../../../server/internal/database/models/run_events.go) | `id`，`(device_id, session_id, event_seq)` 唯一 | 运行中、待归档和未绑定 Run 的事件及原始载荷 |
| [`decisions`](../../../server/internal/database/models/decisions.go) | `request_id`，关联 `run_id` | [决策服务](../decisionService/readme.md) 管理审批、提问及用户回答 |
| [`run_controls`](../../../server/internal/database/models/run_controls.go) | `seq`，关联 `run_id` | 发给 Client 的回答、取消等控制记录 |

Client 将产物发布到会话文件树。Server 在同一事务中记录 Run 与固定文件版本的关系。按 Run 查询产物和归档到回复里的附件都使用这个关系。后来写入同一路径时，新内容有自己的版本 ID。[文件服务](../fileService/readme.md)

#### Run 事件归档

Run 进入 `completed`、`failed` 或 `cancelled` 后，Server 在事务提交后唤醒[后台归档任务](../../../server/internal/service/run/archive.go)。启动时和每分钟也会扫描历史终态 Run，补处理重启中断或归档失败的记录。未绑定 Run 的会话日志继续留在 `run_events`。

1. 按原事件 ID 排序，每 128 条独立压缩成一块。每个 Run 在 [fileService](../fileService/readme.md) 的内部作用域 `run_events/<run_id>` 保存一份 `events.zip`。超过 4096 个字符的 JSON 单独存放，事件块保留预览。
2. 上传后回读并校验 SHA-256，确认存储支持范围读取。在同一数据库事务中登记文件引用、写入 `runs.event_archive_id` 和事件序号范围、删除对应的 `run_events` 行。校验失败或删除条数不符时保留原始事件，等待重试。
3. 读取时沿用原有权限、事件 ID 和游标。[归档目录](../../../server/internal/service/run/archive_format.go) 记录各块的 ID 范围、设备事件序号范围及是否包含过程事件。服务按字节范围读取所需块，翻页和过程筛选无需解压全部事件。单条下载返回完整原文。重连时可按设备、会话和序号定位原事件，核对重发内容。

Run 摘要、最终结果、输入和提问仍保存在数据库。删除会话时同步清除归档引用，无引用的文件由文件服务回收。备份与恢复需覆盖数据库和文件存储。

### 3. 接口

已知 Run 资源名时，用 `GET /apis/agentuse.net/v1/namespaces/{namespace}/runs/{name}` 读取摘要。在该路径后追加 `/log` 或 `/events` 可用 GET 读取纯文本输出或事件列表，追加 `/cancel` 或 `/requests/{id}/reply` 可用 POST 取消运行或回答提问。

下表以 `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/runs/{run_id}` 为共同前缀。完整字段、鉴权和错误码见 [Server API](../../server/api.md)。

| 场景 | 方法和后缀 |
| --- | --- |
| 读取 Run、输入和提问 | `GET`，使用 `?view=metadata` 单独读取元数据 |
| 分页读取运行事件 | `GET /events?cursor={cursor}&limit={limit}` |
| 查看单条事件原始 JSON | `GET /events/{event_id}` |
| 请求取消 | `POST /cancel` |
| 回答原生提问 | `POST /requests/{request_id}/reply` |

会话页面先展示 Run 摘要。打开 Run 详情时读取元数据，事件页按游标加载，单条原始 JSON 按需获取。Client 的执行上报与控制使用 `/api/client/ws`。[Client 执行上下文](../../client/context.md) · [历史设计 · 执行服务](../../../designs/v3/server-run.md)

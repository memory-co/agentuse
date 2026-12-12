## runService · 执行服务

当用户在会话里给 Agent 发一条消息时，输入可能正在排队，也可能被正在工作的 Agent 接着处理。**Run 记录 Harness 已经受理的实际执行。** 网页据此展示进展、等待回答的提问和最终结果。会话服务负责对话历史和轮次。[conversationService · 会话服务](../conversationService/readme.md)

### 1. 从派发到回复

[![M1 分别进入 coder 的 R1 和 reviewer 的 R2，补充消息 M2 也被 coder 受理到 R1。run_inputs 连接消息与实际执行。](./execution.svg)](./execution.svg)

1. **派发。** 消息固定每个目标的 Agent 版本、设备和 Harness。Server 按目标设备及其连接容量选择可投递的输入。Harness 受理之前，消息保留派发记录。
2. **受理。** Client 上报 `accepted` 时带回实际的 `run_id` 和 `input_id`，Server 写入 `runs` 和 `run_inputs`。如图，一条 M1 可进入不同 Agent 的 R1、R2，R1 也可以继续受理 M2。适配器的受理结果决定补充输入进入哪个 Run。
3. **交互与完成。** Client 在原生 `session_id` 下上报执行事件。用户可以回答原生提问或请求取消，执行终态以 Client 的 `result` 为准。需要生成最终回复时，runService 保存结果，conversationService 写入回复，两者在同一事务提交。`runs.result_message_id` 指向回复，回复的 `reply_to_message_id` 指向首条输入。

同一设备和原生 session 下，事件按 `event_seq` 去重。断线重连时沿用原输入标识，并根据已保存的收据恢复。一次会话轮次可以包含多个 Run。[设备连接与运行容量](../deviceService/readme.md) · [本机命令和事件协议](../harnessctl/readme.md)

### 2. 数据库表

| 表 | 主键与关键关联 | 职责 |
| --- | --- | --- |
| [`runs`](../../../server/internal/database/models/runs.go) | `id` 即 `run_id`，关联 `conversation_id`、`first_message_id` 和可空的 `result_message_id` | 原生 session、执行身份、状态和结果 |
| [`run_inputs`](../../../server/internal/database/models/run_inputs.go) | `(run_id, input_id)`，`message_id` 指向原消息 | 已受理的 Message 与 Run 关联 |
| [`run_file_outputs`](../../../server/internal/database/models/run_file_outputs.go) | `file_use_id`，关联 `workspace_id`、`run_id` | 固定每个 Run 产出的文件版本 |
| [`run_events`](../../../server/internal/database/models/run_events.go) | `id`，`(device_id, session_id, event_seq)` 唯一 | 已上报的公共事件和原始载荷 |
| [`run_requests`](../../../server/internal/database/models/run_requests.go) | `request_id`，关联 `run_id` | 执行器的审批、提问及用户回答 |
| [`run_controls`](../../../server/internal/database/models/run_controls.go) | `seq`，关联 `run_id` | 发给 Client 的回答、取消等控制记录 |

Client 将产物发布到会话文件树。Server 在同一事务中记录 Run 与固定文件版本的关系。按 Run 查询产物和归档到回复里的附件都使用这个关系。后来写入同一路径时，新内容有自己的版本 ID。[文件服务](../fileService/readme.md)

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

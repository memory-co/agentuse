## harnessctl · 执行器协议

> [统一部署设计](../agentuse/readme.md)把执行命令放在 `agentuse harness` 下。Server 本机派发和 Client 收到的任务调用相同适配器。AgentUse 运行时提供 `agentuse harness context`，绑定当前 Run 和授权路径。原生 CLI 适配器只处理执行协议，无需理解 Item、Page 和端口权限。结束的 Run 可查看历史状态，不能凭 Run ID 继续写入。下文描述当前协议。

**harnessctl 是 Client 调用本机 Harness 的统一接口。** Codex、Claude Code、Antigravity CLI 和 Pi 各有独立分发的适配器。Client 使用同一套命令和事件，适配器负责各原生 CLI 的启动、补充输入、排队和上下文恢复。Server 通过 Client 派发任务并接收执行结果。

Server 统一管理框架包、版本分发和回退的方案见[执行框架服务](../harnessService/readme.md)。

Server 支持跨 Run 提问时，Client 设置 `HARNESSCTL_DEFER_QUESTIONS=1`。适配器把普通提问作为 `result.deferred_questions` 交给[决策服务](../decisionService/readme.md)，结束当前执行。等待期间不需要保持设备在线。用户回答后，Client 使用原有事件地址执行 `send` 并恢复原生上下文。权限审批始终使用当前进程的 `reply`。

### 会话地址与配置

规范化后的绝对 `events.jsonl` 路径标识一个本机执行会话。先用 `init` 绑定工作目录和模型，并保存显式提供的指令与技能快照。首次 `send` 才启动原生会话。后续输入沿用这个事件地址，配置变更时使用新地址。同一会话恢复时继续使用原地址及其配套的私有状态。

### 命令与执行事实

`harnessctl/3` 提供 `init`、`send`、`status`、`reply` 和 `cancel`。声明 `models` 的适配器可在 `init` 前查询当前账号和工作目录下的可选模型，返回的 ID 可直接用于 `init --model`。Client 通过追加写入的 JSONL 读取执行事实。`accepted` 记录适配器确认的 `input_id` 和 `run_id`，同一 Run 可以受理多条输入。`message` 保存完整正文，`request` 记录审批和提问的状态，`result` 记录终态及覆盖的输入。前四类事件可靠落盘，`log` 是可丢弃的进度和诊断信息。一次发送的终态以 `result` 为准。

对话里的推理过程在运行中默认展开，执行结束后自动折叠，点击执行用时可以回看。过程按顺序显示 `thinking.process` 的公开思考摘要和 `pretty.trace` 的操作明细。运行中还会穿插显示最新的 `message` 快照作为进度更新，结束后隐藏这些预览。适配器把本轮 `message` 的最终快照汇总到 `result.output`，由会话统一显示回复正文。各条快照可以在原始日志中查看。 [事件契约](../../../harnessctl/EVENT.md)

### 和 ACP 的区别

[Agent Client Protocol（ACP）](https://agentclientprotocol.com/protocol/overview) 面向编辑器等交互客户端与 Agent 的互通，通过持续连接交换 JSON-RPC 消息，常用 stdio。AgentUse 的 Client 通过 `harnessctl/3` 驱动不同本机执行器，并在命令返回后继续从事件文件读取执行进展。

| 设计问题 | ACP | harnessctl/3 |
| --- | --- | --- |
| 怎么知道双方支持什么 | 连接时通过 `initialize` 协商协议版本和能力，例如 Agent 是否支持加载历史会话。 | 独立适配器用 `manifest.json` 声明协议版本、命令、平台和依赖。Client 检查本机能否运行该适配器。 |
| 怎么定位会话 | `session/new` 返回由 Agent 分配的 `sessionId`。支持 `loadSession` 的 Agent 可通过 `session/load` 重放历史。 | 公开地址是规范化后的绝对 `events.jsonl` 路径。工作目录、模型选择、指令和技能快照在 `init` 时绑定。原生会话 ID 由适配器存到私有状态。 |
| 怎么确认输入受理和完成 | `session/prompt` 表示一次交互。Agent 在处理时推送更新，结束后通过该请求的响应返回 `stopReason`。 | `send` 在 `accepted` 落盘后返回。补充输入进入当前 Run 还是后续 Run，由适配器按原生行为决定。`result` 列出其覆盖的输入。 |
| 事后怎么读取事件 | `session/update` 实时传递正文片段、工具进展和状态。重放取决于 Agent 支持的能力。ACP 定义连接上的交换格式，持久化由实现负责。 | 进程重启后仍可从追加写入的 JSONL 按完整行读取。关键事件保存输入、完整正文、请求状态和结果，诊断日志可丢弃。 |
| 怎么处理审批和取消 | Agent 可以在同一连接上发起 `session/request_permission`。Client 通过 `session/cancel` 取消当前交互。 | 待答的 `request` 以公开 `request_id` 落盘。调用方通过 `reply` 回答，或用 `cancel` 停止本次工作，适配器负责转换成原生操作。 |

两种协议可以一起用。[Antigravity CLI 适配器](../../../harnessctl/harness/agy/README.md) 对 Client 提供 `harnessctl/3`，内部用 ACP over stdio 调用 `agy`。适配器把 ACP 更新转换成 JSONL 事件，私下保存原生会话 ID 供恢复，并把当前交互期间收到的后续输入排到之后的 Run。其他适配器可以采用自己的原生接口，Client 侧的契约一致。

[ACP 会话建立与恢复](https://agentclientprotocol.com/protocol/session-setup) · [ACP 输入与流式更新](https://agentclientprotocol.com/protocol/prompt-turn)

[完整协议与适配器入口](../../../harnessctl/README.md) · [事件规范](../../../harnessctl/EVENT.md) · [执行服务](../runService/readme.md)

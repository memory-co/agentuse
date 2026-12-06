## harnessctl · 执行器协议

**harnessctl 是 Client 调用本机 Harness 的统一接口。** Codex、Claude Code、Antigravity CLI 和 Pi 各有独立分发的适配器。Client 使用同一套命令和事件，适配器负责各原生 CLI 的启动、补充输入、排队和上下文恢复。Server 通过 Client 派发任务并接收执行结果。

### 会话地址与配置

规范化后的绝对 `events.jsonl` 路径标识一个本机执行会话。先用 `init` 绑定工作目录和模型，并保存显式提供的指令与技能快照。首次 `send` 才启动原生会话。后续输入沿用这个事件地址，配置变更时使用新地址。同一会话恢复时继续使用原地址及其配套的私有状态。

### 命令与执行事实

`harnessctl/3` 提供 `init`、`send`、`status`、`reply` 和 `cancel`。Client 通过追加写入的 JSONL 读取执行事实。`accepted` 记录适配器确认的 `input_id` 和 `run_id`，同一 Run 可以受理多条输入。`message` 保存完整正文，`request` 记录审批和提问的状态，`result` 记录终态及覆盖的输入。前四类事件可靠落盘，`log` 是可丢弃的进度和诊断信息。一次发送的终态以 `result` 为准。

[完整协议与适配器入口](../../../harnessctl/README.md) · [事件规范](../../../harnessctl/EVENT.md) · [执行服务](../runService/readme.md)

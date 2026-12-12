## decisionService · 决策服务

当执行中的智能体需要用户选择、补充信息或批准操作时，运行框架通过 [harnessctl](../../../harnessctl/README.md) 发出结构化 `request`。[决策服务](../../../server/internal/service/decision/service.go) 保存问题、选项、回答人、结果与确认时间。用户在会话中处理，打开页面不会清掉待决策提醒。

### 一次原生请求对应一条决策

Claude Code 的 [AskUserQuestion 适配器](../../../harnessctl/harness/claudecode/lib/claudecode.py) 将一次提问中的多道题放入同一组 `questions`。例如，用户可以在一张卡片里选择开发语言和要执行的测试。

```json
{
  "type": "request", "state": "pending", "kind": "question",
  "run_id": "550e8400-e29b-41d4-a716-446655440000", "request_id": "req-42",
  "message": "选择构建方案",
  "questions": [
    {"id": "language", "text": "使用哪门语言？", "multiple": false, "options": [{"label": "Go"}, {"label": "Python"}]},
    {"id": "tests", "text": "执行哪些测试？", "multiple": true, "options": [{"label": "单元测试"}, {"label": "集成测试"}]}
  ]
}
```

用户一次提交整组答案。键必须和原始题目 ID 一一对应。单选只接受一个值，多选可提交多个值，支持填入自定义文本。漏答、空值、额外的题号和单选多答都会在下发前被拒绝。

```json
{"answer":{"language":"Go","tests":["单元测试","集成测试"]}}
```

权限审批使用 `kind=permission`，答案为 `{"answer":"allow"}` 或 `{"answer":"deny"}`。拒绝也是一次有效决策。一个 Run 可以同时发出多个不同的 `request_id`，每个请求独立处理。

Client 的[执行提示词](../../../client/internal/service/run/context.go)引导模型优先使用原生交互工具，将相关问题放在同一请求里。没有额外的创建决策命令。仅以普通文本发出的问句不会生成决策或强制未读提醒。

### 状态和投递

| 事件 | 决策状态 | 收件箱 |
| --- | --- | --- |
| 首次收到 `request.pending` | `pending` | 向顶层会话的有效成员各投递一条 |
| 所有者或管理员提交整组回答 | `submitting` | 仍未读 |
| 设备离线、回执不确定或仅确认控制命令送达 | 保持原状态 | 仍未读 |
| Client 明确拒绝投递 | `pending`，允许修正后重试 | 保留同一条 |
| 原生适配器上报 `request.replied` | `replied`，记录回答与确认时间 | 为所有收件人清除这条提醒 |
| 请求过期，或 Run 已结束且仍有未确认请求 | `expired`，Run 取消时尚未关闭的请求为 `cancelled` | 撤销失效提醒，保留历史 |

[runService](../runService/readme.md) 校验设备、会话和 Run 的归属。决策创建与通知投递在同一事务中完成。提交时在同一写事务中占用待答请求并写入 `run_controls`，多人同时提交只会成功一次。Client 使用 `harnessctl reply` 投递，Server 以原生回复事件为准。只有该 Run 的所有待答请求都已关闭，才会退出等待状态。

### 数据和收件箱

- [`decisions`](../../../server/internal/database/models/decisions.go) 使用 `request_id` 作为主键。`root_id` 指向顶层会话，`conversation_id` 指向实际发起会话，另存工作区、智能体、Run、设备和原生会话标识。`payload` 保存问题和选项，`answer`、`answered_by` 和 `answered_at` 记录回答信息。Run 事件归档后仍可查看，删除会话时一起清理。
- [inboxService](../inboxService/readme.md) 使用 `resource_type=conversation`、`resource_id=root_id`、`source_type=decision`、`source_id=request_id`、`event_type=decision`。`decision_count` 是 `unread_count` 的子集。一组多题只计一次。普通已读操作跳过决策。成员退出会话时清理该成员的提醒。
- 在父会话里可以查看并回答子会话的待决策请求。回复始终投递到原会话的 Run。普通成员可以查看，会话所有者和管理员可以提交。

### 接口

以下路径相对于 `/apis/agentuse.net/v1/namespaces/{namespace}`，使用 AgentUse DTO。

| 操作 | 路径 |
| --- | --- |
| 查询收件箱及待决策数量 | `GET /conversations/inbox` |
| 查看当前会话和直接子会话的待决策卡片 | `GET /conversations/{id}?view=summary` 的 `pending_decisions`，没有待办时省略 |
| 查看某次 Run 的决策历史 | `GET /conversations/{id}/runs/{run_id}?view=metadata` 的 `questions` |
| 提交回答 | `POST /conversations/{id}/runs/{run_id}/requests/{request_id}/reply`，使用实际发起会话 ID。`202` 表示已入队 |

[迁移 0003](../../../server/internal/database/0003_decisions.go) 将 `0001_resource_inbox` 基线中的 `run_requests` 原表升级为 `decisions`，为未结束的请求补发提醒。旧记录缺失回答人时留空。

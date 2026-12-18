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

Client 的[执行提示词](../../../client/internal/service/run/context.go)要求模型在原生交互工具可用时使用它，将相关问题放在同一请求里。没有额外的创建决策命令。仅以普通文本发出的问句不会生成决策或强制未读提醒。

### 普通提问可以跨 Run 等待

1. Server 在派发时声明 `defer_questions=true`，Client 为适配器设置 `HARNESSCTL_DEFER_QUESTIONS=1`。支持恢复的适配器收到普通提问后中断当前原生轮次，将完整问题批次放进 `result.deferred_questions`。这个 Run 以 `completed` 结束，释放执行名额，空闲的原生进程退出。
2. Server 在同一事务里保存终态、[待决策问题](../../../server/internal/service/decision/continuations.go)和提醒。会话仍为 `waiting`，不写空回复，不提前结束子会话轮次或向父会话汇报。问题没有倒计时，Run 事件归档、Server 重启或设备离线都不会删除问题。
3. 用户在原会话或父会话提交整组答案。Server 以原会话中的用户消息保存问题和答案，固定到原智能体，写入 `resume_message_id`，把决策标为 `replied` 并清除提醒。以上操作一起提交，重复提交只接受一次。取消等待会撤销该 Run 仍未回答的问题，保留历史。
4. 设备可用后，Client 在原会话地址执行新的 `send`。以 Claude Code 为例，新的进程通过 `--resume` 恢复历史，收到问题和用户答案后继续。新 Run 使用新的执行凭据，原 Run 的权限不会延续。设备上报 `accepted` 后才写 `resume_run_id`。条目评论和父会话据此追踪后续结果。

部署时一起更新 Server 和 Client。已固定旧版适配器的会话继续使用原生回复。等待期间需保留设备上的原会话和 CLI 历史，手工清除或磁盘回收导致原会话不可用时，续跑会报告投递失败。用户答案仍保留在会话中。

### 原生审批和实时回答

权限请求必须回到仍在等待的原生进程。独立使用 harnessctl、未启用跨 Run 的适配器，以及已有待处理原生审批的轮次，也沿用以下路径。Client 对这类实时请求保留 30 分钟等待上限。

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
- 在父会话里可以查看并回答子会话的待决策请求。续跑消息始终发送到实际发起问题的会话。普通成员可以查看，会话所有者和管理员可以提交。

### 接口

以下路径相对于 `/apis/agentuse.net/v1/namespaces/{namespace}`，使用 AgentUse DTO。

| 操作 | 路径 |
| --- | --- |
| 查询收件箱及待决策数量 | `GET /conversations/inbox` |
| 查看当前会话和直接子会话的待决策卡片 | `GET /conversations/{id}?view=summary` 的 `pending_decisions`，没有待办时省略 |
| 查看某次 Run 的决策历史 | `GET /conversations/{id}/runs/{run_id}?view=metadata` 的 `questions` |
| 提交回答 | `POST /conversations/{id}/runs/{run_id}/requests/{request_id}/reply`，使用实际发起会话 ID。`202` 表示已入队 |
| 取消等待 | `POST /conversations/{id}/runs/{run_id}/cancel`，已完成的 Run 只撤销该 Run 的待答问题，不改写执行结果 |

[迁移 0004](../../../server/internal/database/migrations.go) 增加 `deferred`、`resume_message_id` 和 `resume_run_id`。原生请求保持原有行为。

[迁移 0003](../../../server/internal/database/0003_decisions.go) 将 `0001_resource_inbox` 基线中的 `run_requests` 原表升级为 `decisions`，为未结束的请求补发提醒。旧记录缺失回答人时留空。

### 我的决策

从头像菜单进入「我的决策」，可以在一个页面处理多个工作区的请求。在详情中点击「查看会话」返回发起请求的会话。打开列表不会清除提醒。

账号接口 `GET /api/me/decisions` 返回 `total` 和 `items`。列表使用从 1 开始的 `page`，每页 20 条。每条记录包含工作区 ID、工作区名称、会话标题和原始 `question`。

- `view=pending` 为默认视图，包含本人拥有的会话和本人担任工作区管理员的会话中仍处于 pending 或 submitting 的请求。提交中的卡片不可重复操作。
- `view=count` 仅统计上述请求，供头像和菜单显示。
- `view=replied` 按回答时间倒序列出本人已回答的请求。
- `view=all` 合并有权处理的待决策和本人已回答的记录。可用 `filters` 按工作区和状态筛选。组内条件同时满足，组间满足任意一组即可。服务端先检查权限，再筛选、计数和分页。

所有视图都只查询当前仍加入的工作区。回答和取消沿用发起工作区的会话接口，由服务端重新校验权限。

决策页使用通用视图接口，类型为 `decision`。左侧只列出本人保存的个人视图。右侧默认列出所有可见决策，可按状态或工作区筛选并保存。点击列表行可查看详情、处理请求或跳转到原会话。自定义视图的 `workspace_id` 存为空字符串，由账号持有，切换工作区后仍可使用。不支持公开分享或代其他用户操作。

例如，以下视图只显示 default 工作区的待决策。配置中的工作区条件只筛选决策记录，不改变视图的归属。

```json
{"kind":"decision","name":"Default 待决策","public":false,"config":{"filters":[[{"field":"workspace_id","value":"default"},{"field":"status","value":"pending"}]]}}
```

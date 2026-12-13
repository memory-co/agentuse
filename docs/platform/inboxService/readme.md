## inboxService · 收件箱服务

[inboxService](../../../server/internal/service/inbox/service.go) 为每个用户保留资源入口和待阅提醒。业务服务决定谁能接收、列表中展示哪个资源、用户打开哪里算已读。目前由[会话服务](../conversationService/readme.md)接入。

### 两张表

| [模型](../../../server/internal/database/models/inbox.go) | 主键 | 用途 |
| --- | --- | --- |
| `inbox` | `workspace_id, user_id, resource_type, resource_id` | 每人每个资源一行。按 `last_activity_at` 排序，`unread_count` 是该行对应的未读明细数。 |
| `inbox_notification` | 上述四列加 `source_type, source_id, event_type` | 每个来源的每类事件保留一行。`latest_seq` 记录最新序号，读完即删。 |

收件人始终是具体用户。两张表直接用前四列关联。资源决定列表入口，来源决定已读范围。两位成员收到同一事件时各有一条明细，互相不影响。

### 父子会话示例

假设用户加入了父会话 A，A 有两个子会话 B、C。列表始终只显示 A。

| 操作 | A 下保留的未读明细 | `unread_count` |
| --- | --- | --- |
| A 收到其他人的消息，B、C 各结束一轮 | A 的消息、B 的结果、C 的结果 | 3 |
| 打开 A | B 的结果、C 的结果 | 2 |
| B 又结束一轮 | B 的最新结果、C 的结果 | 2 |
| 查看 B 的旧轮次 | B 的最新结果、C 的结果 | 2 |
| 打开 B 的最新结果 | C 的结果 | 1 |
| 打开 C 的最新结果 | 无，保留 A 的入口 | 0 |

[会话适配代码](../../../server/internal/service/conversation/inbox.go)将顶层消息映射为 `conversation / A / message`，将子会话 B 的轮次结束映射为 `conversation / B / completed`，使用该轮的 `end_message_seq`。用户直接在 B 中追问也会收到结果提醒。子会话向管理者的自动回报沿用同一提醒。

### 读写规则

- 加入会话和本人发言调用 `Touch`，更新列表位置。新成员从加入后开始接收提醒。
- 生产方在业务状态首次变更时调用 `Deliver`。按用户去重后批量写入，未读明细合并时只保留更大的序号。生产方负责防止已提交的事件再次投递，因为已读明细会被删除。
- 浏览器提交实际看到的序号。`MarkRead` 只删除该用户、资源、来源和事件类型匹配且 `latest_seq` 不大于提交值的行。旧标签页和重复确认都不会误删更新的提醒。
- 投递、删除明细和重算对应资源的 `COUNT(*)` 在调用方的同一写事务内完成。已读不改变活动排序。移除成员或删除资源同时清理相关记录，删除子会话只移除该来源的提醒。
- 列表按用户和资源类型读取 `inbox`，会话服务批量加载本页有权访问的父会话。查询列表无需关联子会话或统计通知。打开父会话后按需查询该用户有未读结果的子会话 ID。

### 待决策提醒

[决策服务](../decisionService/readme.md) 将当前会话及其子会话的请求投递到顶层会话。`source_type` 和 `event_type` 均为 `decision`，`source_id` 为原生 `request_id`。每次请求只计一条，题目数量不影响计数。`decision_count` 已包含在 `unread_count` 中。普通 `MarkRead` 跳过决策。跨 Run 提问在回答和续跑消息一起写入后清除。实时审批在原生回复确认后清除。取消或失效会撤销提醒。

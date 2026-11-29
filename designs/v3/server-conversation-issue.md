# Conversation 的 Issue 视图

> 讨论稿。现有 Conversation、消息和执行协议以 [conversationService 设计](server-conversation.md) 为准。

## 同一个对象，两种视图

Conversation 用来讨论、给 Agent 发消息和查看执行进度。Issue 用来整理同一个问题的背景、进展、结论和证据。一个 Conversation 可以按需启用一个 Issue，两边共用 `conversation_id`、标题、所有者和访问权限。可以从已有会话启用 Issue，也可以从 Issue 入口创建一个带 Issue 视图的会话。

Issue 列表采用单层结构，所有 Issue 平级。会话的父子关系用于协作和回报。子会话如果需要独立跟踪，可以显式启用 Issue，并作为独立条目进入同一个列表。

两个视图可在同一个页面切换。Conversation 视图展示完整消息。Issue 视图展示问题说明、是否关闭和已发表的回复。对话中的新消息进入聊天记录，由用户选择哪些内容值得放到 Issue 里。

## 一条 Issue 回复可以引用多条消息

Issue 回复可以是说明文字、消息引用，或两者都有。引用保存为按用户选择排序的 `message_id` 列表。一个回复可以选择本会话的任意几条消息，消息可以不连续，也可以被不同回复复用。同一回复内的消息 ID 唯一。

例如，一个 Agent 在 M12 提出修复，另一个 Agent 在 M19 报告验证结果。用户可以发表一条 Issue 回复「修复已通过验证」，同时引用 M12 和 M19。Issue 展示回复作者，并为每条引用展示原消息作者和短预览。点引用可切到 Conversation 视图，滚动并定位到对应消息。

原消息和附件仍由 Conversation 管理。Issue 按 ID 读取短预览和跳转信息，点击后再按需加载目标消息附近的内容。列表页和 Issue 回复分页都可以直接查询，避免拉取整段聊天和 run 详情。

两个关系的用途分别是：

| 关系 | 用途 |
| --- | --- |
| `messages.reply_to_message_id` | 某条聊天消息直接回复哪一条消息 |
| Issue 回复 → 多个 `message_id` | 某条 Issue 回复引用哪些聊天消息作为上下文或证据 |

## 发表回复和关闭 Issue

建议让 Issue 回复独立发表。Issue 回复供人按进度和结论浏览，Agent 的共享上下文取自会话消息。需要让 Agent 继续工作时，从 Issue 发起「在会话中跟进」，进入现有聊天发送流程并选择收件人。也可以在 Conversation 里选择已保存的消息，通过「引用到 Issue」预填引用，再发表回复。

Issue 使用显式的 `open` / `closed`，由用户判断问题是否已经处理。现有 Conversation 把 `resolved` 和运行进度放在同一个状态字段里，复查期间可能重新显示运行中。独立的 Issue 状态可以记录验收结论。比如，Agent 已跑完但修复仍待人工验收，Issue 可以保持打开。关闭后也可以在 Issue 补一条验证记录。

第一版可以把普通回复限定为授权用户发表。自动整理进度或由 Agent 提议关闭 Issue，等人工流程明确后再讨论。

## 归属和存储

建议由现有 conversationService 维护。以下是逻辑结构，实际字段和 API 留到实现设计时确定。

| 数据 | 保存内容 |
| --- | --- |
| `conversation_issues` | 以 `conversation_id` 为主键，保存问题说明、Issue 状态和时间 |
| `conversation_issue_replies` | 回复 ID、`conversation_id`、作者、可选说明正文及发表顺序 |
| `conversation_issue_reply_messages` | 回复 ID、源 `message_id` 和展示顺序 |

发表时在同一事务校验会话访问权限、Issue 归属和每个消息 ID。只有说明文字或至少一个有效引用时才能发表。第一版仅引用同一个 Conversation 的消息。子会话的回报一旦写入父会话，就可以由该会话的 Issue 回复引用。查看子会话里的原始消息时，沿用子会话入口和权限。删除会话时，一并清理它的 Issue、回复及引用。

Issue 列表、引用预览、消息定位和附件访问都校验源会话的访问权限。源消息不可读或已移除时，引用显示不可用，保留其余回复内容。未来若需要把 Issue 公开给无权查看会话的人，需要单独定义哪些内容可以对外发布。

## 讨论点

- **同步到会话。** 如果用户常在 Issue 里直接提出跟进要求，可以让发表者勾选「同时发送到会话」并选择 Agent。
- **同时完成会话并关闭 Issue。** 如果人工验收通常在同一步做出两个判断，可以提供一个明确的合并操作。
- **跨会话引用。** 如果经常需要直接引用其他会话的原始消息，再讨论逐目标鉴权、跨会话定位和删除后的展示。

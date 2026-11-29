# Conversation 的 Issue 视图

> 讨论稿。现有 Conversation、消息和执行协议以 [conversationService 设计](server-conversation.md) 为准。

## 同一个对象，两种视图

每个 Conversation 都对应一个 Issue，包括 Agent 委派产生的子会话。两种视图共用 `conversation_id`、标题、所有者和访问权限。从 Conversation 或 Issue 入口创建，都会得到同一个对象的两种视图。

两个视图可在同一个页面切换。Conversation 视图展示完整消息。Issue 视图展示问题说明、是否关闭和已发表的回复。对话中的新消息进入聊天记录，由用户选择哪些内容值得放到 Issue 里。

## 子 Issue 与执行子会话

子 Issue 用来把一个问题拆成独立跟踪的事项。从 Issue A 创建子 Issue B 时，为 B 新建一个顶层的协作模式 Conversation（`mode=collaborative`），并用 `parent_issue_id` 把 B 挂在 A 下。A 和 B 各自维护消息、运行和 Issue 状态。B 可以在自己的 Conversation 里让 Agent 分工。

执行子会话由协调 Agent 在所属 Conversation 中发起。它用 `parent_conversation_id` 记录委派来源，并按原有规则向该 Conversation 回报。执行子会话也有自己的 Issue 视图，其 `parent_issue_id` 默认为空。

```mermaid
flowchart TB
    subgraph Issues["Issue 视图"]
        IA["Issue A"]
        IB["Issue B"]
        IA1["Issue A1"]
        IB1["Issue B1"]
        IA -->|"子 Issue · parent_issue_id"| IB
    end

    subgraph Conversations["Conversation 视图"]
        CA["Conversation A · collaborative"]
        CB["Conversation B · collaborative"]
        CA1["Conversation A1 · single"]
        CB1["Conversation B1 · single"]
        CA -->|"Agent 委派 · parent_conversation_id"| CA1
        CB -->|"Agent 委派 · parent_conversation_id"| CB1
    end

    IA -.-|"同一 ID"| CA
    IB -.-|"同一 ID"| CB
    IA1 -.-|"同一 ID"| CA1
    IB1 -.-|"同一 ID"| CB1
```

图中 A 按业务拆出子 Issue B。A、B 的 Agent 分别委派 A1、B1，执行结果各自回报给 A、B 的 Conversation。Issue 树只沿 `parent_issue_id` 展开，因此 A 的子 Issue 列表里显示 B。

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
| `conversation_issues` | 以 `conversation_id` 为主键，保存问题说明、Issue 状态、时间和可空的 `parent_issue_id`，该字段引用父 Issue 的 `conversation_id` |
| `conversation_issue_replies` | 回复 ID、`conversation_id`、作者、可选说明正文及发表顺序 |
| `conversation_issue_reply_messages` | 回复 ID、源 `message_id` 和展示顺序 |

新建 Conversation 时在同一事务初始化 Issue 记录。迁移时为已有 Conversation 补齐记录，初始为 `open`，`parent_issue_id` 为空。创建子 Issue 时检查父 Issue 的操作权限，新建协作会话的 `parent_conversation_id` 为空。

发表时在同一事务校验会话访问权限、Issue 归属和每个消息 ID。只有说明文字或至少一个有效引用时才能发表。第一版仅引用同一个 Conversation 的消息。子会话的回报一旦写入其所属协作会话，就可以由该会话的 Issue 回复引用。查看子会话里的原始消息时，沿用子会话入口和权限。删除会话时，一并清理它的 Issue、回复及引用。若该 Issue 有直接子 Issue，建议清除父链接，让子 Issue 作为顶层 Issue 保留其独立 Conversation。

Issue 列表、引用预览、消息定位和附件访问都校验源会话的访问权限。源消息不可读或已移除时，引用显示不可用，保留其余回复内容。未来若需要把 Issue 公开给无权查看会话的人，需要单独定义哪些内容可以对外发布。

## 讨论点

- **同步到会话。** 如果用户常在 Issue 里直接提出跟进要求，可以让发表者勾选「同时发送到会话」并选择 Agent。
- **同时完成会话并关闭 Issue。** 如果人工验收通常在同一步做出两个判断，可以提供一个明确的合并操作。
- **跨会话引用。** 如果经常需要直接引用其他会话的原始消息，再讨论逐目标鉴权、跨会话定位和删除后的展示。

# Issue 与协作会话

> 讨论稿。现有 Conversation、消息和执行协议以 [conversationService 设计](server-conversation.md) 为准。

## 一对一与生命周期

每个 Issue 固定关联一个顶层协作会话（`mode=collaborative`），每个业务协作会话也恰好对应一个 Issue。两者共用 `conversation_id`、标题、所有者和访问权限。

- **创建**。从 Issue 或业务会话入口创建时，在同一事务保存 Issue、初始版本和协作会话。任一步失败就回滚整对记录。
- **删除**。从任一视图删除时，进入同一个删除流程，沿用会话删除的校验，并在同一事务清理这对业务记录、Issue 版本、回复及引用。有直接子 Issue 时，建议解除它们的 Issue 父链接，保留各自的 Issue 和独立会话。

两个视图可在同一个页面切换。Conversation 视图展示讨论和执行过程。Issue 视图展示已经确认的目标、范围、约束、验收标准、状态和已发表的回复。

## Issue 编号

Issue 使用固定 8 位纯数字编号 `issue_id`，例如 `58271643`。界面显示为 `#58271643`，Issue 链接和查询使用这 8 位数字。会话关联继续使用 `conversation_id`。

Server 从 `10000000` 到 `99999999` 均匀随机取号，数据库在整个 Server 内保证编号唯一。遇到冲突就重新取号，分配和 Issue、会话的创建一起提交。删除后保留编号的占用记录，避免旧链接指向后来创建的 Issue。

随机编号本身不透露创建顺序或累计数量。按编号查询时，Server 校验关联会话的访问权限。

## 子 Issue 与执行子会话

从 Issue A 创建子 Issue B 时，B 的 `parent_issue_id` 指向 A。A、B 各自持有一个协作会话，两个协作会话的 `parent_conversation_id` 都为空。每个会话独立维护消息、轮次、运行和执行回报。

协调 Agent 可以在自己的协作会话里创建执行子会话。执行子会话用 `parent_conversation_id` 记录委派来源，属于该协作会话的执行过程，结果回报给委派方。Issue 记录绑定的是每棵协作会话树的根。

```mermaid
flowchart TB
    subgraph Issues["Issue 树"]
        IA["Issue A"]
        IB["Issue B"]
        IA -->|"子 Issue · parent_issue_id"| IB
    end

    subgraph TreeA["A 的协作会话树"]
        CA["协作会话 A · collaborative"]
        CA1["执行子会话 A1 · single"]
        CA -->|"Agent 委派"| CA1
    end

    subgraph TreeB["B 的协作会话树"]
        CB["协作会话 B · collaborative"]
        CB1["执行子会话 B1 · single"]
        CB -->|"Agent 委派"| CB1
    end

    IA -.-|"持有"| CA
    IB -.-|"持有"| CB
```

图中 B 是 A 的子 Issue。A1、B1 分别向会话 A、会话 B 回报。打开 Issue B 时，进入的是会话 B 的完整协作记录。

## 正文更新与版本

阶段进展、尝试、阻塞、下一步和验证过程都记录在 Conversation。协调 Agent 在新一轮工作开始时读当前 Issue，用已确认的目标和验收标准校准方向。讨论确认了新的目标、范围、约束或验收标准时，由协调 Agent 更新对应的正文。随着目标逐渐明确，版本更新应自然变少，即使会话仍在持续执行。

Issue 正文从 `v1` 开始，目标、范围、约束和验收标准随正文一起版本化。正文实际变化时版本加一，同一次保存生成一版。正文相同的写入直接返回当前版本。改标题、关闭或重开、调整父 Issue 和发表回复时，正文版本号保持原值。

`issueService` 保存正文时，在同一事务检查调用方读到的正文版本、追加只读正文快照并推进当前正文版本。快照记录当时的正文、修改人或 Agent、时间及可选的会话消息引用。正文发生并发修改时，调用方先读最新版本，再决定是否继续提交。

协调 Agent 可以通过执行上下文读取当前 Issue、分页列出版本、按版本读取快照，并基于读到的版本提交正文修改。Server 根据活动 run 确认调用者来自该 Issue 自己的顶层协作会话，按该会话校验访问范围。每轮只需要读取当前版本，历史版本在需要核对旧约定时按需读取。

例如，`v1` 要求支持两种运行环境。讨论后用户确认增加第三种环境，协调 Agent 将验收标准保存为 `v2` 并关联确认消息。后续多次调试和测试留在会话，Agent 可以随时对照这两版验收标准。

## 一条 Issue 回复可以引用多条消息

Issue 回复可以是说明文字、消息引用，或两者都有。引用保存为按用户选择排序的 `message_id` 列表。一个回复可以选择本会话的任意几条消息，消息可以不连续，也可以被不同回复复用。同一回复内的消息 ID 唯一。

例如，M12 记录验收约定，M19 记录验收结果。用户可以发表一条 Issue 回复「验收依据」，同时引用 M12 和 M19。Issue 展示回复作者，并为每条引用展示原消息作者和短预览。点引用可切到 Conversation 视图，滚动并定位到对应消息。

原消息和附件仍由 Conversation 管理。Issue 按 ID 读取短预览和跳转信息，点击后再按需加载目标消息附近的内容。列表页和 Issue 回复分页都可以直接查询，避免拉取整段聊天和 run 详情。

两个关系的用途分别是：

| 关系 | 用途 |
| --- | --- |
| `messages.reply_to_message_id` | 某条聊天消息直接回复哪一条消息 |
| Issue 回复 → 多个 `message_id` | 某条 Issue 回复引用哪些聊天消息作为上下文或证据 |

## 发表回复

建议让 Issue 回复独立发表，用于记录需要长期保留的决定和验收依据。需要让 Agent 继续工作时，从 Issue 发起「在会话中跟进」，进入现有聊天发送流程并选择收件人。也可以在 Conversation 里选择已保存的消息，通过「引用到 Issue」预填引用，再发表回复。

第一版可以把普通回复限定为授权用户发表。关闭后也可以补充验收依据。

## Issue 与顶层会话的状态联动

Issue 的开关状态以它自己的顶层协作会话为准。Issue 列表和详情都按同一规则读取该会话的状态。

| 顶层 Conversation 状态 | Issue 状态 |
| --- | --- |
| `idle`、`pending`、`running`、`waiting` | `open` |
| `resolved` | `closed` |

用户在 Issue 视图关闭时，调用对应会话的完成操作。会话处于 `idle` 时可标记为 `resolved`。在会话视图标记完成也会让 Issue 显示为 `closed`。从任一视图重开时，会话回到 `idle`，Issue 显示为 `open`。给已完成的会话再次派发 Agent 工作时，Issue 随会话的待处理或运行状态显示为 `open`。用户可在 Agent 跑完、会话回到空闲后验收并关闭。

执行子会话由发起委派的协调 Agent 审核各自的最新回报，再单独标记完成或继续派发。顶层会话的完成和重开仅作用于当前 Issue 对应的会话。每个子 Issue 则根据自己持有的顶层协作会话计算开关状态。

## issueService 的职责

Issue 由独立的 `issueService` 管理，代码放在 `server/internal/service/issue/`。它负责编号分配、Issue 树、开关状态的展示、正文版本、回复及消息引用，并维护 Issue 的全部存储。会话及其状态、消息、轮次和执行委派由 `conversationService` 管理。

业务会话和 Issue 的创建、删除入口统一交给 `issueService` 编排。`issueService` 持有事务，通过 `conversationService` 创建或删除会话，再负责写入或清理 Issue 数据。Issue 关闭、重开使用 `conversationService` 的对应操作。会话状态变更提交后，两种视图通过会话变更通知刷新状态。读取 Issue、预览引用和发表回复时，通过 `conversationService` 校验关联会话权限和消息归属。执行子会话的创建及回报直接走 `conversationService`。

## 存储

以下是 `issueService` 的逻辑结构，实际字段和 API 留到实现设计时确定。

| 数据 | 保存内容 |
| --- | --- |
| `issue_numbers` | 已占用的数字编号，供取号时检查唯一性 |
| `issues` | 以 `conversation_id` 为主键，保存唯一的 8 位整数 `issue_id`、当前正文版本和时间。可空的 `parent_issue_id` 引用父 Issue 的数字编号 |
| `issue_versions` | 以 `(issue_id, version)` 为主键，保存正文快照、修改者、时间及可选的消息引用 |
| `issue_replies` | 回复 ID、`issue_id`、作者、可选说明正文及发表顺序 |
| `issue_reply_messages` | 回复 ID、源 `message_id` 和展示顺序 |

创建子 Issue 时检查父 Issue 的操作权限，并写入 `parent_issue_id`。执行子会话沿用现有的会话创建流程。迁移可为已有的顶层协作会话补齐 Issue 及其 `v1`，开关状态按关联会话读取。历史单体顶层会话如何迁入这一模型，留待实现设计确定。

发表时在同一事务校验会话访问权限、Issue 归属和每个消息 ID。只有说明文字或至少一个有效引用时才能发表。第一版仅引用同一个 Conversation 的消息。子会话的回报一旦写入其所属协作会话，就可以由该会话的 Issue 回复引用。查看子会话里的原始消息时，沿用子会话入口和权限。

Issue 列表、引用预览、消息定位和附件访问都校验源会话的访问权限。源消息不可读或已移除时，引用显示不可用，保留其余回复内容。未来若需要把 Issue 公开给无权查看会话的人，需要单独定义哪些内容可以对外发布。

## 讨论点

- **同步到会话。** 如果用户常在 Issue 里直接提出跟进要求，可以让发表者勾选「同时发送到会话」并选择 Agent。
- **跨会话引用。** 如果经常需要直接引用其他会话的原始消息，再讨论逐目标鉴权、跨会话定位和删除后的展示。

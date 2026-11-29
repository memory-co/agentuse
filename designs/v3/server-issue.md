# Issue 与协作会话

> 使用入口和协调 Agent 命令见 [Issue 和协作会话](../../docs/server/issues.md)。Conversation、消息和执行协议见 [conversationService 设计](server-conversation.md)。

## 一对一与生命周期

每个 Issue 固定关联一个顶层协作会话（`mode=collaborative`），每个业务协作会话也恰好对应一个 Issue。两者共用 `conversation_id`、标题、所有者和访问权限。

- **创建**。从 Issue 或业务会话入口创建时，在同一事务保存 Issue、初始版本和协作会话。任一步失败就回滚整对记录。
- **删除**。从任一视图删除时，进入同一个删除流程，沿用会话删除的校验，并在同一事务清理这对业务记录、Issue 版本、Update 及引用。有直接子 Issue 时，建议解除它们的 Issue 父链接，保留各自的 Issue 和独立会话。

两个视图可在同一个页面切换，并提供同样的消息发送能力。Conversation 视图展示讨论和执行过程。Issue 视图展示已经确认的目标、范围、约束、验收标准、状态和已发布的 Update。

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

Issue 正文从 `v1` 开始，目标、范围、约束和验收标准随正文一起版本化。正文实际变化时版本加一，同一次保存生成一版。正文相同的写入直接返回当前版本。改标题、关闭或重开、调整父 Issue 以及发布或修改 Update 时，正文版本号保持原值。

`issueService` 保存正文时，在同一事务检查调用方读到的正文版本、追加只读正文快照并推进当前正文版本。快照记录当时的正文、修改人或 Agent、时间及可选的会话消息引用。正文发生并发修改时，调用方先读最新版本，再决定是否继续提交。

协调 Agent 可以通过执行上下文读取当前 Issue、分页列出版本、按版本读取快照，并基于读到的版本提交正文修改。Server 根据活动 run 确认调用者来自该 Issue 自己的顶层协作会话，按该会话校验访问范围。每轮只需要读取当前版本，历史版本在需要核对旧约定时按需读取。

例如，`v1` 要求支持两种运行环境。讨论后用户确认增加第三种环境，协调 Agent 将验收标准保存为 `v2` 并关联确认消息。后续多次调试和测试留在会话，Agent 可以随时对照这两版验收标准。

## 两个视图共用发消息流程

在 Issue 或 Conversation 里发送消息，都会走同一个会话发送接口。正文、附件、收件人选择和 Agent 派发规则一致。发送成功后，用户的输入保存为绑定 Conversation 中的一条普通消息，可以在会话历史里看到。Issue 时间线展示协调 Agent 后续发布的 Update。

```mermaid
flowchart LR
    I["从 Issue 发消息"] --> M["绑定 Conversation 的消息"]
    C["从 Conversation 发消息"] --> M
    M -->|"有 Agent 收件人"| A["协调 Agent 跟进并审核结果"]
    A --> U["发布或修改 Issue Update"]
```

## 发布和修改 Issue Update

协调 Agent 审核工作结果后，通过自己的执行上下文发布 Update。一次 Update 汇总一个已经形成的阶段性结论，例如方案定稿、完成交付或验收结果。用户讨论、尝试过程和中间进展留在 Conversation。

每条 Update 有稳定的 `update_id`、摘要及一个或多个来源消息引用。引用使用绑定 Conversation 中已保存的 `message_id`。Issue 按页展示 Update 及引用预览，点引用可跳到会话定位原文。会话消息和附件继续从 Conversation 读取。

同一事项有补充、纠正或进一步验收时，协调 Agent 读取已有的 Update，可以按原 `update_id` 多次修改摘要和引用。修改后的 Update 保留原链接和首次发布时间，显示最近更新时间。形成了另一个独立的阶段性结论时，再发布一条新的 Update。

例如，用户从 Issue 发消息要求验证安装，协调 Agent 汇总会话里的测试结果，发布「安装验证通过」的 Update。之后用户从 Conversation 补充一个复查条件，复查完成后，协调 Agent 在原 Update 补上结果和对应原文引用。

## Issue 与顶层会话的状态联动

Issue 是业务状态的唯一来源。绑定的顶层协作会话从 Issue 读取开关状态，两个视图的关闭、重开操作统一交给 `issueService`。

| Issue 状态 | 绑定的顶层 Conversation 状态 |
| --- | --- |
| `open` | `open` |
| `closed` | `closed` |

Conversation API 使用 `issue_status` 表达绑定会话的开关状态。`status` 继续供依赖执行状态的客户端使用。绑定会话的 `idle`、`pending`、`running` 和 `waiting` 作为执行进度单独展示，由 `conversationService` 根据实际运行更新。Issue 的开关状态只通过显式的关闭、重开操作写入。关闭沿用顶层会话的验收前置校验，等该会话的执行进度回到 `idle` 后可关闭。关闭后可补充备注及记录在途回报，回报保存在会话里供用户查看。向绑定会话派发新的 Agent 工作前需先重开 Issue。

执行子会话由发起委派的协调 Agent 审核各自的最新回报，再单独标记完成或继续派发。每个子 Issue 各自拥有开关状态，并控制它自己的顶层协作会话。

## issueService 的职责

Issue 由独立的 `issueService` 管理，代码放在 `server/internal/service/issue/`。它负责编号分配、Issue 树、开关状态、正文版本、Update 及消息引用，并维护 Issue 的全部存储。会话、执行进度、执行子会话状态、消息、轮次和委派由 `conversationService` 管理。

业务会话和 Issue 的创建、删除入口统一交给 `issueService` 编排。`issueService` 持有事务，通过 `conversationService` 创建或删除会话，再负责写入或清理 Issue 数据。关闭、重开由 `issueService` 更新 Issue 状态，提交后通知两个视图刷新。Issue 视图的消息发送复用 `conversationService`。读取 Issue、预览引用和保存 Update 时，通过 `conversationService` 校验关联会话权限和消息归属。

## 存储

以下是 `issueService` 的存储结构。DTO 定义见 [Go SDK](../../sdk/golang/issues.go)。

| 数据 | 保存内容 |
| --- | --- |
| `issue_numbers` | 已占用的数字编号，供取号时检查唯一性 |
| `issues` | 以 `conversation_id` 为主键，保存唯一的 8 位整数 `issue_id`、开关状态、当前正文版本和时间。可空的 `parent_issue_id` 引用父 Issue 的数字编号 |
| `issue_versions` | 以 `(issue_id, version)` 为主键，保存正文快照、修改者、时间及可选的消息引用 |
| `issue_updates` | `update_id`、`issue_id`、摘要、发布者和最近修改者、首次发布时间及最近更新时间 |
| `issue_update_messages` | `update_id`、源 `message_id` 和展示顺序，每条 Update 至少一条 |

创建子 Issue 时检查父 Issue 的操作权限，并写入 `parent_issue_id`。执行子会话沿用现有的会话创建流程。迁移可为已有的顶层协作会话补齐 Issue 及其 `v1`，并用迁移时的会话完成标记初始化 Issue 状态。迁移完成后由 Issue 决定绑定会话的开关状态。历史单体会话沿用自己的状态和消息入口。

发布或修改 Update 时，`issueService` 根据活动 run 核对调用者是该 Issue 所绑定顶层会话中的协调 Agent，并在同一事务校验 Update 归属和每条源消息，再保存摘要和引用。子会话的回报一旦写入其所属协作会话，也可以作为 Update 的源消息。

Issue 列表、引用预览、消息定位和附件访问都校验源会话的访问权限。源消息不可读或已移除时，该引用显示不可用，Update 及其他可读引用仍可查看。未来若需要把 Issue 公开给无权查看会话的人，需要单独定义哪些内容可以对外发布。

## 讨论点

- **跨会话引用。** 如果经常需要直接引用其他会话的原始消息，再讨论逐目标鉴权、跨会话定位和删除后的展示。

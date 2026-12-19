# operationService · 操作服务

[English](readme.en.md)

操作服务在一个 namespace 内记录谁对什么资源执行了什么操作、是否完成、结果如何。每次动作一行。资源被删除后仍能按原 UID 查询。服务由 [Server](../../../server/internal/service/services.go) 组装，供业务服务在同一数据库事务中调用。

[供应商服务](../providerService/readme.md) 的授权创建、修改、验证、清单刷新（`refresh`）和删除以 `provider` 为资源类型，只记录名称、云平台和账号。选择性导入和刷新以 `node` 为资源类型，动作分别为 `import` 和 `sync`。请求中不记录凭据。

## 发起者和对话

[Begin](../../../server/internal/service/operation/service.go) 使用已认证用户和当前请求中的 Run 票据。在事务内重新验证票据，按 Run 所属对话的模式和父子关系确定角色。票据过期、尚未受理或用户不匹配时拒绝记录，不能退回人工身份。系统任务单独调用 `BeginSystem`。请求正文无权指定这些字段。

| 场景 | ActorType | ActorID | RunID | CoordinatorConversationID | ExecutorConversationID |
| --- | --- | --- | --- | --- | --- |
| 用户手动操作 | user | 用户 ID | — | — | — |
| 单体模式 | agent | 智能体 ID | R1 | — | S |
| 协调者直接操作 | agent | 智能体 ID | R2 | P | — |
| 接受派遣的执行者 | agent | 智能体 ID | R3 | P | C |
| 定时回收 | system | ttl-controller | — | — | — |

例如，子对话 C 打开预览，父对话 P 随后关闭。两行分别是 `open(P,C)` 和 `close(P,空)`，按协调者 P 查询可以看到两次操作。资源最初来自哪个对话由业务服务另存，不能用来推断当前操作者。

## 一张表

[operations 模型](../../../server/internal/database/models/operations.go) 的 17 个字段分为四组。

| 字段 | 作用 |
| --- | --- |
| `id, namespace, resource_type, resource_id, action` | 目标使用稳定 UID，例如 `node` 或 `ingress` 的 UID。按命名空间、资源类型、UID 和创建时间查询 |
| `actor_type, actor_id, run_id, coordinator_conversation_id, executor_conversation_id` | 记录发起者。两种对话角色分别建索引 |
| `status, request, result, error` | 请求和结果为业务服务脱敏后的 JSON。错误只写可公开的摘要。禁止保留凭据、票据、Cookie 和原始环境变量 |
| `created_at, updated_at, finished_at` | Unix 秒。结束前 `finished_at` 为空 |

[节点服务](../nodeService/readme.md)和[入口服务](../ingressService/readme.md)负责授权、校验目标和执行动作。例如关闭入口所需的节点 ID、端口 ID 和旧代次写进请求快照。任务调度、租约和外部资源回收由所属服务管理。操作记录可更新，不能提供防篡改保证。

## 从受理到完成

1. 业务服务先核实权限。`Begin` 按 namespace 和幂等键生成稳定操作 ID。相同请求重放返回已有记录。变更目标、动作、发起者、Run 或请求内容会产生 `ErrConflict`。
2. `Start` 只能将 `pending` 改为 `running`。只有成功领取的调用方可在事务提交后执行外部操作。
3. `Finish` 将运行记录改成 `succeeded` 或 `failed`，保留结果或错误。终态不能再次覆盖。结果不明时，先核对外部状态。
4. `History` 按 namespace、类型和资源 UID 查询最近记录，最多返回 100 条。对外展示前由调用方校验权限并筛选公开字段。

v2 保留原操作 ID、来源、协调者和执行者会话。历史来源不明时仍为 `unknown`。见[迁移说明](../../server/database.md#结构版本)。

## 端口预览的同步操作

[入口服务](../../../server/internal/service/ingress/port_events.go)在配置变更的同一事务中调用 `Record` 或 `RecordSystem`，写入已完成的操作。每次操作独立生成 UUIDv7，历史接口返回字符串操作 ID。`resource_type=node_port`，`resource_id` 指向 `v2_node_ports.id`。快照包含 `node_id`、预览入口 ID（`port_id`）、端口号、名称、TTL、截止时间和来源会话。协调者 P 关闭执行者 C 开启的预览时，操作人所属的会话为 P，快照仍保留 C 和 P。删除入口和临时端口后仍可查询记录。

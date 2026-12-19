# Server 元数据数据库

Server 使用 GORM 和 gormigrate，支持 SQLite、MySQL、PostgreSQL。默认 SQLite；三种驱动均可在 `CGO_ENABLED=0` 下运行。具体参数与连接示例见 [数据库文档](../../docs/server/database.md)。Client 的文件存储不参与本次调整。

## 分层与模型

各 service 负责业务查询、事务边界和各自表的写入。跨服务写入传递同一个 `*gorm.DB` 事务。database 管理连接、GORM 模型、迁移、方言和多处复用的查询。API/SDK DTO 独立于持久化模型。

数据库入口类型为 `database.DB`，service 的 `Database` 字段持有它，`DB` 字段持有事务查询所用的 `*gorm.DB`。凭据和前缀 ID 工具归 `internal/identity`，UUID 使用 `google/uuid`；内容摘要由标准库在对应业务中计算。

## 查询与筛选

普通读写使用 GORM 的 `Model`、`Where`、`Take`、`Find`、`Create`、`Updates` 和 `Delete`。固定条件可以写成 `Where("workspace_id=?", workspace.ID(ctx))`。列名、排序和关联关系由代码确定，外部输入作为参数绑定。更新空字符串、0 或 NULL 时用显式列或字段映射，避免结构体更新忽略零值。

- [Agent](../../server/internal/service/agent/agents.go)、[Item](../../server/internal/service/item/service.go)、[设备](../../server/internal/service/device/devices.go)和[资产](../../server/internal/service/asset/service.go) 分别解释自己的筛选字段。视图负责保存条件。每组内的条件用 `clause.And`，组之间用 `clause.Or`。工作区、可见性及分页约束始终作用于整组筛选结果。比如 `工作区 AND 可见范围 AND ((创建人 A AND 状态打开) OR 标签 B)` 中，命中标签 B 也必须满足可见范围。
- 同一业务的查询在所属 service 内复用。跨服务调用传会话 ID、Run ID 等业务参数。多个服务都需要的[当前智能体版本](../../server/internal/database/agents.go)和[工作区成员](../../server/internal/database/queries.go)由 database 提供共享查询。
- 联表结果按列名或别名映射到模型或查询专用结构。列表通过关联或批量读取补齐资产引用、设备能力等信息。完整事件历史和用量报表采用游标逐行读取，减少大字段的内存占用。
- 递归评论查询、带条件的 `INSERT … SELECT` 和初始化存在性检查保留参数化 SQL。JSON 展开、属性提取和附件引用匹配的三库差异集中在 [dialect.go](../../server/internal/database/dialect.go)。消息目标仍保存在 `messages.agent_targets`，只有 Client 确认受理后才记录 Run 和输入。

路由元数据及附件快照在 SQLite 使用 TEXT，MySQL 使用 JSON，PostgreSQL 使用 JSONB。原始 run_events.payload、run_requests.payload 和 runs.result 使用文本，避免 JSONB 改写原始事件字节。model、usage 仍由已保存的 result 投影，不重复增加数据库列。

所有时间继续使用 Unix 秒，字段声明禁用 GORM 自动时间戳。可空字段使用指针。Agent/Asset 的逻辑删除仍使用现有 deleted_at 业务规则。

## 初始化与升级

连接 → 取得迁移锁 → 检查版本 → 执行未完成迁移 → 释放锁 → HTTP/WebSocket 监听。迁移入口为 [migrations.go](../../server/internal/database/migrations.go)，初始模型在 [数据库模型目录](../../server/internal/database/models/)。业务表不在每次启动时 AutoMigrate。

当前基线 `0001_initial` 只用于新库；此前 schema 10 等未版本化数据不读取、不转换，也不自动删除。新基线之后新增有序迁移，保持已有迁移不变。迁移中需要固定当时的结构，不能通过不断变化的 API DTO 推导历史建表。数据库存在未知迁移版本时拒绝启动。

SQLite 的 IMMEDIATE 事务覆盖版本检查、建表及版本写入。PostgreSQL 使用同一固定连接上的 advisory lock，并在事务中执行迁移。MySQL 使用按数据库命名的 GET_LOCK，在同一连接释放；DDL 隐式提交，不能用普通事务代替迁移锁或承诺整批回滚。步骤失败时阻止启动，不自动清表，后续步骤需设计可重入性或明确恢复流程。

## 元数据事务

本次保留原有串行元数据事务语义，覆盖消息序号、Agent/Asset 版本推进、派发快照、事件去重、run 结果与最终回复、轮次结束和文件配额。SQLite 保持单连接和 IMMEDIATE 事务；MySQL/PostgreSQL 的事务先 SELECT store_locks 固定行 FOR UPDATE，提交或回滚时释放。

锁在数据库中生效，不依赖 Go mutex，多个连接也不能同时通过“查询后写入”的业务判断。它没有把元数据事务优化成按 conversation 并发；若后续细化锁范围，需要一起验证父子会话和跨服务清理的锁顺序。MySQL 固定开启 clientFoundRows，使匹配但未改变值的更新计数与另外两库一致。原子单条语句仍可直接执行。通知与文件补偿保持原有提交时序。

## 三库约束

- 字符串标识显式限定长度；MySQL 业务表使用 utf8mb4_bin，身份及名称区分大小写。
- 子会话通知使用 conversation_id、author_conversation_id、author_round_seq 联合唯一索引；普通消息的后两项为 NULL，因此无需部分索引。
- conversation_rounds.active_marker 是生成列，活动时为 1，结束后为 NULL；联合唯一索引保证每个 conversation 最多一个活动轮次。
- 附件完整相对路径不截短，path_hash 保存其 SHA-256，使用 conversation_id、path_hash 联合唯一索引。路径与目录冲突按同一套 Go 规则比较，避免数据库字符串函数与字符计数差异。
- run_controls.seq 是数据库生成的内部排序号，替代隐式 rowid；公开控制身份继续使用 id。

业务表的逻辑结构分别在所属设计中维护：[conversation](server-conversation.md)、[文件](conversation-files.md)、[run](server-run.md)、[Agent](server-agent.md)、[Skill](server-skill.md)、[设备](server-device.md)、[用户](server-user.md)。本稿仅定义数据库基础设施表：

| 表 | 字段与用途 |
|---|---|
| schema_migrations | id 为迁移版本主键，由 gormigrate 写入，只记录已完成步骤 |
| store_locks | id 为整数主键，固定一行 id=1；用于元数据事务的数据库行锁 |

## 验证

同一套 schema、service 和 HTTP 测试分别运行于 SQLite、MySQL 8.4、PostgreSQL 17，测试各自创建并清理独立数据库。数据库失败注入通过各自的真实触发器完成，不跳过回滚场景。覆盖并发初始化、迁移重入、数据保留、未知版本、空值与大小写、活动轮次唯一性、消息与执行、父通知、文件路径和并发配额。构建与业务测试均在无 CGO 模式下验证；竞态检测使用 Go race 所需的构建环境。

升级记录由迁移 `0002_server_upgrades` 新增，`0001_initial` 保持不变，已有数据继续保留；表结构及约束见 [upgradeService](server-upgrade.md)。

### 0003_device_security

以下为历史迁移记录。当前 v2 基线以 [Client 模型](../../server/internal/database/models/clients.go) 为准，使用 Ed25519 签名认证，无 Client 证书表。

原地增加 devices.credential_generation、runs.access_token_hash（唯一索引）和 runs.access_expires_at，以及 device_certificates 表。已发布 0001/0002 的表形状保持固定；现有用户、消息、文件与 run 均保留，不给旧 run 补发授权。设备须重置后重新注册证书。票据的公开签发参数保存在 messages.agent_targets，不新增准备期或 grant 表。

### 0004_device_public_key

增加设备公钥指纹及唯一索引，清除旧的一次性注册值。已签发证书可继续使用，待注册设备可重置后领取新的私钥正文。私钥正文只存在于创建或重置的响应及 Client 的私有文件。

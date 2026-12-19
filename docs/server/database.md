# 数据库配置与升级

Server 使用 GORM 访问元数据数据库，用 gormigrate 管理有版本的结构变更。默认仍为 SQLite，数据库文件是 `~/.agentuse/server.db`。Client 继续使用自己的文件存储。

本版在空库上直接创建 `v2_nodes`、`v2_node_pendings`、`v2_node_closure`、`v2_node_harnesses`、`v2_node_ports`、`v2_ingresses` 和 `v2_operations`。[Go 服务层](../../server/internal/service/nodequery/queries.go)直接查询客户端清单和端口预览，新库不创建 SQL 视图。`v2_views` 是保存用户筛选和布局的普通表。

升级已有 v2 库前，请先备份并停掉依赖旧视图的 Server 副本。新版首次启动时，迁移 `0005_remove_sql_views` 只删除旧 SQL 视图 `v2_client_inventory` 和 `v2_port_previews`，保留底层表、用户保存的视图和其他自建视图。Server 不会自动清空数据库或迁移旧版 v2 预览表。

## 选择数据库

| 参数 | 环境变量 | 默认值 | 含义 |
|---|---|---|---|
| `--db-driver` | `AGENTUSE_DB_DRIVER` | `sqlite` | `sqlite`、`mysql`、`postgres` |
| `--db` | `AGENTUSE_DB` | `~/.agentuse/server.db` | SQLite 文件路径，或所选数据库的 DSN |
| — | `AGENTUSE_SECURITY_KEY` | SQLite 可省略 | 外部数据库必填，32 字节随机密钥的无填充 base64url 编码 |

SQLite 不需要外部服务：

```bash
agentuse-server start --admin-email you@example.com
agentuse-server start --admin-email you@example.com --db /data/agentuse/server.db
```

`:memory:` 创建临时 SQLite 数据库，进程退出后不保留数据。切换数据库驱动时，必须同时设置对应的 DSN；Server 不会创建 MySQL 或 PostgreSQL 数据库。

为 MySQL 或 PostgreSQL 部署设置一个稳定的 `AGENTUSE_SECURITY_KEY`。可用 `openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n'` 生成一次，保存到部署的 Secret 或环境配置后再启动。

MySQL 示例（先创建 `agentuse` 数据库，并注入该密钥）：

```bash
export AGENTUSE_DB_DRIVER=mysql
export AGENTUSE_DB='agentuse:password@tcp(127.0.0.1:3306)/agentuse?charset=utf8mb4'
agentuse-server start --admin-email you@example.com
```

PostgreSQL 示例：

```bash
export AGENTUSE_DB_DRIVER=postgres
export AGENTUSE_DB='postgres://agentuse:password@127.0.0.1:5432/agentuse?sslmode=disable'
agentuse-server start --admin-email you@example.com
```

上例是本地连接；远端连接的 TLS 参数由 DSN 指定。当前回归使用 MySQL 8.4 和 PostgreSQL 17。数据库账号需要在目标库中执行建表、索引及结构变更。

## 无 CGO 构建

SQLite 使用纯 Go 的 `github.com/ncruces/go-sqlite3/gormlite`；MySQL 和 PostgreSQL 分别使用 GORM 的 MySQL、PostgreSQL 驱动。gormigrate 复用同一 GORM 连接，不额外加载数据库驱动。Server 和 Client 制品均以 `CGO_ENABLED=0` 构建，不依赖系统 SQLite 动态库或 C 编译器。

## 结构版本

数据库大版本独立于 Server 发布版本、`/apis/agentuse.net/v1` 和 ZIP 格式版本。旧版无前缀的表归入 v1。v2 使用独立的[物理表名](../../server/internal/database/models/tables.go)、索引、约束和 `v2_schema_migrations`，初始迁移为 `0001_namespace_node_ports`。同一大版本内，启动时仍在迁移锁下执行 [gormigrate 迁移](../../server/internal/database/migrations.go)。全新部署直接使用空库。

当前基线仅接受 `machine` 和 `container` 两种节点类型。下文的 v1 离线工具仅适用于无前缀源表，不能对旧版 v2 数据库原地升级。

| v1 | v2 | 数据含义 |
| --- | --- | --- |
| `workspaces.id` | `v2_namespaces.id` | 保留原标识，作为 API 的 namespace |
| `workspace_members.workspace_id` | `v2_namespace_members.namespace` | 成员所属命名空间 |
| `harnesses.scope_id` | `v2_harnesses.namespace` | 自定义运行框架所属命名空间 |
| `file_use.workspace_id` | `v2_file_use.namespace` | 文件归属。`scope_id` 仍指具体业务对象 |
| `nodes.namespace` | `v2_nodes.namespace` | 已有 namespace 的表只改变表名 |

其他业务表也统一加 `v2_`，原 `workspace_id` 列统一改为 `namespace`。文件对象键、账号 ID、设备 ID、API 地址和既有客户端 DTO 不变。启动时只发现旧库会拒绝启动。跨大版本需要显式导出、导入，不能通过网页自升级直接切换。

## 从 v1 升级到 v2

1. 确认旧 Server 的 `schema_migrations` 已完整执行到 `0013_operations`。更早的部署先用最后一个 v1 版本完成同代升级。等待任务结束，停止所有 Server 副本及自动重启机制，保留旧程序和配置。
2. 备份整个数据库、加密密钥、文件目录或对象存储、历史导出文件。迁移包只包含数据库，附件、资产、页面、运行框架和 [Run 事件归档](../platform/runService/readme.md#run-事件归档) 的内容继续由文件服务读取。保留原存储配置和对象路径。预留一套 v2 表、事务日志及 ZIP 所需空间。
3. 使用 **v2 的 agentuse-server** 执行以下两条离线命令。默认读取与 `start` 相同的数据库配置。指定其他路径时两条命令都要指定。**请在首次启动目标库之前导入。** 目标可为同一库或同类型空库。不要预先启动 Server 建表。

```bash
agentuse-server database export-v1 /backup/agentuse-v1.zip --db /data/agentuse/server.db
agentuse-server database import-v2 /backup/agentuse-v1.zip --db /data/agentuse/server.db
```

MySQL 和 PostgreSQL 可沿用部署环境中的 `AGENTUSE_DB_DRIVER`、`AGENTUSE_DB` 及原 `AGENTUSE_SECURITY_KEY`，执行时省略 `--db`。SQLite 原来使用密钥时也要沿用。更换目标库只需在导入前切换 `AGENTUSE_DB`。不支持同时切换数据库引擎。

**迁移包未加密，含密码哈希、令牌材料、设备凭据和服务端安全记录。** 仅在受保护目录操作，文件以 `0600` 独占创建。只导入可信来源的包，校验和仅用于发现损坏。完成后按密钥备份要求加密保管或清理。网页的脱敏导出即使包含附件也无法用于升级。

4. 在恢复写入前核对数据。下列查询适用于同库迁移。新库独立部署时分别在两库查询。

```sql
SELECT id FROM v2_schema_migrations;
SELECT (SELECT COUNT(*) FROM workspace_members) AS old_members,
       (SELECT COUNT(*) FROM v2_namespace_members) AS new_members;
SELECT namespace, COUNT(*)
FROM (
    SELECT namespace FROM v2_nodes
    WHERE client_id IS NOT NULL AND client_public_key_hash IS NOT NULL
    UNION ALL
    SELECT namespace FROM v2_node_pendings
) AS clients
GROUP BY namespace;
```

5. v1 导入会把已绑定 Client 的能力写入节点，把端口和预览配置拆分，并将端口历史写入操作表。源库有未绑定节点的预览时，需先移除这些预览并重新导出。
6. 确认迁移记录包含 `0001_namespace_node_ports`，启动一个 v2 副本，检查 ServerID、账号登录、空间成员、设备重连、附件下载和历史事件读取。通过后再启动其余副本。

### 失败与回退

- [导出工具](../../server/internal/database/transfer.go) 按一致性快照逐表写入 JSONL，保留二进制字段、空值和自增序列。内部锁和迁移历史在 v2 独立初始化。[导入工具](../../server/internal/database/import.go) 核对模型列、行数及 SHA-256，数据与完成标记在同一事务中提交。已完成初始化的 v2 库拒绝重复导入。
- 数据导入失败可用正确的包重试。MySQL 建表操作会隐式提交，`pending_v1_import` 标记会阻止半成品启动。若建表阶段中断并留下不完整结构，请保留旧库，修复原因后改用同类型空库。
- 工具不会改写或删除旧表。验证期需回退时停止 v2，使用旧程序、旧库和对应时间的文件备份。两版不可同时写入同一份文件存储。v2 接收的新写入不会回流到 v1，开放写入后回退需先处理新增数据。

## 服务端安全身份

配置服务通过 [`v2_settings`](../../server/internal/database/models/settings.go) 的 `server.security` 保存每个 Server 数据库的一套安全材料，包括设备 CA 及其私钥、通道证书及私钥、执行票据签名密钥和浏览器 JWT 签名密钥。重建 Server 时从同一数据库读取它们。通道证书临近到期时会用原 CA 更新，启动日志中的 `ServerID` 保持一致。 [配置服务](../platform/settingService/readme.md)

- **SQLite。** 默认在数据库文件内保存全部材料，无需单独的密钥文件。Server 把 SQLite 数据文件限制为仅服务进程账号可访问。按私密数据管理数据库备份。也可以在首次写入安全记录前设置 `AGENTUSE_SECURITY_KEY`。启用加密后，恢复备份时也要提供原加密密钥。
- **MySQL 和 PostgreSQL。** 表内材料采用 AES-256-GCM 加密。数据库备份和 `AGENTUSE_SECURITY_KEY` 分开保管，恢复时一起提供。启动时缺密钥、解密失败或记录损坏会报错。

使用新的空库时，安全材料与成员、设备登记记录分开管理。首次启动可以用 `--security-import-dir` 指定存放 `security/identity.json`、`security/access-signing.key` 和 `settings.yaml` 的目录，导入 CA 和签名密钥。请通过启动日志中的 `ServerID` 核对身份。导入密钥不会恢复旧库中的账号、设备登记或网页会话。

已有数据库缺少安全记录且旧材料不全时，Server 会停止启动。先尝试恢复当前实例的原材料。确认找不回缺失项才一次性使用 `--recover-server-security`，它会补齐缺失项。若重新生成了 CA，信任旧 CA 的设备需要重新注册。若需回到旧二进制，使用升级前的数据库和旧安全材料备份。

## 事务与数据规则

跨业务操作共享同一个 GORM 事务，结果、最终消息及轮次边界一起提交，通知在提交后发出。本次保留原先元数据事务串行执行的语义：SQLite 使用单连接和 `BEGIN IMMEDIATE`；MySQL/PostgreSQL 在事务开始时锁定 `v2_store_locks` 的固定行。锁由数据库管理，覆盖多个连接，不依赖进程内互斥锁。

查询中的 JSON 方言差异集中在 [dialect.go](../../server/internal/database/dialect.go)。查询需要访问的路由和附件快照使用 SQLite TEXT、MySQL JSON、PostgreSQL JSONB；原始执行事件及 result 使用文本保存，保留原始内容。消息目标仍存于原消息，不增加投递表。

各数据库保持相同的唯一性和空值规则：每个对话只允许一个活动轮次，每个子对话轮次只通知父侧一次。附件完整相对路径仍支持 4096 字节；数据库索引规范化路径的 SHA-256，避免 MySQL 索引长度限制，不截短实际路径。`v2_run_controls.seq` 是数据库生成的内部排序号，替代 SQLite 隐式 rowid；公开控制 ID、run/input 身份保持原有含义。

数据库和文件后端需要一起备份。会话附件、技能包、Run 事件归档等文件内容保存在本地目录或对象存储中，与数据库类型独立。

## 三库回归

普通测试默认使用 SQLite：

```bash
CGO_ENABLED=0 go test ./server/internal/database ./server/internal/service/setting ./server/internal/service/test ./server/internal/controller
```

外部数据库使用同一套测试，每个测试自动创建独立数据库并清理，因此测试账号还需要创建、删除数据库的权限：

```bash
AGENTUSE_TEST_DB_DRIVER=mysql \
AGENTUSE_TEST_DB_DSN='root:password@tcp(127.0.0.1:3306)/agentuse' \
CGO_ENABLED=0 go test -count=1 ./server/internal/database ./server/internal/service/setting ./server/internal/service/test ./server/internal/controller

AGENTUSE_TEST_DB_DRIVER=postgres \
AGENTUSE_TEST_DB_DSN='postgres://postgres:password@127.0.0.1:5432/agentuse?sslmode=disable' \
CGO_ENABLED=0 go test -count=1 ./server/internal/database ./server/internal/service/setting ./server/internal/service/test ./server/internal/controller
```

测试覆盖并发初始化、迁移重入与未知版本、约束、消息派发、accepted、最终结果、失败回滚、父子会话、文件路径和并发配额。CI 对三种数据库分别执行这些用例及无 CGO 构建。

升级记录表由 `0001_namespace_node_ports` 初始化。表结构和约束见 [自升级文档](upgrades.md)。

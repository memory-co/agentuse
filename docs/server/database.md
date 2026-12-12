# 数据库配置与升级

Server 使用 GORM 访问元数据数据库，用 gormigrate 管理有版本的结构变更。默认仍为 SQLite，数据库文件是 `~/.agentuse/server.db`。Client 继续使用自己的文件存储。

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

本次重置后的基线为 `0001_resource_inbox`。**首次部署请使用空数据库和新的文件存储位置。** 旧数据库不能就地升级。请先备份旧数据库、文件和安全材料，使用 `--db` 指向新库，用 `--files-dir` 或 `--s3-prefix` 指定新存储位置。启动后重新创建成员、注册设备。回退时使用原版本和原备份。

Server 取得数据库迁移锁后，通过 gormigrate 运行[迁移列表](../../server/internal/database/migrations.go)。[0001_baseline.go](../../server/internal/database/0001_baseline.go) 使用 [GORM 模型](../../server/internal/database/models/) 一次建齐业务表和索引，写入 Default 空间和事务锁。管理者计划、执行器权限和收件箱明细都随基线创建。`schema_migrations` 记录每一步的完成状态。重启会跳过已完成的迁移，保留现有数据。

新基线在 `runs` 表中直接创建归档文件引用、事件序号上下界和索引。Server 启动后会自动[归档已结束 Run 的事件](../platform/runService/readme.md#run-事件归档)。**请将文件目录挂载到持久卷，或使用持久化对象存储。** 多个 Server 实例需要访问同一份文件。恢复完整事件需要同时还原数据库和配套的文件备份。

未记录迁移的非空库或含未知迁移的数据库都会被拒绝。Server 不会自动删除表或重置数据。MySQL 的 DDL 会隐式提交，如果首次建表失败并留下部分表，排除原因后请用新的空库重新初始化。

后续结构变更从 `0002` 起追加迁移。升级和空库初始化都要经过测试，尤其是字段重命名、数据回填和数据库特有的约束。

`0003_decisions` 将当前基线的 `run_requests` 升级为 [`decisions`](../platform/decisionService/readme.md)，保留已有问题和回答，为未完成的请求补齐根会话提醒及计数。升级前请备份数据库，并在切换时停止旧版 Server 写入。

## 服务端安全身份

配置服务通过 [`settings`](../../server/internal/database/models/settings.go) 的 `server.security` 保存每个 Server 数据库的一套安全材料，包括设备 CA 及其私钥、通道证书及私钥、执行票据签名密钥和浏览器 JWT 签名密钥。重建 Server 时从同一数据库读取它们。通道证书临近到期时会用原 CA 更新，启动日志中的 `ServerID` 保持一致。 [配置服务](../platform/settingService/readme.md)

- **SQLite。** 默认在数据库文件内保存全部材料，无需单独的密钥文件。Server 把 SQLite 数据文件限制为仅服务进程账号可访问。按私密数据管理数据库备份。也可以在首次写入安全记录前设置 `AGENTUSE_SECURITY_KEY`。启用加密后，恢复备份时也要提供原加密密钥。
- **MySQL 和 PostgreSQL。** 表内材料采用 AES-256-GCM 加密。数据库备份和 `AGENTUSE_SECURITY_KEY` 分开保管，恢复时一起提供。启动时缺密钥、解密失败或记录损坏会报错。

使用新的空库时，安全材料与成员、设备登记记录分开管理。首次启动可以用 `--security-import-dir` 指定存放 `security/identity.json`、`security/access-signing.key` 和 `settings.yaml` 的目录，导入 CA 和签名密钥。请通过启动日志中的 `ServerID` 核对身份。导入密钥不会恢复旧库中的账号、设备登记或网页会话。

已有数据库缺少安全记录且旧材料不全时，Server 会停止启动。先尝试恢复当前实例的原材料。确认找不回缺失项才一次性使用 `--recover-server-security`，它会补齐缺失项。若重新生成了 CA，信任旧 CA 的设备需要重新注册。若需回到旧二进制，使用升级前的数据库和旧安全材料备份。

## 事务与数据规则

跨业务操作共享同一个 GORM 事务，结果、最终消息及轮次边界一起提交，通知在提交后发出。本次保留原先元数据事务串行执行的语义：SQLite 使用单连接和 `BEGIN IMMEDIATE`；MySQL/PostgreSQL 在事务开始时锁定 `store_locks` 的固定行。锁由数据库管理，覆盖多个连接，不依赖进程内互斥锁。

查询中的 JSON 方言差异集中在 [dialect.go](../../server/internal/database/dialect.go)。查询需要访问的路由和附件快照使用 SQLite TEXT、MySQL JSON、PostgreSQL JSONB；原始执行事件及 result 使用文本保存，保留原始内容。消息目标仍存于原消息，不增加投递表。

各数据库保持相同的唯一性和空值规则：每个对话只允许一个活动轮次，每个子对话轮次只通知父侧一次。附件完整相对路径仍支持 4096 字节；数据库索引规范化路径的 SHA-256，避免 MySQL 索引长度限制，不截短实际路径。`run_controls.seq` 是数据库生成的内部排序号，替代 SQLite 隐式 rowid；公开控制 ID、run/input 身份保持原有含义。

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

升级记录表由 `0001_resource_inbox` 初始化。表结构和约束见 [自升级文档](upgrades.md)。

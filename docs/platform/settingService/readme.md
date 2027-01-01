## settingService · 配置服务

> [统一部署设计](../agentuse/readme.md)计划由 `setting.yaml` 选择 Server、Client 角色及 Harness、Infra 能力。下文说明当前独立 Server 读取的 `settings.yaml`，两种配置的文件名和结构不同。

配置服务统一读取 Server 的部署配置和数据库中的实例配置。启动时先确定连接哪个数据库，再从该库加载要在重启、发布和 Pod 重建后继续使用的配置。

### 1. 连库前

同一配置按 **CLI 参数 → 环境变量 → `~/.agentuse/settings.yaml` → 默认值** 取值。部署文件可以配置 `addr`、`public_url`、`database.driver`、`database.dsn` 和通信策略。MySQL 和 PostgreSQL 的配置加密密钥通过部署 Secret 注入 `AGENTUSE_SECURITY_KEY`。环境变量和启动参数在当前进程生效。

```yaml
addr: ":8080"
public_url: https://agentuse.example.com
database:
  driver: sqlite
  dsn: /data/agentuse.db
security:
  ws_encryption: true
  prepare_timeout: 30m
  run_timeout: 24h
```

[启动配置实现](../../../server/internal/service/setting/startup.go) · [命令和环境变量](../../server/cli.md)

### 2. 连库后

| 表 | 主键 | 内容 |
| --- | --- | --- |
| [`settings`](../../../server/internal/database/models/settings.go) | `setting_key`，Server 实例级 | 每个配置键对应一份完整的二进制值。配置服务按键解析具体格式。 |

`server.security` 是当前用于持久化安全材料的配置键。它保存一份有格式版本的记录，内容包括 CA 及私钥、通道证书及私钥、执行票据和浏览器 JWT 的签名密钥。首次初始化、旧资料导入和通道证书续期在数据库锁保护下读取并整体写入。安全模块验证材料和续签证书，配置服务负责持久化。

SQLite 默认把记录保存在数据库文件内，也可在首次生成前配置加密密钥。MySQL 和 PostgreSQL 使用 AES-256-GCM 加密。重建 Pod 时提供原数据库和同一加密密钥，Server 会加载原 CA 与签名密钥。节点表 `v2_nodes` 保存已登记 Client 的公钥指纹。

进程在启动时加载这份配置。内部代码通过类型明确的方法读取和更新记录，管理页面的设计文档只展示配置结构。 [安全配置实现](../../../server/internal/service/setting/security.go) · [设备服务](../clientService/readme.md)

### 3. 初始化与恢复

`v2_settings` 保留 `server.security`。导入后通过启动日志核对 `ServerID`。见[迁移说明](../../server/database.md#结构版本)。

[数据库迁移实现](../../../server/internal/database/0001_baseline.go) · [备份与恢复](../../server/database.md#服务端安全身份)

启动时从本地 `settings.yaml` 读取 `asset_access`，按资产 ID 配置描述文件摘要、查询模板和凭据。详见[资产服务](../assetService/readme.md)。

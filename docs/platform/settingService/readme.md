## settingService · 配置服务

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

SQLite 默认把记录保存在数据库文件内，也可在首次生成前配置加密密钥。MySQL 和 PostgreSQL 使用 AES-256-GCM 加密。重建 Pod 时提供原数据库和同一加密密钥，Server 会加载原 CA 与签名密钥。设备证书的登记和吊销由设备服务按设备管理。

进程在启动时加载这份配置。内部代码通过类型明确的方法读取和更新记录，管理页面的设计文档只展示配置结构。 [安全配置实现](../../../server/internal/service/setting/security.go) · [设备服务](../deviceService/readme.md)

### 3. 升级与恢复

v0.3.2 的 `server_security` 记录在升级时原样复制到 `settings` 的 `server.security` 键。确认复制成功后移除旧表。重试时核对已复制的值，原 CA 指纹、签名密钥和加密方式都随记录保留。

更早的安装可以在首次启动时从旧 `.agentuse` 目录导入 CA、执行签名密钥和 `jwtKey`。导入前备份数据库和原材料，升级后用启动日志中的 `ServerID` 核对设备信任。已过期或被撤销的凭据仍按原有规则处理。

[数据库迁移实现](../../../server/internal/database/migrations_settings.go) · [备份与恢复](../../server/database.md#服务端安全身份)

启动时从本地 `settings.yaml` 读取 `asset_access`，按资产 ID 配置描述文件摘要、查询模板和凭据。详见[资产服务](../assetService/readme.md)。

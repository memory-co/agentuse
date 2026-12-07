## deviceService · 设备服务

**设备（Device）是 Client 在一个工作区里的执行身份。** 一台电脑可以只运行一个 Client，同时接入多个工作区。每个工作区有独立的设备 ID、凭据和 WebSocket，执行容量由本机 Client 统一分配。

### 1. 从登记到执行

[![同一个 Client 以两个设备身份接入同一 Server 的两个工作区。注册凭据和连接各自独立，本机 Harness 和执行容量由 Client 管理。](./topology.svg)](./topology.svg)

1. **登记。** 用户在目标工作区创建设备。Server 保存工作区、所有者和公钥指纹，在创建或重置时返回含 Ed25519 私钥的注册命令。设备列表不返回私钥。
2. **连接。** Client 导入私钥，主动连接 `/api/client/ws`，证明持有私钥并取得设备证书。Server 从设备身份确定工作区。认证后，Client 上报版本、能力和本机检测到的 Harness，并用心跳报告执行容量。
3. **执行。** 会话消息固定目标 Agent 的版本、设备和 Harness。Server 通过对应设备的连接投递，Client 调用本机 Harness 并上报事件和结果。设备证书用于连接身份，读取执行上下文、附件等业务数据使用限于本次输入或 Run 的短期票据。[消息如何派发与记录 Run](../runService/readme.md)

### 2. 在线、可用和启用

**使用范围。** 设备默认仅所有者可用于配置智能体（`private`）。设为工作区可用（`workspace`）后，同工作区成员可以将自己的智能体配置到这台设备已启用的 Harness 上。设备所有者和工作区管理员可以修改使用范围、重置凭据、启停 Harness、升级和删除设备。

改回私有后，其他成员已绑定该设备的智能体无法再提交新任务，需更换设备或等待设备重新共享。已提交的任务继续按原版本执行。设备使用范围与智能体使用范围独立，设备所有者仍可通过自己的共享智能体提供执行能力。 [智能体服务](../agentService/readme.md)

`pending` 表示待注册，`online` 表示 Client 已连接，`offline` 表示已断开。设备离线时，已记录的 Run 保留真实状态。

**Harness 是设备本机的执行接入**，例如 Codex、Claude 或 Pi。Client 检测并上报 `available`，用户在该设备上设置 `enabled`。重新上报会刷新可用性和版本，并保留启用设置。派发需要连接在线、目标 Harness 可用且已启用，能否接新任务还取决于 Client 上报的容量。设备详情显示检测结果。Server 设置和 Client 的内置执行器目录来自适配器包的 manifest。

**重置和删除**都会撤销旧证书并断开连接。重置保留设备 ID，替换公钥指纹并增加凭据代次，需要 Client 重新登记。删除移除设备及其 Harness 和能力记录，历史 Agent 版本仍指向旧设备。更换执行设备时需发布新的 Agent 版本。[智能体服务](../agentService/readme.md)

### 3. 服务端身份与设备凭据

**设备信任的是 Server 的 CA。** 首次登记时，Client 校验注册命令中的 CA 指纹并保存这份信任。之后重连时，Client 核对 `ServerID` 并验证由该 CA 签发的通道证书。Server 校验设备提交的证书，并按数据库中的设备 ID、公钥指纹、凭据代次、有效期和吊销状态决定是否接受连接。设备自己的私钥在登记后由 Client 保管。 [首次接入与认证](../../../designs/v3/client-server-security.md)

Server 在 `server_security` 保存一套实例级安全材料，所有工作区共用。记录包含设备 CA 和私钥、通道证书和私钥、执行票据签名密钥以及浏览器 JWT 签名密钥。SQLite 默认将其保存在数据库文件中。MySQL 和 PostgreSQL 使用从部署 Secret 注入的 `AGENTUSE_SECURITY_KEY` 加密记录。设备证书的登记和吊销状态在 `device_certificates` 中，按设备所属工作区管理。 [数据库与密钥配置](../../server/database.md#服务端安全身份)

Server 重启、升级或重建 Pod 时，从同一个数据库加载安全材料。通道证书到期前会用原 CA 续签，`ServerID` 取自原 CA 的指纹。WebSocket 中断后，证书仍有效且未被吊销的设备能自动重连。重连会重新上报在线状态和执行容量。

从使用本地文件的版本升级时，首次启动应导入正在使用的 `identity.json`、`access-signing.key` 和 `jwtKey`，并核对启动日志的 `ServerID`。已有数据库缺少安全记录且旧材料不完整，或已加密记录无法解密时，Server 停止启动。恢复原材料可以保留设备信任。若原 CA 私钥已经丢失，需要为受影响的设备重新登记。 [迁移与恢复步骤](../../server/database.md#服务端安全身份)

### 4. 数据库表

以下是 v4 中的核心表。点击表名可查看 Go 定义。

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`devices`](../../../server/internal/database/models/devices.go) | `id`，关联 `workspace_id`、`user_id` | 登记身份、使用范围 `visibility`、`public_key_hash`、`credential_generation`、连接状态和 Client 版本 |
| [`device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`，关联 `device_id` | 证书代次、有效期与撤销记录 |
| [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | `available`、`enabled`、原生程序版本与接入包版本 `harness_revision` |
| [`device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Client 声明的设备级能力，例如远程升级 |
| [`server_security`](../../../server/internal/database/models/server_security.go) | 固定 `id = 1`，Server 实例级 | 设备 CA、通道证书及各自的私钥、执行签名密钥、JWT 签名密钥 |

### 5. 接口

管理接口加前缀 `/api/workspaces/{workspace_id}`。普通用户管理自己的设备，工作区管理员可管理该工作区内的设备。请求、响应和权限见 [Server API](../../server/api.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 列出或登记设备 | `GET /devices`、`POST /devices` |
| 修改使用范围 | `PATCH /devices/{id}/visibility` |
| 重置凭据或删除设备 | `POST /devices/{id}/reset`、`DELETE /devices/{id}` |
| 读取或启停 Harness | `GET /harnesses`、`PUT /devices/{id}/harnesses/{harness}` |
| 查询正式版本和请求升级 | `GET /devices/latest-release`、`POST /devices/{id}/upgrade` |

设备通道使用 `GET /api/client/ws` 升级为 WebSocket，协议为 `agentuse-client/3`。首次注册、认证连接、证书续签和执行上报均走这个通道。[安全通道与执行授权](../../../designs/v3/client-server-security.md)

### 相关文档

- [设备功能帮助](../../server/devices/schema/readme.md) · [Client 接入步骤](../../client/cli.md#接入-server)
- [工作空间服务](../workspaceService/readme.md) · [历史设计 · 设备](../../../designs/v3/server-device.md)

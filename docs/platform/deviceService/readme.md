## deviceService · 设备服务

**设备（Device）是 Client 在一个工作区里的执行身份。** 一台电脑可以只运行一个 Client，同时接入多个工作区。每个工作区有独立的设备 ID、凭据和 WebSocket，执行容量由本机 Client 统一分配。

### 1. 从登记到执行

[![同一个 Client 以两个设备身份接入同一 Server 的两个工作区。注册凭据和连接各自独立，本机 Harness 和执行容量由 Client 管理。](./topology.svg)](./topology.svg)

1. **登记。** 用户在目标工作区创建设备。Server 保存工作区、所有者和公钥指纹，在创建或重置时返回含 Ed25519 私钥的注册命令。设备列表不返回私钥。
2. **连接。** Client 导入私钥，主动连接 `/api/client/ws`，证明持有私钥并取得设备证书。Server 从设备身份确定工作区。认证后，Client 上报版本、能力和本机检测到的 Harness，并用心跳报告执行容量。
3. **执行。** 会话消息固定目标 Agent 的版本、设备和 Harness。Server 通过对应设备的连接投递，Client 调用本机 Harness 并上报事件和结果。设备证书用于连接身份，读取执行上下文、附件等业务数据使用限于本次输入或 Run 的短期票据。[消息如何派发与记录 Run](../runService/readme.md)

### 2. 在线、可用和启用

`pending` 表示待注册，`online` 表示 Client 已连接，`offline` 表示已断开。设备离线时，已记录的 Run 保留真实状态。

**Harness 是设备本机的执行接入**，例如 Codex、Claude 或 Pi。Client 检测并上报 `available`，用户在该设备上设置 `enabled`。重新上报会刷新可用性和版本，并保留启用设置。派发需要连接在线、目标 Harness 可用且已启用，能否接新任务还取决于 Client 上报的容量。设备详情显示检测结果。Server 设置和 Client 的内置执行器目录来自适配器包的 manifest。

**重置和删除**都会撤销旧证书并断开连接。重置保留设备 ID，替换公钥指纹并增加凭据代次，需要 Client 重新登记。删除移除设备及其 Harness 和能力记录，历史 Agent 版本仍指向旧设备。更换执行设备时需发布新的 Agent 版本。

### 3. 数据库表

以下是 v4 中的核心表。点击表名可查看 Go 定义。

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`devices`](../../../server/internal/database/models/devices.go) | `id`，关联 `workspace_id`、`user_id` | 登记身份、`public_key_hash`、`credential_generation`、连接状态和 Client 版本 |
| [`device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`，关联 `device_id` | 证书代次、有效期与撤销记录 |
| [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | `available`、`enabled`、原生程序版本与接入包版本 `harness_revision` |
| [`device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Client 声明的设备级能力，例如远程升级 |
| [`agent_versions`](../../../server/internal/database/models/agent_versions.go) | `id`，配置引用 `device_id` 与 `harness` | 固定 Agent 版本使用的执行设备和 Harness |

### 4. 接口

管理接口加前缀 `/api/workspaces/{workspace_id}`。普通用户管理自己的设备，工作区管理员可管理该工作区内的设备。请求、响应和权限见 [Server API](../../server/api.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 列出或登记设备 | `GET /devices`、`POST /devices` |
| 重置凭据或删除设备 | `POST /devices/{id}/reset`、`DELETE /devices/{id}` |
| 读取或启停 Harness | `GET /harnesses`、`PUT /devices/{id}/harnesses/{harness}` |
| 查询正式版本和请求升级 | `GET /devices/latest-release`、`POST /devices/{id}/upgrade` |

设备通道使用 `GET /api/client/ws` 升级为 WebSocket，协议为 `agentuse-client/3`。首次注册、认证连接、证书续签和执行上报均走这个通道。[安全通道与执行授权](../../../designs/v3/client-server-security.md)

### 相关文档

- [设备功能帮助](../../server/devices/schema/readme.md) · [Client 接入步骤](../../client/cli.md#接入-server)
- [历史设计 · 设备](../../../designs/v3/server-device.md) · [历史设计 · Workspace](../../../designs/v3/server-workspace.md)

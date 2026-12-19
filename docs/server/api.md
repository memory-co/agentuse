# Server API

管理员自升级入口为 `/api/upgrades`，包括查询版本、异步开始、进度及历史，见[自升级 API](upgrades.md#异步-api)。

Server 提供用户、设备、Agent、资产、问题、Conversation 和文件接口。网站后端可通过 SDK 调用，接口权限由请求身份和资源归属共同决定。[SDK](../../sdk/README.md)

## 地址与请求格式

工作区标识就是 `{namespace}`，例如 `default`。工作区管理使用 `/api/v1/namespaces`，业务资源使用 `/apis/agentuse.net/v1/namespaces/{namespace}`。登录、当前账号、设备连接和实例升级保留各自的实例级地址。

本文示例使用业务格式。访问工作区业务接口时请发送 `Accept: application/vnd.agentuse.dto+json`。例如，`GET /apis/agentuse.net/v1/namespaces/default/devices` 带此请求头时返回业务列表，省略时默认返回 `DeviceList`。资源格式和 Apply 示例见[云原生操作平面](../platform/cloudNativeControlPlane/readme.md)。

## 在线接口文档

Server 和 Client 分别用 Huma 生成各自的接口文档。启动并登录对应服务后访问：

| 路径 | 内容 |
|---|---|
| `/api/docs` | 可查看和调试接口的交互文档 |
| `/api/openapi.json`、`/api/openapi.yaml` | OpenAPI 定义 |
| `/api/schemas/{schema}.json` | JSON Schema |

请求、响应、状态码和上传下载格式以运行版本的 OpenAPI 为准。Huma 展示业务接口的注册模板，前端在发出请求前[转换为命名空间地址](../../server/frontend/src/lib/workspace.ts)。[统一路由](../../server/internal/controller/cloud.go)负责处理这些地址。Client 本机接口使用单独的地址与登录凭据，见 [Client API](../client/api.md)。

## DTO 源码索引

| 要查的内容 | 源文件 |
|---|---|
| 每条接口使用的请求体、响应体、参数及状态码 | [openapi.go](../../server/internal/controller/openapi.go) |
| 登录、设备创建、重命名会话、回复 run 等 HTTP 请求体 | [api_types.go](../../server/internal/controller/api_types.go) |
| 会话、消息、用户、设备和 Agent 请求及响应 | [sdk/golang/types.go](../../sdk/golang/types.go) |
| 问题、正文版本、Update 及原消息引用 | [sdk/golang/items.go](../../sdk/golang/items.go) |
| 模块路由、图标和分类 | [路由与分类](../platform/routerService/readme.md) |
| 条目、智能体、设备和资产视图、筛选条件、导航配置 | [views.go](../../sdk/golang/views.go) |
| Run 明细、事件分页、Token 用量 | [runs.go](../../sdk/golang/runs.go)、[usage.go](../../sdk/golang/usage.go) |
| 附件和分页、资产和 Agent 版本、Server 升级 | [attachments.go](../../sdk/golang/attachments.go)、[assets.go](../../sdk/golang/assets.go)、[resources.go](../../sdk/golang/resources.go)、[upgrades.go](../../sdk/golang/upgrades.go) |
| 前端完整接口类型，按 HTTP 方法和路径或 `operationId` 查找 | [api/schema.ts](../../server/frontend/src/api/schema.ts) |
| 前端 HTTP 请求和具体用法 | [api/client.ts](../../server/frontend/src/api/client.ts)、[services/](../../server/frontend/src/services) |

例如 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages` 对应的业务处理器在路由表中绑定 `MessageRequest` 和 `Reply`。Go DTO 定义 JSON 字段，OpenAPI 从绑定生成接口定义，前端的 `api.POST` 从路径推导参数、请求体和回包。界面使用的常用类型别名见 [lib/types.ts](../../server/frontend/src/lib/types.ts)。

修改 Go DTO 或路由契约后，在 `server/frontend` 重新生成并提交 `src/api/schema.ts`。生成命令直接读取本地 Go 路由定义，无需连接正在运行的 Server。CI 运行 `api:check` 检查生成文件是否同步。

```bash
cd server/frontend
npm ci
npm run api:generate
npm run api:check
npm run build
```

OpenAPI 中的 WebSocket 条目描述 HTTP 握手。设备连接后的消息结构见 [执行协议](../../designs/v3/protocol.md)。

## 身份与鉴权

脚本使用 `Authorization: Bearer TOKEN`；网页登录后使用 cookie。

| 身份 | 适用范围 |
|---|---|
| 用户令牌 `ut_…` | 按用户权限管理资源、发送消息和读写文件；管理员可管理用户及代用户操作 |
| 输入／run 票据 `at1.…` | 仅由安全设备 WS 发放；准备期只读固定配置和源消息，accepted 后受 run、期限和会话关系限制 |

管理员可带 `X-Agentuse-User: USER_ID` 代指定用户操作。设备不能使用该头冒充用户；Agent 的协作操作必须携带已验证的执行来源，具体范围见 [conversation 权限](conversations.md#模式与嵌套)。

```bash
curl -H "Authorization: Bearer $AGENTUSE_TOKEN" \
  "$AGENTUSE_SERVER/api/me"
```

令牌只在可信客户端或网站后端保存。创建账号时必须提供邮箱。网页通过 `POST /api/login/email` 提交邮箱和密码，通过 `POST /api/logout` 退出。[邮箱邀请和首次登录](../platform/userService/readme.md#登录和凭据) · [Server CLI](cli.md#管理命令的地址与凭据)

## 资源授权

智能体、设备、资产、页面和设备端口的 [共享设置](../platform/permissionService/readme.md) 使用同一个接口。`{resource}` 取 `agents`、`devices`、`assets`、`pages` 或 `deviceports`。

- `GET /apis/agentuse.net/v1/namespaces/{namespace}/{resource}/{name}/access` 读取授权名单。
- `PUT` 同一路径，发送 `{"access":[{"subject":{"kind":"User","name":"alice"},"role":"user"}]}` 替换名单，发送 `{"access":[]}` 取消共享。
- 创建时默认仅所有者可用。`NamespaceMembers` 授权覆盖当前空间成员。普通资源的所有者和空间管理员可管理授权，端口授权和执行器使用范围仅设备登记人可以管理。

## 设备与执行器

`GET /apis/agentuse.net/v1/namespaces/{namespace}/devices` 的 `filters` 查询参数接受 URL 编码的 JSON 条件组，支持 `status`、`user_id`、`access`。例如 `[[{"field":"status","value":"online"},{"field":"access","value":"namespace"}]]` 匹配在线的共享设备。[视图服务](../platform/viewService/readme.md)

下表路径以 `/apis/agentuse.net/v1/namespaces/{namespace}` 为前缀。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/devices/{id}` | 读取可见设备详情，不返回注册凭据 |
| GET / POST | `/devices` | 列出设备 / 创建设备并返回私钥正文和注册命令 |
| GET / PUT | `/devices/{id}/access` | 读取或替换授权 |
| GET | `/devices/latest-release` | 查询最新正式 Client 版本 |
| POST | `/devices/{id}/upgrade` | 请求在线设备通过 WebSocket 开始升级，返回 202 和升级状态 |
| GET | `/devices/runtimes` | 按设备列出当前用户有权使用的执行器。仅返回设备 ID、名称、登记人 ID、在线状态和执行器名称、检测状态、使用范围 |
| PUT | `/devices/{id}/harnesses/{harness}` | 登记人设置 `{"scope":"private"}` 或 `{"scope":"namespace"}`，返回更新后的设备 |
| GET | `/deviceports` | 列出本人拥有或获授权的端口 |
| GET / PUT | `/deviceports/{id}/access` | 读取或替换端口授权 |
| GET | `/devices/{id}/ports` | 返回 `available` 和当前用户可见的 `ports` |
| POST | `/devices/{id}/ports` | 添加本机 HTTP 端口，默认启用 60 分钟且仅登记人可用 |
| GET | `/devices/{id}/ports/history` | 设备登记人读取最近 100 条操作，按事件 ID 倒序 |
| GET | `/conversations/{id}/ports` | 活动 Run 列出当前智能体在该会话及其直接子会话中可管理的端口 |
| POST | `/conversations/{id}/ports` | 活动 Run 在执行设备开启或续期私有预览 |
| POST | `/conversations/{id}/ports/{port_id}/close` | 活动 Run 关闭临时预览，协调者可跨设备关闭直接子会话的端口 |
| PUT | `/devices/{id}/ports/{port_id}` | 更新端口、名称、启用状态和访问范围 |
| DELETE | `/devices/{id}/ports/{port_id}` | 删除端口并撤销预览访问 |
| POST | `/devices/{id}/reset` | 撤销设备旧凭据并返回新私钥 |
| DELETE | `/devices/{id}` | 删除设备并断开连接 |
| GET | `/harnesses` | 读取设备上报的运行框架与可用性 |
| GET | `/harnesses/catalog` | 查看工作区自定义运行框架的版本历史及选定版本 |
| POST | `/harnesses/catalog` | 管理员在 multipart 字段 `file` 上传自定义框架 ZIP。同名已被其他工作区使用或由 Client 保留时返回 409 |
| PUT | `/harnesses/catalog/{id}/selection` | 管理员提交 `version_id`，选择新会话使用的框架版本 |
| GET | `/harnesses/versions/{version_id}/archive` | 下载指定版本的 ZIP |

创建设备或重置设备的响应包含 `setup_token`（OpenSSH Ed25519 私钥正文）、`setup_server_pin`（Server CA 指纹）及 `setup_command`（复制到目标终端执行的 Shell 命令）。命令用 `curl` 下载 `setup.sh`，通过 Bash 的 `TOKEN` 环境变量将私钥正文交给脚本。脚本会复用或安装 Client 和独立的 `agentuse-proxy`，通过标准输入将私钥交给 `agentuse register`，然后启动后台服务。`setup_command` 含设备私钥，应按私钥处理。这两个操作需要用户认证及相应权限，HTTP 和 HTTPS 均可使用。响应使用 `Cache-Control: no-store`。列表不包含私钥或注册命令。持有当前私钥即可再次导入同一设备，重置会撤销旧私钥和证书。

Client 通过安全 WS 提交 CSR 和当前连接的签名，领取设备证书。业务 HTTP 使用短期输入或 run 票据。旧 `POST /api/client/register` 和 `GET /api/client/me` 返回 426。设备配置顺序见 [快速开始](../client/cli.md#接入-server)。

创建设备时可传 `access`，用于授权读取设备信息和监控数据。编辑者还可修改设备名称。

每条 `harnesses[]` 记录的 `available` 表示本机检测结果，`scope` 默认 `private`，仅登记人可用。设为 `namespace` 后，本空间的所有成员都能将该执行器绑定到自己的智能体。更改使用范围须以登记人本人身份操作，不能由管理员代为设置。收回授权后，未派发的任务将等待重新授权。

设备列表和详情均返回 `hostname`（主机名）、`local_ip`（本地 IPv4 和 IPv6 地址数组）、`public_ipv4` 和 `public_ipv6`（各自的公网出口地址）。未获取到的主机名和公网地址返回空字符串，本地地址返回空数组。地址来自 Client 启动时的采集结果，详见[设备服务](../platform/deviceService/readme.md)。

历史指标使用 [PromQL 查询接口](../platform/metricService/readme.md)。在 `/apis/agentuse.net/v1/namespaces/{namespace}/metrics` 下，`GET /query` 支持 `query` 和可选的 `time`，`GET /query_range` 支持 `query`、`start`、`end`、`step`。也可使用 POST 表单。

设备资源的 `status.metrics` 对应 SDK 的 `Device.metrics`。`sampled_at` 是 Client 采样时的 Unix 秒数。`load.one/five/fifteen` 分别表示 1、5、15 分钟平均负载，`cpu.used_cores/total_cores` 表示已用和总逻辑核数，`memory`、`disk` 的 `used` 和 `total` 以字节计。`disk` 统计会话工作目录所在的文件系统。指标独立可选，缺失时不应按零处理。

设备列表的 `client_version` 来自设备最近一次连接上报。支持远程升级的在线设备具有 `client-upgrade-v1` 能力。升级请求针对最新正式版，设备重新上线并上报目标版本后，列表中的 `client_upgrade.status` 更新为 `succeeded`。

### 设备端口预览

```json
{"name":"开发服务","port":3000,"enabled":true,"access":[],"ttl_minutes":60}
```

新增和编辑都要求 `port` 为 1 到 65535 的整数。同一设备最多配置 32 个不同的端口。`name` 省略或留空时使用 `HTTP <端口号>`。更新时省略 `enabled`、`access` 会沿用已保存的值。只接受本机 HTTP 端口，支持 WebSocket。仅设备登记人可以新建、删除、更换目标或管理授权。端口禁止代为用户操作。重置凭据和删除设备都会清除端口配置。

- `ttl_minutes` 创建时默认 60，编辑时省略则沿用。设备登记人可指定 1 至 525600 分钟，显式传 0 表示永久开放。重新启用、修改时长或换端口会重新计时，改名和访问预览不会续期。`expires_at` 为 Unix 秒，启用时 0 表示永久。
- 会话端口接口只接受活动 Run 票据，`{id}` 必须是票据绑定的会话。开启请求使用 `{"port":7788,"name":"demo","ttl_minutes":60}`，时长限 1 至 1440 分钟。重复开启本会话同一智能体的端口会续期。返回的 `device_path` 指向设备详情，用户可在此打开预览。
- 历史事件含 `actor_type`（`human`、`ai`、`system`）、`action`、`user_id`、`agent_id`、`run_id`、`actor_device_id` 与 `actor_conversation_id`。`device_id`、`port_id`、`conversation_id` 和 `parent_conversation_id` 标识被操作的端口和所属会话。详见[端口生命周期](../platform/agentuse-proxy/readme.md)。
- 端口与设备独立授权。仅查看能读取活动端口信息，可使用能打开预览，可编辑可启停、改名和续期。
- `available` 表示 Server 已提供预览服务，`enabled` 表示用户设置，`online` 表示独立代理已登记对应端口。本机应用的可用性以实际请求为准。
- 登录用户从主站向 `POST /apis/agentuse.net/v1/namespaces/{namespace}/devices/proxy/previews/{port_id}/open` 提交表单即可打开预览。`url` 默认为主站的 `/proxy/<port_id>/`，配置独立预览域名后为 `https://<port_id>.<preview_domain>/`，首次访问需要通过主站签发票据。临时票据和浏览器会话不会写入 `device_ports`。

[预览模式、进程管理和访问控制](../platform/agentuse-proxy/readme.md)

## Agent 与固定版本

下表路径以 `/apis/agentuse.net/v1/namespaces/{namespace}` 为前缀。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET / POST | `/agents` | 列出 Agent / 创建身份及 v1 |
| GET / DELETE | `/agents/{id}` | 读取当前版本 / 软删除身份 |
| GET | `/agents/{id}/runs` | 按创建时间倒序读取最近 10 次运行摘要，包含历史版本和子会话 |
| GET / PUT | `/agents/{id}/access` | 读取或替换授权 |
| GET / POST | `/agents/{id}/versions` | 查看历史版本 / 发布固定配置 |
| GET | `/agents/{id}/versions/{version_id}` | 读取指定版本 |

`GET /apis/agentuse.net/v1/namespaces/{namespace}/agents` 可传入 URL 编码后的 `filters` 条件组，按创建人 `user_id`、使用范围 `access` 和执行器 `harness` 筛选。执行器只匹配查看者能读取的配置。保存、分享和更新条件见[视图服务](../platform/viewService/readme.md)。

创建 Agent 前，用 `GET /devices/runtimes` 选择有使用权限且 `available` 为真的执行器。以下请求让管理者和执行者使用同一台设备。

```json
{
  "id": "code-helper",
  "name": "写代码助手",
  "manager": {"device_id": "dev_替换为设备ID", "harness": "claudecode"},
  "executors": [{"device_id": "dev_替换为设备ID", "harness": "claudecode"}],
  "assets": [{"asset_id":"替换为资产ID","asset_version":1}]
}
```

创建时可指定 `access`。仅查看能读取目录信息，可使用能调用智能体，可编辑还可读取运行配置和历史、发布新版本。

发布时提交完整配置及 `base_version_id`，可修改名称、设备、执行器、模型、指令及固定资产版本。冲突返回 409，相同配置返回已有版本。 [Agent 服务设计](../platform/agentService/readme.md)

## 资产

资产列表的 `filters` 查询参数支持 `kind`、`owner` 和 `access`。例如 `[[{"field":"kind","value":"skill"}],[{"field":"access","value":"conversation"}]]` 匹配可读的技能或会话收录文件。[视图服务](../platform/viewService/readme.md)

以下接口使用工作区前缀 `/apis/agentuse.net/v1/namespaces/{namespace}`。

| 方法 | 路径 | 用途 |
|---|---|---|
| GET / POST | `/assets` | 列表 / 收录会话文件，提交 `kind=file`、`conversation_id` 和 `attachment_id` |
| POST | `/assets/upload` | 上传创建资产及 v1 |
| GET / DELETE | `/assets/{id}` | 读取当前资产 / 软删除 |
| GET / POST | `/assets/{id}/versions` | 查看历史 / 发布新版本 |
| GET | `/assets/{id}/versions/{version}` | 读取固定版本元数据 |
| GET | `/assets/{id}/versions/{version}/content` | 下载固定版本 |

上传使用 multipart 的 `file` 字段。创建时可传 `kind`（`file`、`skill`、`database` 或 `repository`）、`name`、`description`、`access`（JSON 数组字符串）。发布新版本只传 `file` 和正整数 `base_version`。指定版本时使用版本号。[资产服务](../platform/assetService/readme.md)

## Conversation、执行与文件

[问题和协作会话](issues.md)说明两个视图的使用方式。问题的生命周期、正文版本和动态 通过 `/apis/agentuse.net/v1/namespaces/{namespace}/items` 及其子路径操作。两个视图发送消息都使用 `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/messages`。

[Conversation 接口](conversations.md) 集中说明创建与列表、消息收件人、共享历史、轮次读取、取消、原生请求回复，以及嵌套协作。多 Agent 的请求示例见 [共享消息示例](conversations.md#多-agent-共享消息示例)。

附件上传、逐条消息选择文件、独立文件树和容量限制见 [对话文件](conversation-files.md)。AI 读写文件及按路径下载见 [Client context](../client/context.md)。

### 文件预览

会话附件和资产版本共用以下 GET 接口。将 `{ref}` 替换为 `/conversations/{id}/attachments/{attachment_id}` 或 `/assets/{id}/versions/{version}`，前面加上 `/apis/agentuse.net/v1/namespaces/{namespace}`。每次请求按原文件下载权限校验，使用同一固定版本。

| 路径 | 请求方式 | 返回 |
| --- | --- | --- |
| `{ref}/preview` | 先判断预览能力 | `can_preview`、`size_bytes` 和 `kind` 或 `reason` |
| `{ref}/preview/text` | `offset` 和 `limit` 按字节计，默认读取 64 KiB | `text` 和下一次的 `next_offset` |
| `{ref}/preview/zip` | `dir` 指定包内目录，`cursor` 和 `limit` 控制分页 | 直接子项 `entries` 和 `next_cursor` |
| `{ref}/preview/pdf` | 请求头 `Range: bytes=start-end`，最多 1 MiB | `206` 和对应的 PDF 字节，`Content-Range` 提供总长度 |

文本和 ZIP 的续读字段为 `null` 时结束。PDF 仅接受单个闭区间，起点超出文件时返回 `416`。详见[文件预览示例](../platform/fileService/readme.md#文件预览)。

## 用户管理

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/api/me` | 读取当前请求身份 |
| GET / POST | `/apis/agentuse.net/v1/namespaces/{namespace}/users` | 工作区管理员列出成员，或用邮箱创建账号并加入工作区 |
| POST | `/apis/agentuse.net/v1/namespaces/{namespace}/users/invitations` | 工作区管理员按邮箱邀请成员 |
| POST | `/apis/agentuse.net/v1/namespaces/{namespace}/users/{id}/token` | 实例管理员在有管理权限的工作区重置成员的 API 令牌 |

实例管理员还可以用 `POST /api/users` 在实例级创建账号。创建用户返回登录地址、一次性密码及 API 令牌。工作区邀请返回登录地址和一次性密码。重置 API 令牌后旧令牌立即失效。[CLI 用户管理](cli.md#user-create)

## WebSocket

`/api/client/ws` 用于 Client 连接和执行协议，Huma 文档描述握手，连接后的报文及恢复规则见 [通信协议](../../designs/v3/protocol.md)。网页通过 `/apis/agentuse.net/v1/namespaces/{namespace}/browser/ws` 接收变更提示，再以 HTTP 读取内容，见 [浏览器通知设计](../../designs/v3/server-browser.md)。

设备授权在 run 终态、固定期限到达或设备重置后失效；已受理输入不能退回准备期。历史文件由用户身份读取。WS 内层加密不保护独立 HTTP 下载；需要文件和访问令牌的链路保密时，部署 HTTPS。

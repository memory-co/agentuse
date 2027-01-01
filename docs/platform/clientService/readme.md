# clientService · 客户端服务

[English](readme.en.md)

> 按[统一部署设计](../agentuse/readme.md)，Client 是向上级建立连接的角色，管理 Profile、任务收发与 `agentuse client proxy`。同一实例可以同时开启 Server 接受下级连接。两种角色共用本机 Harness、Infra 和执行容量。本机 Server 直接登记自身节点，无需为自己创建 Profile。下文描述当前版本的镜像、配置和注册流程。

[节点服务](../nodeService/readme.md)管理节点身份与生命周期。Client 服务验证连接并维护执行框架。节点的主键是 `(namespace, id)`，其中 `id` 为规范化 SN。协议的 `deviceID` 使用节点上的 `client_id`，将不同 namespace 的任务投递到各自的连接。

Run 中使用 `context node report` 在执行节点下登记[进程或容器](../nodeService/readme.md)。父节点 Client 核验监听端口并为子节点转发请求，子节点无需再安装 Client 或新增 Profile。

## Client 容器镜像

构建流水线从同版本 Server 的分发目录提取 Linux Client 和端口代理，发布 `ghcr.io/memory-co/agentuse-client` 的 amd64 和 arm64 镜像，使用与 Server 相同的标签。发布版本另附 `agentuse-client-image-linux-<arch>.tar.gz`。镜像内含 Python 和内置 harnessctl 适配器，原生模型 CLI 需另外提供。

容器以 UID/GID 65532 运行，默认命令为 `agentuse daemon`。启动前需要已注册的 Profile。持久化时为每个 Client 单独挂载可写的 `/data`，保留 `/data/.agentuse/profiles` 的私密性。与其他容器协作时只共享工作目录，并将 CLI 入口只读挂到 `/opt/harness/bin`。同组容器可以通过回环地址通信，彼此的可执行文件不会自动共享。

[双容器验证示例](../../../test/e2e/client-pod/README.md) 用 `kubectl apply` 创建子节点，在容器启动后通过标准输入注册 Client，再验证两轮会话。

## 一个进程，多个 Profile

同一台主机只启动一次 `agentuse start` 或一个后台服务。每份 **Profile** 保存一个 Server、一个 namespace 和一套 Client 身份。一个进程可同时连接多个 Server，也可连接同一 Server 的不同 namespace。每条连接独立认证、重连和上报，共享本机执行容量。

`start` 和 `daemon` 在建立连接前争用同一把系统锁，切换用户目录、配置目录或本机页面端口不会绕过锁。Linux 使用网络命名空间内的抽象 Unix 套接字，容器独享网络时可各自运行一个 Client，使用宿主网络时与宿主共用锁。macOS 使用 `/tmp` 下的共享文件锁，Windows 使用全局命名互斥量。进程退出后系统释放锁。

### Client 目录结构

下图列出默认安装和运行时的主要路径。首次注册、启动本机页面和执行任务时会按需创建文件。

```text
~/.agentuse/
├── bin/
│   ├── agentuse
│   └── agentuse-proxy
├── setting.yaml
├── profiles/
│   ├── .node-sn             # 同一安装的多个 Profile 共用
│   ├── work.yaml
│   └── lab.yaml
├── harness/
├── workspace/
│   ├── local/
│   └── <endpoint-id>/<conversation-id>/
│       ├── workspace/
│       └── sessions/<session-id>/
├── ui.addr
└── ui.token
```

| 路径 | 谁读写、何时使用 |
| --- | --- |
| `bin/`、`harness/` | 安装脚本默认将 Client 和代理放在 `bin/`。内置适配器随 Client 发布，`harness/` 用于本机适配器包 |
| `setting.yaml` | 本机配置。启动时选择连接，配置托管端口、本机页面和执行目录 |
| `profiles/*.yaml` | 一份文件一条登记。注册时写入，Client 和代理读取。文件名去掉 `.yaml` 即为本机名称 |
| `workspace/` | 执行根目录。`local/` 用于本地调试，远端会话按连接标识和对话 ID 分开。对话下的 `workspace/` 保存工作文件，`sessions/` 保存执行记录 |
| `ui.addr`、`ui.token` | 本机页面地址和登录令牌，`agentuse ui` 读取。令牌仅供本机页面登录 |

`--config /opt/agentuse/profiles` 指向整个 Profile 目录。`setting.yaml` 和 `harness/` 随之移到它的上级目录。执行根目录由 `session.work_root` 单独指定。`ui.addr` 和 `ui.token` 仍在当前用户的 `~/.agentuse/` 下。

### 从登记到一份完整的 Profile

在目标 Server 的「节点」添加 Client。先写 `profiles/work.yaml`，再运行 `agentuse register --profile work`，按提示输入这条登记的 Ed25519 私钥正文。若文件还不存在，可直接执行 `agentuse register --profile work --server https://work.example.com`。首次通过 HTTP 登记且没有预置指纹 时，还要提供管理页给出的 `--server-pin`。

```yaml
server: https://work.example.com
namespace: default
```

注册时，Client 核验 Server 身份，再提交公钥和本次握手的签名。Server 按公钥指纹找到已授权的登记，返回 Client ID 和 namespace。校验通过后，Client 原子写入以下五个字段。

```yaml
server: https://work.example.com
namespace: default
client-id: dev_0123456789abcdef
server-fingerprint: <sha256-hex>
client-key-data: <base64-client-private-key-pem>
```

注册命令中的 `TOKEN` 是 Server 创建或重置登记时生成的 Ed25519 私钥正文，采用 OpenSSH 格式。`agentuse register` [导入私钥](../../../internal/securews/device_key.go)并转换为 PKCS#8 PEM，Base64 编码后写入 `client-key-data`。整个过程只需执行一次注册命令。

`server-fingerprint` 保存 AgentUse 通道 CA 的 SHA-256 十六进制指纹。首次信任来自注册命令的 `SERVER_PIN` 或已验证的 HTTPS 连接。[Profile](../../../internal/clientprofile/profile.go) 里只有私钥使用 Base64，指纹可以公开。仅有 Server 地址和 namespace 无法注册。

**拿到完整文件就能使用对应 Client 身份。** Base64 仅用于编码。Unix 文件权限为 `0600`，Windows 使用当前用户专属 ACL。请避免将文件写入日志、代码库或对话附件。若文件泄漏，在对应 Server 重置这条登记，重新注册并重启 Client。

### 选择连接与维护凭据

`setting.yaml` 的以下配置让 Client 同时连接 `work` 和 `lab`，只禁止 `lab` 启动托管端口代理。手动启动的代理可通过 `agentuse-proxy --profile work --forward web=3000` 复用同一份凭据。

```yaml
profiles: [work, lab]
disable_device_ports: [lab]
```

- **启动。** 省略 `profiles` 时连接所有已登记项，`profiles: [work]` 只连接 work，`profiles: []` 保留本地调试。Client 会校验目录中的全部 `*.yaml`，同一个规范化地址和 namespace 只能出现一次。只有地址、尚未完成登记的文件不会发起连接。
- **查看与改名。** `agentuse profile list` 显示本机选择，`agentuse status --profile work` 检查凭据。`agentuse profile rename work office` 同步修改两个列表中的名称。执行目录的连接标识取决于 Server 地址和 namespace，改名保留原会话。手动更改文件或改名后重启 Client 生效。
- **重连。** 每次重新核验 Server 指纹并签名。待注册密钥有效期 24 小时，成功注册后凭据持续有效，直到重置或删除。

## 1. 从登记到执行

[![同一个 Client 用 work.yaml 和 lab.yaml 分别连接两个 Server，共享本机执行容量。](./connections.svg)](./connections.svg)

1. **登记。** 用户在目标工作区创建设备。Server 保存工作区、所有者和公钥指纹，在创建或重置时返回含 Ed25519 私钥的注册命令。设备列表不返回私钥。
2. **连接。** Client 导入私钥，主动连接 `/api/client/ws`，签名证明持有私钥。Server 从设备身份确定工作区。认证后，Client 上报版本、能力和本机检测到的 Harness，并用心跳报告执行容量。
3. **执行。** 会话消息固定目标 Agent 的版本、设备和 Harness。Server 通过对应设备的连接投递，Client 调用本机 Harness 并上报事件和结果。公钥认证用于确认连接身份，读取执行上下文、附件等业务数据使用限于本次输入或 Run 的短期票据。[消息如何派发与记录 Run](../runService/readme.md)

## 2. 设备信息与执行器使用范围

**设备信息权限**控制谁能看到设备详情、网络地址和监控数据。编辑者还可修改设备名称。设备登记人和空间管理员可以管理设备信息权限、重置凭据、升级和删除设备。

**账号剩余额度**随设备信息权限展示。Client 在连接成功、安装、升级或重新启用执行器时查询，之后每 30 分钟与模型发现一起刷新。仅对声明了 [`usage`](../../../harnessctl/README.md#23-usage--查询账号剩余额度) 的适配器执行查询。模型与额度的结果独立处理，随同一轮心跳上报。额度不变也会刷新成功时间，查询失败保留旧值，明确的空列表清空旧值。每次 Run 的 Token 统计仍由执行结果提供。

设备详情按执行器展示各项剩余百分比、分组、名称和可选重置时间。设备离线、执行器不可用、超过 35 分钟没有成功刷新，或某项已到重置时间时，对应数据标为过期。仅有执行器使用权限的成员无法通过 `GET /devices/runtimes` 读取账号额度。

**执行器使用范围**由设备登记人逐项设置。Client 首次上报的执行器默认「仅自己可用」。选择「空间内公开」后，当前空间的所有成员都能用该执行器在这台机器上运行自己的智能体。设备信息权限、其他执行器和端口的授权保持不变。

例如，在一台设备上单独公开 Codex，保留 Claude 为私有。

```yaml
spec:
  harnesses:
    codex: namespace
    claude: private
```

[权限服务](../permissionService/readme.md)以 `node_harnesses.id` 为授权键。`private` 对应空授权，`namespace` 对应一条 `NamespaceMembers` 的 `user` 授权。重连、升级适配器和暂时未检测到执行器都保留设置。重置登记或删除设备会清除对应授权。新登记的执行器默认为私有。

发布智能体、提交消息和派发排队任务时会检查智能体所有者的执行器权限。改回私有后，其他成员的智能体不能再提交新任务，尚未派发的任务等待重新公开。已派发的任务继续执行。登记人仍可通过[共享智能体](../agentService/readme.md)提供服务。

`pending` 表示待注册，`online` 表示 Client 已连接，`offline` 表示已断开。设备离线时，已记录的 Run 保留真实状态。

### 注册时如何确定 SN

[Client 注册代码](../../../client/internal/machine/enrollment.go)在发送注册证明前确定 SN。一个安装目录中的多份 Profile 共用 `profiles/.node-sn`，各自保留独立的密钥。

1. **指定目标。** 已有节点先由所有者指定 `target_node_id` 或在节点详情绑定待注册项。注册时设置 `AGENTUSE_NODE_SN` 为该节点 ID。此变量优先于本地缓存，且不会覆盖缓存。受管 Docker、Podman 容器会自动获得此变量。
2. **读取本机缓存。** 在目录锁下读取 `.node-sn`。损坏或与运行环境类型冲突时中止注册，避免静默创建别的节点。
3. **识别容器。** [探测逻辑](../../../client/internal/machine/serial.go)检查环境、容器标记和 cgroup。可设置 `AGENTUSE_CONTAINER=1`。容器跳过宿主机固件和 `AGENTUSE_DEVICE_SN`，首次生成 `container-<uuid>`。需要保留身份时持久化 Profile 目录，多个独立容器不要共用这个目录。
4. **探测机器。** Linux 依次读取 DMI 和设备树，macOS 使用 ioreg，Windows 使用 BIOS 序列号。过滤占位符和无效值后，依次尝试 `AGENTUSE_DEVICE_SN` 和本地 UUID。首次选定的 SN 写入缓存，重启后继续使用。
5. **规范化。** [协议](../../../internal/protocol/node_sn.go)统一小写，将下划线转成短横线，并为普通机器加 `machine-` 前缀。例如 `ABC_123` 对应 `machine-abc-123`。规范化后冲突时会拒绝自动登记，需核实机器身份。

心跳只刷新观测信息。改变主机名、重新联网或更换 Profile 名称都不会修改节点 ID。

### 主机名、网络与资源

**主机名和 IP** 在设备列表和详情中显示，跟随设备的可见范围。主机名与设备名称分别保存。本地 IP 包含启用网卡上的 IPv4 和 IPv6 地址，列表只显示第一个地址和其余地址数量，详情列出所有地址。

启用远程连接的 Client 在启动时读取一次主机名和本地 IP，同时在后台分别查询公网 IPv4 和 IPv6。两项查询并行执行，每项按顺序尝试 ipify、icanhazip 和 ident.me 的对应地址，每次 HTTPS 请求最多等待 2 秒。每项查到首个有效地址即停止，失败的字段留空。使用 NAT 或代理时，显示的是外部服务看到的出口地址。

所有连接和重连共用进程内存中的结果。切换网络后，重启 Client 可重新采集。设备离线时保留最近上报的信息，重置设备会清空这些字段。

**资源使用情况**沿用设备的可见范围。启用远程连接时，Client 的[后台采样任务](../../../client/internal/service/run/device_metrics.go)每 10 秒更新一次，所有工作区连接共用同一份快照。心跳携带最近一次完成的采样，首份心跳可能尚无数据。采样不阻塞心跳，也不影响派发容量。

| 指标 | 计算方式 |
| --- | --- |
| 平均负载 | 操作系统报告的 1、5、15 分钟平均负载 |
| CPU | 采样窗口为 1 秒。整机忙碌比例乘以逻辑核数得到已用核数。例如 8 核设备忙碌 25% 时显示 2 / 8 核 |
| 内存 | 物理内存总量减去可用量，包含其他进程的用量 |
| 磁盘 | Client 会话工作目录所在文件系统的已用空间和总容量 |

Server 在更新 `last_seen_at` 时一并覆盖 `devices.metrics`，该字段只保留最新快照。历史采样由[指标服务](../metricService/readme.md)异步保存，设备详情可查看趋势。设备离线后可查看最后采样时间和用量，重置时清空。未上报的指标显示为「—」。

**Harness 是设备本机的执行接入**，例如 Codex、Claude 或 Pi。Client 检测并上报 `available`。内置框架随 Client 发版，设备只上报名称与可用性。自定义框架还会上报实际版本和 revision。派发需要连接在线、目标 Harness 已检测到且有权使用，能否接新任务还取决于 Client 上报的容量。设备详情显示检测结果。Server 设置展示工作区自定义框架目录和设备实际版本。管理员选用版本后，设备通过下次心跳响应接收选择，离线设备重连时同步。缺包时才建立下载连接。 [执行框架服务](../harnessService/readme.md)

重置会撤销原公钥，通过 `target_locked` 将新密钥的待注册记录锁定在原节点，禁止改绑。删除登记会解除 Client 绑定，节点仍保留。

**端口。** 登记人可以在节点详情配置[端口预览](../agentuse-proxy/readme.md)。Client 负责管理独立的 Proxy 进程，端口访问范围与设备使用范围相互独立。重置设备密钥会移除所有托管预览入口，保留规格声明的端口。

已受理的活动 Run 可在当前执行设备上开启私有临时端口，要求会话所有者与设备登记人一致。父会话协调者能查看、关闭自己创建的直接子会话所开的端口。Server 同时记录实际操作的 Run 和端口所属的父子会话。详见[端口生命周期](../agentuse-proxy/readme.md)。

## 3. 服务端身份与设备凭据

**Client 如何验证 Server。** [配置服务](../settingService/readme.md)在 `v2_settings` 的 `server.security` 保存 Server CA、通道身份和签名密钥。Client 在[握手](../../../internal/securews/channel.go)中核对固定指纹，验证通道证书和 Server 签名。Server 仍会续签自己的通道证书，沿用原 CA 时指纹不变。

**首次注册。** 添加 Client 只生成一条待注册记录。Server 只在创建或重置时返回私钥正文。Client 在受信通道中签名，证明绑定本次连接、主机名、SN、容器标志和指定的 namespace。仅知道 Server 地址和 SN 无法注册。

**事务。** Server 按指纹锁定待注册记录，校验有效期、namespace 和绑定目标。在同一事务内新建节点及自身路径，或绑定已授权的既有节点，然后删除待注册记录。失败回滚。响应丢失时，同一密钥和 SN 可重新签名取回登记结果。过期后须重置密钥。

**撤销。** 后续认证依据节点上的 `client_public_key_hash`。重置或删除使旧连接、旧任务票据和绑定旧公钥的语音通话失效。

## 4. 数据库表

以下是数据库 v2 中的核心表。点击表名可查看 Go 定义。

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`v2_node_pendings`](../../../server/internal/database/models/clients.go) | `client_public_key_hash` | 待注册凭据和目标，有效期 24 小时 |
| [`v2_nodes`](../../../server/internal/database/models/nodes.go) | `(namespace, id)` | 节点与已验证的 Client 绑定 |
| [`v2_node_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | 授权键 `id`、检测状态 `available`、自定义框架的发布版本和 `harness_revision`、模型目录 `models`、`default_model` 及额度快照 `usage` 和最后成功上报的 Unix 时间（秒）`usage_updated_at` |

[Go 服务层](../../../server/internal/service/nodequery/queries.go)在当前 namespace 内用 `UNION ALL` 合并已登记的 Client 和待注册记录，由调用方应用权限和列表筛选条件。身份校验和任务调度直接查询 `v2_nodes`，要求 `client_id` 和 `client_public_key_hash` 均非空。待注册凭据不能用于执行任务。

每次连接时，Client 重新上报完整能力列表，替换 `v2_nodes.capabilities`。上报空列表、重置密钥或解除绑定都会清空快照，心跳保留快照。调度时检查目标宿主是否支持 `node-docker` 或 `node-podman`。各执行框架的能力和模型列表仍保存在 `v2_node_harnesses`。端口、入口和操作记录见[节点存储](../nodeService/readme.md)。

## 5. 接口

列表支持通过 `filters` 按状态、登记人和使用范围组合筛选。设备详情沿用列表的读取权限。成员可以查看获授权的设备。[保存视图](../viewService/readme.md)

管理接口加前缀 `/apis/agentuse.net/v1/namespaces/{namespace}`。普通用户管理自己的设备，工作区管理员可管理该工作区内的设备。请求、响应和权限见 [Server API](../../server/api.md)。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。 使用业务格式创建时会返回一次性注册凭据。用 YAML 创建设备后，调用 `POST /devices/{name}/reset` 获取注册命令。

| 场景 | 方法与路径 |
| --- | --- |
| 读取设备详情 | `GET /devices/{id}` |
| 管理设备端口 | `GET /devices/{id}/ports`, `POST /devices/{id}/ports`, `PUT /devices/{id}/ports/{port_id}`, `DELETE /devices/{id}/ports/{port_id}` |
| 登记人查看记录 | `GET /devices/{id}/ports/history` |
| 活动 Run 管理预览 | `GET /conversations/{id}/ports`, `POST /conversations/{id}/ports`, `POST /conversations/{id}/ports/{port_id}/close` |
| 列出或登记设备 | `GET /devices`、`POST /devices` |
| 端口共享 | `GET /deviceports` 列出有权访问的端口。登记人用 `GET /deviceports/{id}/access` 和 `PUT /deviceports/{id}/access` 管理授权 |
| 管理共享 | `GET /devices/{id}/access`、`PUT /devices/{id}/access` |
| 重置凭据或删除设备 | `POST /devices/{id}/reset`、`DELETE /devices/{id}` |
| 读取执行器名称及可用设备 | `GET /harnesses`、`GET /devices/runtimes`。运行时列表随有使用权限的执行器返回已存储的模型列表和可为空的默认模型，设备离线也可读取。 |
| 设置执行器使用范围 | `PUT /devices/{id}/harnesses/{harness}`，请求体为 `{"scope":"private"}` 或 `{"scope":"namespace"}` |
| 查询正式版本和请求升级 | `GET /devices/latest-release`、`POST /devices/{id}/upgrade` |

使用资源名读取状态时，调用 `GET /devices/{name}/status` 或 `GET /devices/{name}/harnesses`。`{name}` 取自 `metadata.name`，默认把 `dev_` 前缀映射为 `dev-`。设备资源的 `status.sn` 展示最近有效的机器序列号或按登记生成的容器序列号。

设备通道使用 `GET /api/client/ws` 升级为 WebSocket，协议为 `agentuse-client/4`。首次注册、认证连接和执行上报均走这个通道。[安全通道与执行授权](../../../designs/v3/client-server-security.md)

## 相关文档

- [设备功能帮助](../../server/devices/schema/readme.md) · [Client 接入步骤](../../client/cli.md#接入-server)
- [工作空间服务](../workspaceService/readme.md) · [历史设计 · 设备](../../../designs/v3/server-device.md)

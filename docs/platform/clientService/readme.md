# clientService · 客户端服务

[English](readme.en.md)

[节点服务](../nodeService/readme.md)管理计算资源、承载关系和节点绑定。客户端服务管理每个 namespace 中的 Client 登记、证书、控制连接、心跳和执行框架上报。Server 通过 [`v2_clients.node_id`](../../../server/internal/database/models/clients.go) 将一条登记关联到节点。协议里的 `deviceID` 对应这条登记的 ID。端口发布的目标设计见[入口服务](../ingressService/readme.md)。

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
| `profiles/*.yaml` | 一份文件一条登记。注册与续签写入，Client 和代理读取。文件名去掉 `.yaml` 即为本机名称 |
| `workspace/` | 执行根目录。`local/` 用于本地调试，远端会话按连接标识和对话 ID 分开。对话下的 `workspace/` 保存工作文件，`sessions/` 保存执行记录 |
| `ui.addr`、`ui.token` | 本机页面地址和登录令牌，`agentuse ui` 读取。令牌仅供本机页面登录 |

`--config /opt/agentuse/profiles` 指向整个 Profile 目录。`setting.yaml` 和 `harness/` 随之移到它的上级目录。执行根目录由 `session.work_root` 单独指定。`ui.addr` 和 `ui.token` 仍在当前用户的 `~/.agentuse/` 下。

### 从登记到一份完整的 Profile

在目标 Server 的「节点 → Client 管理」添加 Client。先写 `profiles/work.yaml`，再运行 `agentuse register --profile work`，按提示输入这条登记的 Ed25519 私钥正文。若文件还不存在，可直接执行 `agentuse register --profile work --server https://work.example.com`。首次通过 HTTP 登记且没有预置 CA 时，还要提供管理页给出的 `--server-pin`。

```yaml
server: https://work.example.com
namespace: default
```

注册时，Client 校验 Server 身份、证明持有私钥，再核对 Server 返回的 Client ID、证书和 namespace。成功后，原文件会被原子替换为下面的结构。示例用占位符代替真实凭据。

```yaml
server: https://work.example.com
namespace: default
client-id: dev_0123456789abcdef
certificate-authority-data: <base64-ca-pem>
client-certificate-data: <base64-client-cert-pem>
client-key-data: <base64-client-private-key-pem>
```

注册命令里的 `TOKEN` 是 Server 在新增或重置登记时生成的 Ed25519 私钥，采用 OpenSSH 私钥正文格式。Server 在登记表中保存公钥指纹。**只需运行注册命令，三段凭据由 Client 自动填写。** 完整的 [Profile](../../../internal/clientprofile/profile.go) 使用六个顶层字段。`namespace` 省略时默认为 `default`。

| 写入字段 | 来源 |
| --- | --- |
| `certificate-authority-data` | [注册握手](../../../internal/securews/channel.go)返回的 AgentUse 通道 CA 公共证书。`SERVER_PIN` 是校验这份证书的 SHA-256 指纹。HTTPS 可通过受信任的 TLS 连接建立初始信任 |
| `client-certificate-data` | Client 发送证书签名请求（CSR）和签名，Server 核验登记的公钥指纹后[签发 Client 证书](../../../server/internal/service/client/certificates.go)，随 Client ID 和 namespace 返回 |
| `client-key-data` | Client [导入注册私钥](../../../internal/securews/device_key.go)，把同一把密钥转换成 PKCS#8 PEM。注册请求只发送 CSR 和签名等信息，私钥留在本机 |

三个字段均为 PEM 内容的 Base64 编码。`TOKEN` 采用另一种封装格式，不能直接复制到 `client-key-data`。请像保护私钥一样保护整条注册命令。

**拿到完整文件就能使用对应 Client 身份。** Base64 仅用于编码。Unix 文件权限为 `0600`，Windows 使用当前用户专属 ACL。请避免将文件写入日志、代码库或对话附件。若文件泄漏，在对应 Server 重置这条登记，重新注册并重启 Client。

### 选择连接与维护凭据

`setting.yaml` 的以下配置让 Client 同时连接 `work` 和 `lab`，只禁止 `lab` 启动托管端口代理。手动启动的代理可通过 `agentuse-proxy --profile work --forward web=3000` 复用同一份凭据。

```yaml
profiles: [work, lab]
disable_device_ports: [lab]
```

- **启动。** 省略 `profiles` 时连接所有已登记项，`profiles: [work]` 只连接 work，`profiles: []` 保留本地调试。Client 会校验目录中的全部 `*.yaml`，同一个规范化地址和 namespace 只能出现一次。只有地址、尚未完成登记的文件不会发起连接。
- **查看与改名。** `agentuse profile list` 显示本机选择，`agentuse status --profile work` 检查凭据。`agentuse profile rename work office` 同步修改两个列表中的名称。执行目录的连接标识取决于 Server 地址和 namespace，改名保留原会话。手动更改文件或改名后重启 Client 生效。
- **续签。** Client 证书有效期为 90 天。剩余不足 30 天时，在线连接会重连，在认证后使用原密钥申请新证书。[续签写回](../../../client/internal/service/endpoint/register.go)在目录锁下按连接标识重新查找文件，核对旧凭据后才替换，并用新证书重连。这样改名后仍能续签，旧连接也无法覆盖重新登记的密钥或恢复已删除的文件。
- **升级。** 新版只读取扁平格式。先把旧文件安全备份到扫描目录以外。若已有有效的内嵌凭据，将 `cluster` 和 `user` 下的字段移到顶层，再删除这两个分组即可。字段值保持不变，无需重新签发证书。若缺少凭据或证书已失效，请移走旧 YAML，再按[注册说明](../../client/cli.md)重新登记。

## 1. 从登记到执行

[![同一个 Client 用 work.yaml 和 lab.yaml 分别连接两个 Server，共享本机执行容量。](./connections.svg)](./connections.svg)

1. **登记。** 用户在目标工作区创建设备。Server 保存工作区、所有者和公钥指纹，在创建或重置时返回含 Ed25519 私钥的注册命令。设备列表不返回私钥。
2. **连接。** Client 导入私钥，主动连接 `/api/client/ws`，证明持有私钥并取得设备证书。Server 从设备身份确定工作区。认证后，Client 上报版本、能力和本机检测到的 Harness，并用心跳报告执行容量。
3. **执行。** 会话消息固定目标 Agent 的版本、设备和 Harness。Server 通过对应设备的连接投递，Client 调用本机 Harness 并上报事件和结果。设备证书用于连接身份，读取执行上下文、附件等业务数据使用限于本次输入或 Run 的短期票据。[消息如何派发与记录 Run](../runService/readme.md)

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

[权限服务](../permissionService/readme.md)以 `device_harnesses.id` 为授权键。`private` 对应空授权，`namespace` 对应一条 `NamespaceMembers` 的 `user` 授权。重连、升级适配器和暂时未检测到执行器都保留设置。重置登记或删除设备会清除对应授权。新登记的执行器默认为私有。

发布智能体、提交消息和派发排队任务时会检查智能体所有者的执行器权限。改回私有后，其他成员的智能体不能再提交新任务，尚未派发的任务等待重新公开。已派发的任务继续执行。登记人仍可通过[共享智能体](../agentService/readme.md)提供服务。

`pending` 表示待注册，`online` 表示 Client 已连接，`offline` 表示已断开。设备离线时，已记录的 Run 保留真实状态。

### 设备序列号（SN）如何确定

同一台主机上运行两个 Client 容器时，即使它们都能读取同一个宿主机序列号，也要能独立登记、下发任务和重置凭据。**每个副本单独创建设备，独立保存凭据。** 同一 Server 内，`v2_clients.id` 的主键约束保证每条登记都有唯一的 `metadata.uid`。按设备关联数据时使用完整 UID。跨 Server 汇总时再带上 ServerID。

| 层次 | 如何筛选 | 结果 |
| --- | --- | --- |
| 1. 判断 Client 运行环境 | 启用远程连接时，先检查 `AGENTUSE_CONTAINER=1` 和容器运行时标志 | 命中时走第 2 层，跳过第 3、4 层。其余走第 3 层 |
| 2. 容器隔离 | 不读取宿主机固件，也不采用 `AGENTUSE_DEVICE_SN`。Client 心跳带 `containerized: true` | Server 忽略随包传来的 SN，取当前已认证的设备 UID，生成 `container:<完整 UID>` |
| 3. 机器采集 | Linux 依次读 `/sys/class/dmi/id/product_serial`、`/sys/firmware/devicetree/base/serial-number`、`/proc/device-tree/serial-number`。macOS 从 ioreg 取 `IOPlatformSerialNumber`。Windows 查 `Win32_BIOS.SerialNumber` | 使用 Client 当前权限。每个候选先校验，取第一个有效值。物理机和虚拟机共用这套规则 |
| 4. 机器补录 | 自动采集无有效值时，尝试 Client 服务环境变量 `AGENTUSE_DEVICE_SN`，只填真实机器序列号 | 仍无有效值就留空。主机名、IP、MAC、磁盘号和 `machine-id` 都可能重复或变化，不用它们补造 SN |
| 5. 校验并保存 | Server 校验机器上报，保留 `container:` 前缀供 Server 专用。首次心跳可早于后台采集，后续心跳补报 | `v2_clients.sn` 保存最近的有效值，设备详情和[操作平面](../cloudNativeControlPlane/readme.md)的 `status.sn` 按设备权限展示。空值、无效值不会清掉历史值。重置凭据时清空，重新连接后再获取 |

[校验规则](../../../internal/protocol/device.go)去除首尾空白，设备树数据还会去掉末尾的 NUL。拒绝空串、超过 128 字节、非法 UTF-8、控制字符、全零或全 F 等无效值，以及 `Unknown`、`System Serial Number`、`To be filled by O.E.M.` 等占位符。校验能过滤坏值，无法保证厂商不会重复发号。两台克隆 VM 即使 SN 相同，也保留两条登记。`sn` 不设唯一约束，不能据此自动合并节点、绑定凭据或接管连接。[云资源发现](../nodeService/readme.md)按命名空间和云资源身份去重。

#### 同一台宿主机上的容器

[Client 环境检测](../../../client/internal/service/run/serial.go)识别 Docker 的 `/.dockerenv`、Podman 的 `/run/.containerenv`、systemd 容器标记、Kubernetes 服务环境变量或 ServiceAccount 挂载、常见 Linux cgroup 路径，以及 `container` 和 Windows 容器环境变量。精简镜像、关闭 ServiceAccount 挂载或隔离 cgroup 后，标志可能全部不可见。**建议在容器部署模板中显式设置 `AGENTUSE_CONTAINER=1`**，不需要向容器挂载宿主机 DMI 或授予特权。

| 场景 | 登记 UID（示例简写） | Server 生成的 SN |
| --- | --- | --- |
| 宿主机上第一个容器 | `dev_a1` | `container:dev_a1` |
| 同镜像启动第二个容器，独立登记 | `dev_b2` | `container:dev_b2` |
| 第一个容器重建，恢复自己的凭据 | `dev_a1` | `container:dev_a1` |
| 删除登记后新建，复用同一个容器名 | `dev_c3` | `container:dev_c3` |

容器 SN 在同一 Server 的不同登记间唯一，生命周期跟随登记。一个 Client 接入多个 namespace 时，每条登记各有一个容器 SN。不要把已登记的凭据打进镜像，也不要让不同副本共用同一份 Client 状态目录。复制私钥会让两个进程以同一身份连接，Server 无法仅凭心跳把它们区分开。此时应重置泄露的凭据，并为每个副本重新分配独立凭据。

#### 排查机器 SN 为空

在 Linux 上用运行 Client 的账号执行 `test -r /sys/class/dmi/id/product_serial && echo readable || echo unavailable`，无需打印序列号。该文件可能仅 root 可读。检查启动日志中的 `device SN unavailable`，区分文件缺失、权限不足和厂商占位值。采集每个进程只执行一次，修正权限或配置后重启 Client，等待下一次心跳。启动诊断不记录序列号原文。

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

**重置和删除**都会撤销旧证书并断开连接。重置保留设备 ID，替换公钥指纹并增加凭据代次，需要 Client 重新登记。删除移除设备及其 Harness 和能力记录，历史 Agent 版本仍指向旧设备。更换执行设备时需发布新的 Agent 版本。[智能体服务](../agentService/readme.md)

**端口。** 设备登记人可以在设备页配置[设备端口](../agentuse-proxy/readme.md)。Client 负责管理独立的 Proxy 进程，端口访问范围与设备使用范围相互独立。重置设备密钥会移除全部托管端口。

已受理的活动 Run 可在当前执行设备上开启私有临时端口，要求会话所有者与设备登记人一致。父会话协调者能查看、关闭自己创建的直接子会话所开的端口。Server 同时记录实际操作的 Run 和端口所属的父子会话。详见[端口生命周期](../agentuse-proxy/readme.md)。

## 3. 服务端身份与设备凭据

**设备信任的是 Server 的 CA。** 首次登记时，Client 校验注册命令中的 CA 指纹并保存这份信任。之后重连时，Client 核对 `ServerID` 并验证由该 CA 签发的通道证书。Server 校验设备提交的证书，并按数据库中的设备 ID、公钥指纹、凭据代次、有效期和吊销状态决定是否接受连接。设备自己的私钥在登记后由 Client 保管。 [首次接入与认证](../../../designs/v3/client-server-security.md)

配置服务在 `v2_settings` 的 `server.security` 中保存实例共用的设备 CA、通道身份和签名密钥。客户端服务在 `v2_device_certificates` 中按登记身份管理证书签发和吊销。 [配置服务](../settingService/readme.md)

Server 重启、升级或重建 Pod 时，从同一个数据库加载安全材料。通道证书到期前会用原 CA 续签，`ServerID` 取自原 CA 的指纹。WebSocket 中断后，证书仍有效且未被吊销的设备能自动重连。重连会重新上报在线状态和执行容量。

导入 v1 数据时保留设备登记、证书和凭据代次。请沿用原安全密钥。见[迁移说明](../../server/database.md#结构版本)。

## 4. 数据库表

以下是数据库 v2 中的核心表。点击表名可查看 Go 定义。

| 表 | 主键与关联 | 职责 |
| --- | --- | --- |
| [`v2_clients`](../../../server/internal/database/models/clients.go) | `id`，关联 `namespace`、`user_id` | 登记身份、`public_key_hash`、`credential_generation`、连接状态、主机名、IP 和 Client 版本 |
| [`v2_device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`，关联 `device_id` | 证书代次、有效期与撤销记录 |
| [`v2_device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | 授权键 `id`、检测状态 `available`、自定义框架的发布版本和 `harness_revision`、模型目录 `models`、`default_model` 及额度快照 `usage` 和最后成功上报的 Unix 时间（秒）`usage_updated_at` |
| [`v2_device_ports`](../../../server/internal/database/models/device_ports.go) | `id`，`(device_id, port)` 唯一 | 工作区、HTTP 端口号、名称、启用状态、时间戳、有效期、到期时间、所属会话与父会话 |
| [`v2_device_port_events`](../../../server/internal/database/models/device_ports.go) | `id` | 动作、操作身份、Run、执行设备、目标设备、父子会话和端口快照 |
| [`v2_device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Client 声明的设备级能力，例如远程升级 |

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

设备通道使用 `GET /api/client/ws` 升级为 WebSocket，协议为 `agentuse-client/3`。首次注册、认证连接、证书续签和执行上报均走这个通道。[安全通道与执行授权](../../../designs/v3/client-server-security.md)

## 相关文档

- [设备功能帮助](../../server/devices/schema/readme.md) · [Client 接入步骤](../../client/cli.md#接入-server)
- [工作空间服务](../workspaceService/readme.md) · [历史设计 · 设备](../../../designs/v3/server-device.md)

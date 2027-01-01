# AgentUse 统一程序与级联部署

[English](readme.en.md)

> Server 与 Client 使用一个程序和镜像。[端口代理](../agentuse-proxy/readme.md)保留独立程序。下文的跨多级任务转发和预览中继仍是设计目标。

## 一台机器上运行什么

安装一次 AgentUse，运行一次 `agentuse start`。**Server 和 Client 是可以同时开启的角色，Harness 和 Infra 是两个角色共用的本机执行能力。** 每个 Server 启动后都有一个代表自身运行环境的 Node。想在本机跑 Claude Code，只需启用 Harness 并授权使用，无须把本机注册到自己。

| 模块 | 负责什么 | 一次请求中的例子 |
| --- | --- | --- |
| `server` | Web UI、API、业务存储、调度、下级接入和 Ingress | 受理任务，决定交给哪个节点，记录 Run |
| `client` | 向上级注册、维护 Profile 和连接、收发任务与结果、管理 Proxy | 收到任务，调用本机执行能力，回传事件 |
| `harness` | 发现 CLI 和模型、管理原生 Session、执行和恢复任务 | 调用 Claude Code，在本次执行中提供 Context |
| `infra` | 发现适配器、校验授权、盘点和操作基础设施 | 在选定节点的 Docker Engine 上创建容器组 |

同一进程内的 Client 通过回环 WebSocket 接入本机 Server，所有 Profile 共享并发额度。只启用 Client 的机器无需启动业务数据库和调度器。只提供服务时，设置 `profiles: []` 即可关闭本机执行。

## 启动规则

所有场景都运行 `agentuse start`。首次初始化时，空目录默认启用 Server。先注册上级再启动则默认只运行执行端。开关写入 `~/.agentuse/setting.yaml` 后，增删 Profile 不会改变已保存的 `server.enabled`。使用 `agentuse server enable` 或 `agentuse server disable` 修改开关，运行 `agentuse restart` 生效。

| 用法 | server.enabled | profiles |
| --- | --- | --- |
| 本机服务和本机执行 | true | [self] |
| 只提供服务 | true | [] |
| 只连接上级 | false | [work] |
| 本机执行并连接上级 | true | [self, work] |

省略 `profiles` 时连接全部已注册项。关闭 Server 会自动跳过 `self`。无需额外的 Client 开关。原有数据库、存储等 Server 启动参数仍在 `settings.yaml`。安装和升级只分发统一程序和独立端口代理。容器通过替换镜像升级。

## 一个命令入口

`agentuse --help` 按基础管理、服务角色、执行能力列出全貌。子命令用 `--help` 继续查看。程序按显式子命令分发，安装包只需提供 `agentuse`，无需按可执行文件名选择行为。

```text
agentuse
├── start / stop / restart / status / config / upgrade / version
├── server
│   ├── enable / disable / status
│   └── login / user / database
├── client
│   ├── status / register
│   ├── profile / ui / conversation / page
│   └── proxy
│       └── start / stop / status
├── harness
│   ├── list / models / install / usage
│   ├── init / send / status / cancel / reply
│   └── context
│       ├── status / enter
│       ├── conversation / attachment / item / page
│       └── node / port
└── infra
    ├── info / capabilities / verify / regions
    └── list / get / apply / start / restart / stop / delete
```

| 要做的事 | 命令 |
| --- | --- |
| 将本机接入上级 | `agentuse client register --profile work` |
| 查看上级配置与代理状态 | `agentuse client profile list`、`agentuse client proxy status` |
| 检查本机模型与基础设施能力 | `agentuse harness models codex`、`agentuse infra capabilities local` |
| 进入已授权的本机执行上下文 | `agentuse harness context --run <run-id> enter` |
| AI 查看可用执行者 | `agentuse harness context conversation executors` |
| 查看本机 Server 的用户 | `agentuse server user list` |

[执行器协议](../harnessctl/readme.md)和[基础设施适配器](../infractl/readme.md)保留内部名称 `harnessctl`、`infractl`。两个角色复用同一份实现、版本和能力说明。业务资源继续使用现有 [Kubernetes 风格 API](../cloudNativeControlPlane/readme.md) 和 kubectl。

## 一份 Docker 镜像，多种部署

官方镜像以 `agentuse` 为入口，默认命令为 `start`。同一版本的中心、执行机和中继使用同一个镜像。单机可在一个容器中开启两个角色，分机部署则在各自的机器上启动独立容器。每个实例独占持久化目录，避免复制节点身份和注册密钥。

| 场景 | Server | Profiles | Harness | Infra |
| --- | --- | --- | --- | --- |
| 只管理下级的中心 | 开 | [] | 关 | 关 |
| 独立开发环境 | 开 | [self] | 开 | 按需 |
| 接收上级任务的执行机 | 关 | [work] | 开 | 按需 |
| 只向上级提供基础设施 | 关 | [work] | 关 | 开 |
| 同时管理下级、连接上级 | 开 | [self, work] | 按需 | 按需 |

下面是中继实例的目标 `~/.agentuse/setting.yaml`。它连接 `work`，同时接受下级接入。对外使用时须配置可信的 HTTPS 入口。

```yaml
server:
  enabled: true
  listen: 0.0.0.0:8080
profiles: [self, work]
harness:
  enabled: true
infra:
  enabled: false
```

```bash
# AGENTUSE_IMAGE 指向统一镜像的固定版本，目录已放入配置和已注册的 Profile
docker run -d --name agentuse -p 127.0.0.1:8080:8080 \
  -v "$PWD/agentuse-data:/data/.agentuse" "$AGENTUSE_IMAGE"
```

- `profiles/work.yaml` 保存上级地址、namespace、注册身份和信任材料。只有地址和 namespace 无法注册。由 `profiles` 选择连接，每个 Profile 独立认证和重连。详见 [Client 服务](../clientService/readme.md)。
- `harness.enabled` 与 `infra.enabled` 允许使用本机能力。启动时还要检测依赖和权限。外部模型 CLI、云 SDK 和 Docker 引擎按需提供。容器之间共享网络不会共享可执行文件，单独打包的 CLI 需要可访问的入口。
- 持久化目录保存身份、业务数据和执行状态。只将任务需要的文件交给执行环境，隔离管理凭据、数据库和引擎套接字。

## Server 启动即管理自身

[节点服务](../nodeService/readme.md)在业务库和默认 namespace 就绪后、恢复渠道和接受调度前，按本机规范化 SN 登记或恢复自身节点。节点页标记「本机 · Server」。原生部署显示 `machine`，Docker 部署显示当前 `container`，容器不冒用宿主机身份。

Server 自动维护保留的 `profiles/self.yaml`，写入本机实际端口、指纹和私钥。Client 用普通 WebSocket 协议连接 `127.0.0.1`，无需手工注册。主监听地址不接受 IPv4 回环连接时，额外绑定仅本机可达的回环端口。只连本机时跳过公网 IP 探测。

## 一次跨三级的任务和预览

假设 A 是团队入口，B 在内网同时开启两个角色，C 是开发机。箭头表示主动建连方向，消息和数据可以双向传递。

```text
A Server  ←──  B Client  │  B Server  ←──  C Client
                         │                    ├── Harness → Claude Code
                   同一个 AgentUse             └── Proxy   → 127.0.0.1:3000
```

1. **接入。** C 向 B 注册，B 向 A 注册。B 显式向 A 开放可用的下级资源。A 可以指定获准访问的 C。B 的其他下级和其他 Profile 默认不可见。每一跳校验本地授权。
2. **派发。** A 管理 Conversation 和派发记录。B 转发给 C。C 的 Harness 受理后，A 记录实际 Run。B 不复制整份业务库。A 断开时 B 仍可处理自己发起的任务。
3. **交付。** C 上的 AI 使用下面的命令登记预览进程，再用返回的节点 ID 申请入口。Context 沿原任务路径回到 A，保留来源实例、namespace、Run、智能体、协调者和执行者对话标识。操作按 AI 记录。
4. **访问。** A 的 [Ingress](../ingressService/readme.md)验证访问者和有效期。B 按获准的映射接续两段隧道，C 的 [Client Proxy](../agentuse-proxy/readme.md)拨号到已登记的回环端口。预览流量与任务控制消息分开。
5. **回收。** Run 结束后预览可继续使用，默认 60 分钟。协调者可提前关闭获授权的子会话预览。撤销或到期时停止转发，重连时重新校验。

```bash
agentuse harness context node report --type process --pid "$PID" --name demo
# NODE_ID 取自上一条命令返回的 node_id
agentuse harness context port open 3000 --node "$NODE_ID" --ttl 60
```

**连接图和资源树分开维护。** B 转发 C 的消息不意味着 B 承载了 C。转发按来源实例和授权路径寻址，拒绝经过同一实例的循环路径。断线时撤销失效路由，保留原派发标识。恢复后先核对受理和终态，避免重复执行或重复创建云资源。

## 验收场景

- 同一镜像分别以中心、执行机和中继配置启动。纯 Client 无业务库，本机 Server 无上级也能使用已授权的 Harness。
- 重启或保留数据卷重建容器，节点 ID 和渠道归属保持不变。双角色只占一份本机执行容量。
- 在 A 通过 B 调度 C，打开、访问并关闭预览。另一 Profile 无法复用该入口或读取其附件。
- B 与 A 断连后，B 的本地任务继续运行。重连不重复派发，不恢复已过期的预览。

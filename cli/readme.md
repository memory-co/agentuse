# AgentUse CLI、Hub 与 Server

> 设计草案。本文使用拟议的 Podman 风格命令。当前版本的启动方式见[命令入口](../cmd/agentuse/main.go)和[统一程序说明](../docs/platform/agentuse/readme.md)。

**AgentUse CLI 无需守护进程。Hub 和 Server 是两个独立、可选的工作负载。** 需要托管下级 AgentUse 时启动 Hub，需要 Web UI、业务 API 和调度时启动 Server。用户可以直接暴露 Hub，也可以让 Server 反向代理到 Hub。两种接入方式使用相同的 Hub 进程和注册协议。

## 从本机执行到级联

### 只运行本机负载

在仓库根目录启动一个文档预览进程，只需本机安装 Python 3。

```sh
agentuse run -d --provider process --name docs -- python3 -m http.server 9000 --bind 127.0.0.1 --directory docs
agentuse ps
agentuse inspect docs
agentuse logs docs
```

CLI 返回后，只有 Python 继续运行。安装、配置 Profile、查询本地状态或启动普通负载都不会隐式拉起 Hub、Server 或后台监控程序。

### 直接接入 Hub

```sh
agentuse run -d --provider process --name hub -- agentuse hub serve
agentuse logs hub
```

```text
下级 AgentUse B ── WebSocket ──▶ A 的 Hub
下级 AgentUse C ── WebSocket ──▶ A 的 Hub
```

A 只启动 Hub 就可以接受 B、C 注册，验证对端身份、维护连接、接收授权发布的资源并转发操作。直连时由 Hub 提供可达的安全入口。注册关系属于宿主 AgentUse，独立于 Server 业务库和 Namespace。关联的下级无需为此运行 Server。

### 复用 Server 的公网入口

在同一台机器上保留 Hub，再独立启动 Server。

```sh
agentuse run -d --provider process --name server -- agentuse server serve
agentuse ps
```

```text
下级 AgentUse B ── WSS ──▶ Server 的 /hub/ ── 回环 WebSocket ──▶ Hub
浏览器          ── HTTPS ─▶ Server 的 Web UI 和业务 API
```

示例采用 `wss://work.example.com/hub/`。用户显式配置 Server 将该路径下的注册请求和 WebSocket 升级请求转发给 Hub。两者在同一网络命名空间时，Hub 可以只监听 `127.0.0.1`。分容器部署时使用受限的内部网络地址。对外只需暴露 Server 的 HTTPS 端口。

**Server 仅代理 Hub 协议流量。** Hub 负责对端认证、注册、连接状态和资源授权。代理需支持双向长连接，不能因为上游请求来自回环地址就跳过 Hub 鉴权。Server 不加载 Hub 实例，不自动启动或停止 Hub，也不为下级重复建立一份注册记录。

## 两个进程的生命周期

`hub` 和 `server` 是用户给负载起的名字。`run` 创建新负载，`start` 启动已存在的负载。它们分别拥有自己的进程、日志和退出状态。

| 操作 | 影响 |
| --- | --- |
| 只启动 Server | 本地资源和业务功能可用。未配置 Hub 代理时不开放级联入口 |
| `agentuse stop server` | Web UI 和代理入口停止。经过代理的连接断开，直连 Hub 的连接继续工作 |
| `agentuse start server` | 代理入口恢复，下级按原 Profile 重连到同一个 Hub，无需重新注册 |
| `agentuse stop hub` | 直连和代理连接均断开。已配置的代理入口对新请求返回 503，Server 本地功能和独立工作负载继续运行 |
| `agentuse start hub` | Hub 从本机持久化记录恢复信任关系。下级重连并同步状态后，相关资源恢复可达 |

同一个下级改从 Server 代理入口连接时，Hub 按已验证的对端身份识别它。入口地址、Server 实例和业务 Namespace 都不参与对端身份判定。

## 资源管理和业务授权

宿主 AgentUse 负责负载管理。CLI 和 Server 都通过宿主提供的资源接口列举可用负载。Hub 在线时，列表可包含下级共享的资源。Hub 不可用时，查询应标明远端资源不可达，保留可用的本地结果。

例如 B 向 A 共享了 `worker`。A 运行 Hub 后，本机用户可在 `agentuse ps` 里看到获准使用的 `worker`。A 再启动 Server 后，可以把它分配给业务空间 `production` 和 `development`。B 只向 A 注册一次。Server 只能在宿主授予的范围内分配权限，两个空间的用户仍需分别通过业务授权。

- **管理有层级。** 资源记录管理者和 Provider，操作按归属转发。下级保留对其共享资源的最终控制权。
- **使用是平面。** 用户从授权列表直接选择目标。Hub 的级联关系和 Server 的业务 Namespace 相互独立。
- **进程与节点分开记录。** 本地启动负载无需先在业务库创建 Node。Server 启动后按 SN 识别自身所在的主机或容器，重启不因 PID 变化重复登记。详见[节点服务](../docs/platform/nodeService/readme.md)。

## 本地执行约定

- `run` 默认在前台等待程序结束并返回退出码。进程模式下，`--` 后的参数直接传给目标程序。`-d` 将输出重定向到日志文件，确认程序启动后 CLI 即退出。进程已启动和服务已就绪分别显示。
- 在当前用户的私有目录记录名称、运行标识、PID、启动时间和日志位置。按名称加锁，避免重复启动。记录中不保存完整环境变量、密钥或一次性凭据。
- `ps` 和 `inspect` 在调用时核对进程身份。`ps -a` 包含已结束的记录。无法取回退出码时显示“未知”。`logs` 读取本地日志，不依赖 Hub 或 Server。
- `stop` 核对进程身份后请求正常退出。PID 被复用或身份无法确认时拒绝发送信号。`rm` 只清理确认已停止的进程记录和日志，保留应用数据。需要持续监督时可用 systemd 等外部服务管理器。
- 容器通过 [infractl](../docs/platform/infractl/readme.md) 复用已有工具。现有 `local` 适配器调用 Docker CLI，后续接入 Podman CLI。创建时记录引擎和连接目标，后续操作沿用同一目标。没有容器引擎也可以启动普通进程、Hub 和 Server。

## 验收条件

- 从空目录启动 `docs`，关闭终端后仍能预览文档，系统中没有本次操作遗留的 AgentUse 进程。
- 从未启动过 Server，仅启动 Hub 即可完成下级注册和资源发现，无需创建 Namespace。
- 启动 Server 并配置代理后，可分别查看 Hub 和 Server 的 PID 与日志。通过直连和代理接入的下级遵守同一套 Hub 鉴权规则。
- 重启 Server，Hub 和 `docs` 的 PID 不变，直连下级保持在线。代理下级重连后不新增注册记录。
- 停止 Hub，代理入口报告不可用，Server 本地查询正常。重启 Hub 后验证下级资源恢复可达。
- 模拟普通进程异常退出和 PID 复用，确认不会误报成功退出或停止其他程序。

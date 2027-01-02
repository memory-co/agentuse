# AgentUse CLI 与本地进程管理

> 设计草案。当前版本已有 [`agentuse start` 等实例命令](../cmd/agentuse/main.go)。下文的 `agentuse process`、`-d` 和常驻行为是目标设计。

**AgentUse 是无守护进程的本地 CLI。Server 是它可以启动和管理的一个可选进程。** 一台机器可以从未运行过 Server，照常使用本地命令。安装、配置 Profile、运行工作负载和查询状态都不会隐式启动 Server。

## 先用 CLI，按需启动 Server

假设从仓库根目录预览文档。只要本机有 Python 3，下面的操作就能独立完成。

```sh
agentuse process run -d --name docs -- python3 -m http.server 9000 --bind 127.0.0.1 --directory docs
agentuse process list
agentuse process inspect docs
agentuse process logs docs
```

每次调用结束后，CLI 退出。此时只有用户要求启动的 Python 程序继续运行。AgentUse 不在后台轮询，也不为每个进程留下一个监控程序。

需要 Web UI、API 或任务调度时，再用相同的方式启动 Server。以下示例使用启用了 Server 的默认配置。

```sh
agentuse process run -d --name server -- agentuse start
agentuse process list               # docs 和 server 都在运行
agentuse process logs server
agentuse process stop server
agentuse process list               # docs 仍在运行
agentuse process stop docs
agentuse process rm docs
```

`server` 是示例中的进程名。真正提供服务的是 `--` 后的前台程序 `agentuse start`。本地进程管理只负责启动、记录、查询和停止目标程序，无需理解 Web、调度或业务数据。

| 操作 | 命令返回后仍在运行的程序 |
| --- | --- |
| 安装、查看配置、查询本地状态 | 不新增任何常驻进程 |
| 后台启动 `docs` | Python |
| 再后台启动 `server` | Python 和 AgentUse Server |
| 停止 `server` | Python |
| 停止 `docs` | 示例启动的进程全部退出 |

## 本地命令如何工作

本地 CLI 直接访问操作系统、当前用户的运行记录和已有工具。它不需要 Server API、业务数据库、Namespace 或已注册的 Profile。远程资源和服务端业务仍需要相应的服务在线。

```text
agentuse CLI（按次执行）
├── process   操作系统进程、本地记录和日志
├── harness   调用本机已安装的智能体 CLI
└── infra     调用已有的 Docker、Podman 等工具
```

- **启动。** `process run` 默认在前台等待目标程序结束并返回退出码。`-d` 将标准输出和错误输出直接重定向到日志文件，启动成功后 CLI 即退出。目标程序以当前用户身份运行，`--` 后的参数直接传给它。
- **记录。** 在当前用户的私有目录保存进程名、运行标识、PID、启动时间和日志位置。按进程名加锁，避免并发启动同名进程。记录中不保存完整环境变量或密钥。
- **查询。** `list` 和 `inspect` 在调用时核对操作系统中的进程身份。`list --all` 也显示已结束的记录。普通后台进程退出后可能无法取回退出码，缺失时显示“未知”。`logs` 直接读取本地文件。
- **停止。** `stop` 核对进程身份后请求正常退出。PID 已被复用或身份无法确认时拒绝发送信号。`rm` 只清理确认已停止的进程记录和日志，保留应用数据。

本地记录不承担保活职责。普通进程异常退出后，CLI 不会自动重启它。需要持续监督时，可以显式交给运行中的 Server 或系统服务管理器托管。

## Server 负责什么

只有显式启动 Server，AgentUse 才常驻提供服务。Server 自行初始化业务库、提供 Web UI 和 API、执行调度并维护连接。它只管理明确交给它的任务和资源，启动时不接管其他本机进程，停止时不连带停止这些进程。

- `agentuse start` 前台运行，适合终端、systemd 或容器入口。`agentuse start -d` 是通过本地进程管理启动同一程序的快捷方式。子进程只接收 `start`，避免递归启动。
- 通用 `process run -d` 只确认目标程序已启动。快捷方式 `agentuse start -d` 额外等待 Server 就绪。若端口占用或业务库初始化失败，返回错误和日志位置，仍可通过本机 CLI 排查。
- Server 沿用[单实例锁和私有控制套接字](../cmd/agentuse/control.go)。`agentuse status`、`stop` 和 `restart` 是实例管理入口。Server 未运行时，查询和停止只报告当前状态。
- [现有统一程序](../docs/platform/agentuse/readme.md)还支持关闭 Server 后单独常驻 Client。按本草案，配置 Profile 只保存连接信息。持续接收上级任务的能力由显式启动的 Server 承载，不由普通 CLI 命令拉起独立 Client 守护进程。本机 `self` 连接仍走 `127.0.0.1`。

## 本地进程与 Node 的关系

本地运行记录用于找到具体进程。[节点服务](../docs/platform/nodeService/readme.md)记录可供业务使用的资源。启动本地程序无需先创建 Node，普通进程也不会自动发布给其他用户。需要共享、调度或端口预览时，再显式纳管。远程操作仍需经过授权和审计。

Server 启动后按 SN 登记自身所在的主机或容器。重启 Server 时复用该节点，不因进程 PID 变化重复登记。Server 进程本身仍由本机 CLI 或外部服务管理器控制。

容器通过 [infractl](../docs/platform/infractl/readme.md) 复用已有工具。现有 `local` 适配器调用 Docker CLI，后续接入 Podman CLI。创建时记录运行时和连接目标，后续操作沿用同一目标。两者都没有安装时，普通进程和 Server 仍能启动。

## 验收条件

- 空目录、无 Profile、无容器引擎、从未启动过 Server，仍能跑通 `docs` 的启动、查询、日志、停止和清理。
- 后台启动 `docs` 并关闭终端后，文档仍可访问，系统中没有本次操作遗留的 AgentUse 进程、控制套接字或常驻监控程序。
- 启动、重启、停止 Server 均不改变 `docs` 的 PID。停止 Server 后仍能查看两个进程的本地日志，查询不会唤醒 Server。
- 模拟进程异常退出和 PID 复用，确认不会误报成功退出，也不会停止其他程序。

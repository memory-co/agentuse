# Client CLI：agentuse

`agentuse` 在执行设备上运行 Client，连接 Server 并调用本机 harness。它还提供远端 conversation 管理和 run 内直接可用的 `agentuse harness context` 工具。

## 快速开始

### 接入 Server

登录 Server 管理页面，进入「节点」添加 Client，在对应卡片中点击「复制注册命令」。在目标电脑的终端粘贴并运行。命令会用 `curl` 下载 `setup.sh` 并交给 Bash 执行。脚本会用 `agentuse --protocol` 和 `agentuse-proxy --protocol` 分别检查执行通道和端口代理的协议版本。程序缺失或协议不匹配时会重新安装，然后完成注册并启动后台服务。

每台待注册设备独立显示自己的命令，注册成功后自动移除。命令只在本次页面中保留；刷新或离开页面后，若未保存命令，可在对应 Client 卡片中点击「重新生成注册命令」。重新生成会使旧命令失效。

使用 Client 内置的框架时，在 Linux 执行设备上安装并登录需要使用的 Codex 或 Claude Code，同时准备 Python 3.9+。其他平台需使用其 manifest 明确支持的平台适配器。

另开终端可检查配置和凭据、查看可用 harness、打开本机页面。若 `agentuse` 不在 PATH，使用 `~/.agentuse/bin/agentuse`。

```bash
agentuse client status
agentuse harness list
agentuse client ui --open
```

回到 Server 管理页面，在 Client 详情确认已检测到所需执行器，再创建 Agent、发送消息。执行器默认仅自己可用。

节点详情页会显示 Client 上报的版本。支持远程升级的设备在线且有新版时，点击「升级到 …」即可下载安装并自动重连。运行中的会话会阻止重启，可以在会话结束后重试。未上报版本的旧版 Client 需先在目标电脑上手动更新一次。可从 Server 下载 `setup.sh`，执行 `bash setup.sh` 安装新版，再用 `bash setup.sh --service` 重启已注册的 Client。

新版 Client 升级时会一并更新同目录的 `agentuse-proxy`。如从旧版升级后缺少该文件，可重新执行新版 `setup.sh` 补齐。

### 本地调试

未注册 Server 时也可以启动本机页面：

```bash
agentuse start
```

另开终端：

```bash
agentuse client ui --open
```

在页面中选择“本地调试”、创建 conversation、选择可用 harness 并执行。默认监听 `127.0.0.1:7801`。本节后面的 `conversation` 命令访问远端 Server；本地执行通过本机页面或 Client 的 `/api/docs` 操作。

## 命令一览

| 命令 | 作用 |
|---|---|
| `agentuse client profile` | 列出或重命名 Profile |
| `agentuse client register` | 导入设备私钥并注册 Server |
| `agentuse start` | 启动 Client，连接本机设置选定的 Server，同时支持本地调试 |
| `agentuse client ui` | 输出本机页面登录链接，`--open` 同时打开浏览器 |
| `agentuse client status` | 检查所选 Server 的设备凭据，显示本机服务和页面信息 |
| `agentuse harness list` | 查看本机框架，支持 `--json` 和 `--install ZIP` |
| `agentuse harness context …` | 查询本机 run 的身份与状态、读写附件，或进入其 shell |
| `agentuse client conversation …` | 发送消息、读取会话、查看 run、等待或取消执行 |
| `agentuse help` | 查看命令一览 |
| `agentuse version` | 显示版本 |

参数支持 `--flag value`、`-flag value` 和 `--flag=value`。除 `context` 的选择参数、`conversation` 支持参数交错外，参数放在位置参数之前。`--config` 按各命令说明使用。

## 配置与运行目录

默认路径如下：

| 路径 | 用途 |
|---|---|
| `~/.agentuse/profiles/<name>.yaml` | Server、namespace、Client ID、Server 指纹和私钥 |
| `~/.agentuse/setting.yaml` | 连接选择、托管端口、本机页面和执行目录设置 |
| `~/.agentuse/harness/` | harnessctl 适配器包 |
| `~/.agentuse/workspace/` | conversation、原生 session、执行记录和 workspace |
| `~/.agentuse/ui.addr` | 运行中的本机页面地址 |
| `~/.agentuse/ui.token` | 本机页面登录令牌 |

`register`、`start`、`status` 和 `harness list` 用 `--config DIR` 指定 Profile 目录，默认 `~/.agentuse/profiles`。`setting.yaml` 和 `harness/` 从 Profile 目录的上级目录读取。

例如：

```bash
agentuse client register --config /opt/agentuse/profiles \
  --server https://agentuse.example.com
agentuse start --config /opt/agentuse/profiles
agentuse harness list --config /opt/agentuse/profiles
```

此时本机设置文件为 `/opt/agentuse/setting.yaml`，适配器目录为 `/opt/agentuse/harness/`。执行目录由设置中的 `session.work_root` 决定；`ui.addr` 和 `ui.token` 仍位于当前用户的 `~/.agentuse/`。

### 本机设置

首次启动会在需要时创建 `setting.yaml`。可按下面的结构修改：

```yaml
local_http:
  enabled: true
  host: 127.0.0.1
  port: 7801
session:
  work_root: ~/.agentuse/workspace
  quota:
    max_bytes: 21474836480
```

`quota` 为可选项，上例是 20 GiB；省略时不限容量。配置配额后会清理可回收的空闲记录；运行中或仍有待确认数据的记录受保护。`work_root` 必须是可用的独立绝对目录，支持 `~/` 开头。

通过 `local_http.enabled: false` 关闭本机页面。`AGENTUSE_UI_ADDR` 环境变量可覆盖监听地址，例如：

```bash
AGENTUSE_UI_ADDR=127.0.0.1:7901 agentuse start
```

显式设置 `AGENTUSE_UI_ADDR=''` 可关闭页面。本地配置和注册来源变化在重启 Client 后生效。连接中的设备会同步 Server 选定的框架版本。同一主机上的两个 Client 即使使用不同配置目录也不能同时运行。

需要从其他机器访问本机页面时，显式设置 `local_http.host: 0.0.0.0`，重启后使用主机地址和本机页面令牌访问。

### 用 Profile 连接多个 Server

一份文件对应一个 Server 下的一个 namespace，文件名去掉 `.yaml` 就是 Profile 名。先在目标 Server 的「节点」添加 Client，保存注册命令中的私钥和 CA 指纹。以下两种注册方式任选一种。

**已知 Server 地址时**，先创建 `~/.agentuse/profiles/work.yaml`，填入登记时使用的 namespace 和地址。

```yaml
server: https://work.example.com
namespace: default
```

然后执行 `agentuse client register --profile work`，按提示粘贴私钥正文。Client 从文件读取地址，注册成功后将 Client ID、Server 指纹和转换为 PKCS#8 的私钥写回同一个文件。使用管理页复制的安装命令时，脚本自动传入 `TOKEN` 中的私钥正文，无需手填凭据。完整格式见[客户端服务](../platform/clientService/readme.md)。

**从空目录开始时**，可以在首次注册时提供地址，一次生成文件。以下示例接入两个 Server。

```bash
agentuse client register --profile work --server https://work.example.com
agentuse client register --profile lab --server https://lab.example.com
agentuse client profile list
agentuse client status --profile work
```

**选择启动时的连接。** 在 `~/.agentuse/setting.yaml` 中加入以下两行，保留已有的其他配置。示例同时连接两个 Server，只禁止 `lab` 启动托管端口代理。

```yaml
profiles: [work, lab]
disable_device_ports: [lab]
```

省略 `profiles` 时连接全部已注册项。`profiles: [work]` 只连 work，`profiles: []` 只保留本地调试。运行一次 `agentuse start` 即可。已经安装后台服务时重启该服务。修改文件后重启生效，所有连接共享本机并发额度。

`agentuse client profile rename lab staging` 同步更新上述两个列表中的引用，保留原凭据和会话。管理命令使用自定义目录时写成 `agentuse client profile rename --config /opt/agentuse/profiles lab staging`。`agentuse client conversation` 可用 `--profile work` 选定目标，仍需用户 API 令牌。该选项不能与 `--server`、`AGENTUSE_SERVER` 或 `--workspace` 同用。

**升级提醒。** Server、Client 和代理需一起升级。请将旧证书格式的 YAML 安全移出 `profiles/`，再用有效的原注册命令重新登记。若原私钥已丢失，请在管理页面重置。

## register

```bash
agentuse client register --profile NAME [--server URL] [--server-pin FINGERPRINT] [--config DIR]
agentuse client register --server URL [--workspace NAMESPACE] [--server-pin FINGERPRINT] [--config DIR]
```

| 参数 | 默认值或来源 | 说明 |
|---|---|---|
| `--server` | 已有 Profile 的 `server` | 新建文件时提供，已有文件时必须与文件一致 |
| `--profile` | 省略时自动命名 | 1 至 96 位小写字母、数字、点、连字符或下划线，以字母或数字开头，不能以点结尾。保留 `local` 和系统保留文件名 |
| `--workspace` | 已有 Profile 的 `namespace` 或 Server 返回值 | 校验注册所属的 namespace |
| `--server-pin` | 已有指纹或管理页提供的指纹 | Server CA PEM 的 SHA-256 指纹，HTTP 首次注册且未预置指纹时必填 |
| `--config` | `~/.agentuse/profiles` | 保存各 Profile 的目录 |

粘贴 `BEGIN OPENSSH PRIVATE KEY` 与 `END OPENSSH PRIVATE KEY` 之间的 Ed25519 私钥正文。终端输入不回显，自动化可通过标准输入提供。一个目录中每个 Server 与 namespace 组合只能登记一次。再次注册同一组合时使用原名称。**完整 Profile 含有私钥**，不要提交到版本库、上传到工单或粘贴到日志。

## start

```bash
agentuse start [--config DIR]
```

`--config` 指定 Profile 目录。AgentUse 读取同级 `setting.yaml`。本机是否提供服务取决于 `server.enabled`，选中的已注册 Profile 会自动连接。安装脚本和容器使用相同的启动命令。用 `agentuse status` 查看进程，用 `agentuse client status --profile work` 查看单个连接。详见[统一部署](../platform/agentuse/readme.md)。

## ui

```bash
agentuse client ui
agentuse client ui --open
```

输出运行中的本机页面登录链接。`--open` 在 Linux 调用 `xdg-open`，在 macOS 调用 `open` 打开浏览器。请先启动 Client，并启用本机页面。

命令读取当前用户的 `~/.agentuse/ui.addr` 和 `ui.token`。它也接受 `--config DIR`，但该参数不会切换这两个文件的位置；使用自定义配置启动的 Client 同样写入这两个文件。

登录本机页面后，访问该地址下的 `/api/docs` 可查看和调试 Client API；`/api/openapi.json`、`/api/openapi.yaml` 提供 OpenAPI。

## status

```bash
agentuse client status [--profile NAME] [--config DIR]
```

显示所选 Server、设备 ID、配置路径、设备密钥检查结果、安装的后台服务状态和本机页面地址。

凭据检查会建立短暂的认证连接，完成密钥验证后关闭，不发送心跳。查看实际连接和执行状态，可进入本机页面。

## harnesses

```bash
agentuse harness list [--config DIR] [--json] [--install ZIP]
```

默认显示 harness 名称、命令路径和版本；未安装或禁用时显示对应状态。`--json` 输出探测结果数组。

内置适配器随 Client 发布，安装或升级 Client 后即可探测。自定义适配器由已认证的 Server 按工作区分发，Client 会同步并上报实际版本。框架探测成功后，登记人即可使用，也可在 Client 详情逐项设置为「空间内公开」。续接会话时沿用原适配器。 [执行框架服务](../platform/harnessService/readme.md)

联网设备的自定义适配器由工作区管理员在 **设置 → 运行框架** 上传。离线调试可用 `agentuse harness list --install ./adapter.zip` 导入，或在配置目录下的 `harness/<name>/local/` 放置适配器。包需提供 `manifest.json` 与可执行的 `harnessctl` 入口，遵循 init/send/reply/cancel/status 和五类公共事件协议。支持模型查询时，在 manifest 的 `commands` 中声明 `models`。`local/disabled` 文件可禁用该适配器；修改后重启 Client。格式见 [独立 harnessctl](../../harnessctl/README.md)。

## context：执行身份、状态与文件

AI 在 Client 启动的执行环境中直接使用 `context`，不需要提供 Server、conversation、session 或 run ID：

```bash
agentuse harness context status
agentuse harness context attachment list
agentuse harness context attachment download user_input/截图.png
agentuse harness context attachment upload ./report.pdf
agentuse harness context --help
```

`context` 由 Client 提供给原生程序及其工具子进程使用，业务绑定随执行环境继承。harnessctl 负责原生执行和实际 run，context 在需要时通过它的公共 status 确认当前执行。职责、调用链及各命令的作用范围见 [与 harnessctl 的关系](context.md#與-harnessctl-的關係)。

`status` 只输出执行身份、状态和工作目录，不包含输入正文或输入列表。`attachment list` 直接查詢整個 conversation 的 Server 附件；`download` 按 `relative_path` 選擇文件，下載、校驗並保存到 workspace/<relative_path>，返回本地路徑和 MIME 類型；两者由守护进程解析当前活动 run 并使用其有效授权。下載不使用附件 ID，從其他目錄調用時也保存到 context 綁定的 workspace。圖片再用原生工具讀取。`upload` 自动关联当前 conversation/run，返回附件元数据和可在回复中引用的 `download_path`，Server 用户可直接查看或下载。所有结果为 JSON。

上传只接受普通文件，不自动发消息或结束执行。Server 在接收及落库时检查 run 的归属与活动状态，已结束 run 无法继续上传。连接中断时可能已经保存；先 `list` 核对，工具不自动重试上传。人类在 Server 页面或通过 API/SDK 上传输入文件，Client AI 通过 context 读取；输出由 AI 上传后在 Server 展示。

一个本机 session 可以有多个 run。默认通过公开的 `harnessctl status` 确认正在执行的 run，不选择“最后一条 accepted”。消息和补充消息由 `harnessctl send` 投递，输入受理和 run 归属以适配器协议为准，无需通过 context 再次读取。

人类可以直接查看，或进入绑定某个 run 的 shell：

```bash
agentuse harness context --path /绝对路径/context.json --run RUN_ID status
agentuse harness context --path /绝对路径/context.json attachment list
agentuse harness context --path /绝对路径/context.json attachment download user_input/截图.png
agentuse harness context enter --path /绝对路径/context.json --run RUN_ID
# 进入后：
agentuse harness context status
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--path` | `AGENTUSE_CONTEXT` | 本机 session 下 Client 生成的 `context.json` |
| `--run` | 绑定环境中的 run，否则询问适配器当前 run | 该 session 中实际 accepted 的 run UUID；读取本机历史 status 时显式指定 |

文件位于 `<session.work_root>/<endpoint_id>/<conversation_id>/sessions/<session_id>/context.json`。`enter` 将工作目录切换到该 conversation 的 workspace，并为 shell 固定所选 run；退出 shell 即退出上下文。记录尚未回收且文件完整时，停止 Client 后也可以显式读取本机历史 run 的 status；远端文件和协作操作需要守护进程及当前活动 run 的有效授权。

裸 `context` 使用已经绑定的上下文，不接受 `--path`、`--run`、`--server`、`--token` 或管理命令。对话拆分与回传使用下文的 [agentuse harness context conversation](#对话协作)，能力由 Server 保存的 mode 和父子关系决定。

本地调试同样支持执行状态查询。完整的输出字段和图片读取示例见 [执行上下文手册](context.md)。旧 `agentuse session` 命令已移除；远端管理使用下面的 `agentuse client conversation`。

## 远端命令的地址、会话与凭据

`agentuse client conversation` 使用以下选择规则：

| 值 | 来源，按优先级排列 |
|---|---|
| Server 地址 | `--server` → `AGENTUSE_SERVER` → 注册配置中选中的来源 |
| 请求令牌 | `--token` → `AGENTUSE_TOKEN` → 所选来源的设备密钥 |
| Profile 目录 | `--config` → `AGENTUSE_CONFIG` → `~/.agentuse/profiles` |
| conversation ID | `--conversation` → `AGENTUSE_CONVERSATION`；`conversation` 命令的显式位置参数优先 |

地址可从注册配置补全；远端人类管理命令必须显式提供用户令牌或 `AGENTUSE_TOKEN`，不会使用Client 私钥或 run 票据兜底。如果同时提供 Server 地址和用户令牌，则无需本机注册即可调用相应的远端命令。

| 凭据 | 可用于哪些操作 |
|---|---|
| 用户令牌 `ut_…` | 按用户权限读取、发送、取消及操作附件 |
| Client 私钥／run 票据 | 由 Client 守护进程管理；Agent 通过 `context` 调用，不作为人类 CLI 凭据 |

手动操作远端会话的常见配置：

```bash
export AGENTUSE_SERVER="https://agentuse.example.com"
export AGENTUSE_TOKEN="ut_替换为用户令牌"
```

## conversation：远端会话

这里的 `CONVERSATION_ID` 是 Server 的 conversation ID，即 `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}` 中的 ID。它与 Client 本机页面中的原生 harness session ID 含义不同。

### 发送消息

```bash
agentuse client conversation send CONVERSATION_ID [参数] "消息"
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--agents` | 空 | 逗号分隔的 Agent ID，对应 `to_agent_ids` |
| `--users` | 空 | 逗号分隔的用户 ID，对应 `to_user_ids` |
| `--conversation` | `AGENTUSE_CONVERSATION` | 省略位置参数时使用的 conversation ID |
| `--server`、`--token`、`--config` | 见上节 | 远端地址和凭据 |

```bash
agentuse client conversation send CONVERSATION_ID --agents coder,reviewer "检查实现与风险"
agentuse client conversation send CONVERSATION_ID --users alice "请查看结果"
agentuse client conversation send CONVERSATION_ID --agents coder --users alice "请修复并记录结果"
agentuse client conversation send CONVERSATION_ID "保存一条备注"
```

只有 `--agents` 中的收件人触发执行。用户收件人必须已经拥有会话读取权限；两组都为空时保存备注。正文里的 `@名称` 不会自动指定收件人。

成功时输出包含 `message`、`runs`、`run_inputs` 的 JSON。消息创建时 runs、run_inputs 均为空；Client 上报 accepted 后才保存实际 run 和输入关联。后续消息属于当前 run 还是新 run，也由适配器确认。每次成功发送都会创建新消息。

### 读取、列 run 和等待

```bash
agentuse client conversation read CONVERSATION_ID [--json]
agentuse client conversation runs CONVERSATION_ID [--json]
agentuse client conversation wait CONVERSATION_ID [--timeout 10m]
```

`read` 默认按顺序显示共享消息。`runs` 默认每行显示 run ID、Agent ID 和状态。`read/runs --json` 以及 `wait` 输出包含 `conversation`、`messages`、`runs` 的 JSON 对象。这个管理命令只输出上述三部分；执行环境中的 `agentuse harness context conversation read` 返回完整详情，包含 `rounds`。

`wait` 等待会话进入 `idle` 或 `resolved`，默认超时 30 分钟。超时只结束等待，执行可以继续。命令成功结束等待后，仍需查看 `runs[].status` 判断执行成功、失败或取消；会话空闲本身不表示全部 run 成功。

设置会话后，可以省略位置参数：

```bash
export AGENTUSE_CONVERSATION="替换为conversation的UUID"
agentuse client conversation read
agentuse client conversation send --agents coder "补充一个测试"
agentuse client conversation wait --timeout 5m
```

### 取消执行

```bash
agentuse client conversation cancel CONVERSATION_ID RUN_ID
```

向指定 run 发送取消请求并输出 Server 当前记录的 run JSON。最终状态由 Client 的 result 事件确认，可以继续用 `runs`、`wait` 或页面查看。

适配器实际执行的是对应本地 session 的取消操作，作用于该 session 当前及排队工作。需要回答执行中的问题时，使用 Server 页面或对应 API。

`conversation` 各子命令都接受前述远端公共参数。`conversation` 允许参数出现在位置参数前后；使用 `--` 可终止参数解析，例如发送以 `-` 开头的正文。

## 对话协作

Server 创建 conversation 时指定 `mode=single`（默认）或 `collaborative`。选择单线程时，智能体在当前会话中直接执行任务。选择多线程时，智能体负责拆分子会话、协调执行并汇总结果；子会话固定 single，最多两层。Agent 无需 Server 地址、令牌或父会话 ID，直接使用执行环境中的 `context`：

```bash
agentuse harness context conversation plan get
agentuse harness context conversation executors
agentuse harness context conversation create --title "搜索接口" --executor 1 "实现并测试接口"
agentuse harness context conversation list
agentuse harness context conversation read CHILD_ID
agentuse harness context conversation send CHILD_ID "使用游标分页"
agentuse harness context conversation plan set --file plan.md
```

管理者用 `plan get` 读取自己在当前父会话的协调计划。`plan set` 用工作目录内的 UTF-8 文件替换整份计划，最多 64 KiB，空文件可清空。派发后记录子会话 ID、目标、分工和验收条件，收到回报后更新结果和下一步。工作区成员可见，请勿写入密钥。

上述能力仅 collaborative 顶层可用。创建/发送含 Agent 收件人的输入时，JSON 返回 `round.seq`。收到 Server 的子会话通知后，按通知的来源和轮次读取：

```bash
agentuse harness context conversation read CHILD_ID --round 1
```

创建该子会话的协调者确认原目标已达成后，可执行 `agentuse harness context conversation resolve CHILD_ID --round 1`，其中轮次号取自通知。Server 校验这仍是子会话最新且已结束、已回报的一轮，成功时返回状态为 `resolved` 的子会话。

每个子会话承载一个原始独立目标及其产物。新目标必须用 `create` 创建新子会话，即使复用同一个 Agent、仓库或工具，或已有子会话已空闲、完成。`send` 仅用于原目标的澄清、补充要求、修正、验收反馈和重试。记录子会话 ID 时同时记录原目标；无法确定范围时，优先新建并在首条消息中携带相关事实和产物引用。例如，不同文章使用不同子会话，同一篇文章的返工继续使用原来的子会话。

子 Agent 不调用向父发消息的工具。需要澄清或遇到阻碍时，在最终回复中说明并正常结束本轮，不在同一轮等待协调者。Server 只在该子会话所有输入和 Agent 执行收束后自动生成一条 `child_conversation` 通知；Agent 结果保留在子会话。协调者读取该轮，向子会话绑定的执行者发送答案后开始下一轮。目标固定为 `parent_agent_id`，父 run 已结束也能继续处理。

派發或補充子任務後，協調者簡短告知使用者已委派的工作並立即結束當前 run。context 不提供 wait、timeout 或等待輪次的入口；禁止用輪詢、sleep 或反覆 read/list 代替等待。Server 在子會話整輪結束後自動通知；父 run 已結束時，通知觸發新的 run，再讀取通知指定的輪次。

`read --round N` 返回固定轮次的消息和执行范围，不混入下一轮；对话当前状态与通知送达状态仍为当前值。轮次的 `parent_delivery` 为 pending / delivered / failed，delivered 仅指父消息和分配已保存，不代表父 Agent 已处理。故障时保留子结果并补送通知。

各 conversation 拥有独立文件树，附件不隐式复制。协调 Agent 读取子产物或子 Agent 读取父输入时显式指定来源：

```bash
agentuse harness context attachment list --conversation CHILD_ID
agentuse harness context attachment download reports/result.txt --conversation CHILD_ID
agentuse harness context attachment list --conversation parent
agentuse harness context attachment download user_input/design.png --conversation parent
```

跨对话下载保存到当前 `workspace/.context/conversations/ID/`；只能访问直接相关的父/子文件树，不能跨分支，也不能跨对话上传。未指定 `--conversation` 时仍按原规则使用本对话路径。

人类可通过 `agentuse harness context --path CONTEXT_JSON [--run RUN_UUID] conversation …` 进入同一命令组；它与执行环境共用来源约束。`agentuse harness context conversation help` 按当前模式显示可用能力。本地 local 调试没有 Server 协作功能。

## 执行环境变量

Client 为远端 Agent 的命令准备相应上下文，便于在执行中调用上述 CLI：

| 环境变量 | 用途 |
|---|---|
| `AGENTUSE_SERVER` | 当前 Server 地址 |
| `AGENTUSE_CONFIG` | 人类 CLI 可选择的注册配置；不向原生模型注入设备凭据 |
| `AGENTUSE_ENDPOINT` | 当前来源标识；本地调试为 `local` |
| `AGENTUSE_CONVERSATION` | Server conversation ID；远端管理命令的默认目标 |
| `AGENTUSE_SESSION` | Client 本机 session ID，与 conversation ID 不同 |
| `AGENTUSE_CONTEXT` | 当前 session 的 `context.json` 路径 |
| `AGENTUSE_CONTEXT_RUN` | `agentuse harness context enter` 为 shell 固定的 run UUID |
| `AGENTUSE_AGENT` | 当前 Agent ID |
| `AGENTUSE_RUN` | 适配器可设置的实际 run ID，用于附件来源标记 |
| `AGENTUSE_MESSAGE_ID` | 原生进程启动时的来源消息，不代表后续 run 或补充输入 |

实际 run ID 由适配器产生，`AGENTUSE_RUN` 是否已设置取决于适配器的执行上下文。`context` 优先使用进入 shell 时固定的 `AGENTUSE_CONTEXT_RUN`，其次为适配器提供的 `AGENTUSE_RUN`，否则询问原生 status；不依赖启动时的消息环境变量判断当前 run。

用户手动运行远端命令时，可用 `AGENTUSE_TOKEN` 提供用户令牌。`AGENTUSE_CONFIG` 的默认值读取适用于 `conversation`；其他接受 Profile 目录的命令使用显式 `--config`。

## 帮助、输出与退出码

```bash
agentuse help
agentuse start --help
agentuse client register --help
agentuse harness context --help
agentuse client conversation help
agentuse version
```

程序级 `help` 也可写为 `-h`、`--help`；`version` 也可写为 `-v`、`--version`。`--json` 按各命令说明使用。

| 退出码 | 含义 |
|---|---|
| `0` | 命令成功或显示帮助 |
| `1` | 连接、鉴权、运行或存储错误 |
| `2` | 命令或参数用法错误 |

命令结果写入 stdout，错误和运行日志写入 stderr。`status` 展示检查结果，自动化判断具体连接情况时应读取相应检查信息。

设备私钥可以重复导入，重置后旧私钥失效。旧 `device_key` 配置需要重新注册。context 的 HTTP 请求通过 Client 的私有本地 socket／named pipe 代理，独立于可选 Web UI；context.json 和模型环境不含私钥或访问票据。

## 保存和渲染页面

在工作目录创建 `report.jsx`。这个例子使用静态数据，无需绑定数据源。

```jsx
import { Page, Stat } from "@agentuse/ui"
export default () => <Page title="交付进度"><Stat title="已完成" value={42} /></Page>
```

在活动 Run 中使用 `agentuse harness context page`。绑定到同一执行上下文的 `agentuse client page` 使用相同身份。

```sh
agentuse harness context page list
agentuse harness context page save report.jsx --name report --title "交付进度"
agentuse harness context page save report.jsx --name report --title "交付进度" --base-version 1 --publish
```

第一次保存创建私有草稿。第二次保存基于版本 1 创建并发布版本 2。把返回的 `page_path` 作为链接发给用户。更新前从 `list` 确认最新的 `version`，若遇到 409 冲突，先核对变更。创建时传 `--access '[{"subject":{"kind":"NamespaceMembers"},"role":"viewer"}]'` 可让空间成员查看已发布版本。Run 仅可在创建时授予 `viewer`。更新时省略 `--access`，保留原授权。

仅交付图片时，以下命令不会创建页面。输出文件必须不存在。

```sh
agentuse harness context page render report.jsx --output report.png
agentuse harness context attachment upload report.png
```

独立使用 CLI 时，设置 `AGENTUSE_SERVER`、`AGENTUSE_TOKEN`，可用 `--workspace` 选择工作区。`list` 列出账号可读的页面，`render` 可直接指定已发布页面标识。提交 JSX 时可重复传入 `--asset 资产ID@1` 绑定外部数据源。渲染支持 PNG、SVG、PDF、JSON，页面参数可重复传入 `--param region=cn`。

```sh
agentuse client page list --workspace default
agentuse client page save report.jsx --name overview --title "交付进度" --workspace default --publish
agentuse client page render overview --workspace default --from now-7d --to now --width 1200 --output overview.pdf
```

详见[页面服务](../platform/pageService/readme.md)。

# agentuse-proxy · 设备端口代理

> [节点服务](../nodeService/readme.md)管理端口，[入口服务](../ingressService/readme.md)管理代理预览的开关和有效期。

[English](readme.en.md)

`agentuse-proxy/` 放在仓库根目录，与 `harnessctl/` 平级，以 Go 构建为同名二进制，由设备侧独立运行。它把设备上显式选定的本地 Web 服务接到 AgentUse Server。设备主动发起出站连接，因此位于 NAT 后面的设备也能提供预览。

## 1. 进程与通道

| 组件 | 职责 |
| --- | --- |
| `agentuse-proxy` | 读取设备注册凭据，建立数据连接，注册本次进程允许访问的本地端口，接收转发请求并拨号。 |
| AgentUse Server | 验证设备身份，维护在线端口映射，验证用户访问权限，提供 HTTP 预览入口。 |
| AgentUse Client 和 `harnessctl` | Client 继续通过 `/api/client/ws` 处理登记、公钥认证、心跳和任务消息。harnessctl 继续接入本机执行器。 |

`agentuse-proxy` 连接 Server 的 **`GET /data`** 并升级为 WebSocket，使用独立的数据协议 `agentuse-proxy/2`。所有端口隧道字节和端口注册信息都走这条连接。反向代理在原有 HTTPS 入口把 `/data` 的 Upgrade 请求转发给 AgentUse Server。

| 步骤 | 行为 |
| --- | --- |
| 建连 | Proxy 读取 Profile 中的 Server 指纹和私钥，校验 Server 并签名。Server 从匹配公钥指纹的登记读取 namespace 和 Client ID。 |
| 登记端口 | Proxy 一次性提交本次可用的转发名称，例如 `web`。Server 把名称绑定到已认证的连接。`web → 127.0.0.1:3000` 的实际地址映射由 Proxy 在本机维护。 |
| 访问 | Server 验证访问权限后，为预览上游连接开一个双向流并发送转发名称。Proxy 根据本机映射拨号，并在流内确认拨号结果。确认后，HTTP 请求和响应字节通过这个流传递。 |
| 断开 | Proxy 退出或连接中断后，Server 撤下该连接的映射并结束其中的流。Proxy 退避重连，重新读取凭据并登记端口。已中断的请求由访问方按自身语义决定是否重试。 |

隧道强制使用内层 TLS 1.3。签名绑定代理协议、当前连接和 TLS 会话，执行通道的证明不能用于代理。发布端口前和连接期间复核登记，密钥重置或登记删除后关闭隧道。见[客户端服务](../clientService/readme.md)和[公钥认证](../../../server/internal/service/client/authentication.go)。

### 在设备页配置

登记人在节点详情中添加本机 HTTP 端口，Server 将端口目标写入 `v2_node_ports`，将预览入口写入 `v2_ingresses`。默认仅本人可用。通过[共享设置](../permissionService/readme.md)向指定成员或整个空间授权。「仅查看」显示端口信息，「可使用」能访问应用允许的读写操作，「可编辑」可启停、改名和续期。重置设备私钥或删除设备时会清除端口配置。

Server 在连接建立和配置变化时通过执行通道下发[已启用端口列表](../../../designs/v3/protocol.md)。Client 按设备登记身份管理独立的 `agentuse-proxy` 子进程。首个端口启用时启动，配置变化时原子替换文件并热更新，全部停用或执行通道断开时退出。进程异常退出后，Client 从 1 秒开始指数退避重试，最长间隔 30 秒。Client 意外退出时，Proxy 通过标准输入管道关闭感知并退出。如需在本机禁止此功能，在 `~/.agentuse/setting.yaml` 中设置 `disable_device_ports: [work]` 并重启 Client，仅对 `work` 生效。手动运行 `agentuse-proxy --profile work --forward web=3000` 时，从[同一份 Profile](../clientService/readme.md) 读取地址和凭据。

设备页的目标固定为 `127.0.0.1`。Proxy 首次登记携带 `managed: true`，与同设备的手动代理使用不同隧道。Server 按 `port-<端口号>` 匹配已启用的配置，用记录 ID 生成预览地址。变更目标会断开旧连接。撤销访问只使失去权限的用户下线。页面「已连接」表示隧道已经登记该端口，本地服务能否正常响应要以实际访问为准。

### 临时端口与操作记录

托管端口的有效期默认 **60 分钟**。设备登记人可指定分钟数或显式选择永久开放（`ttl_minutes=0`）。停用端口下次开启时开始计时。Server 保存绝对截止时间，重启、重连和打开预览均不延长期限。到期时代理拒绝新授权并终止已有转发流。Server 每 5 秒清理一批过期配置并通知 Client。人工配置保留为停用状态，AI 临时配置移除以释放端口和名额。关闭预览不会停止本机服务。独立进程的手动 `--forward` 配置仍由本地管理。

活动 Run 使用 [Client 的 context 命令](../../client/context.md) 为用户提供私有预览。会话所有者必须是执行设备的登记人。开启和续期仅限当前设备、本会话、本智能体，时长 1 至 1440 分钟。用户在设备页修改配置后接管该端口。Run 结束不关闭预览，后续 Run 可在相同作用域内管理它。

AI 先用 `context node report` [登记进程或容器](../nodeService/readme.md)，将返回的 `node_id` 作为 `NODE_ID`。预览绑定到子节点，父节点的 Client 负责转发。

| 场景 | 命令 | 服务端行为 |
| --- | --- | --- |
| 子会话 C 在设备 B 开启预览 | `context port open 7788 --node "$NODE_ID" --name demo` | 记录 C、父会话 P 和创建 C 的协调智能体，返回端口 `id`、截止时间和 `device_path` |
| 父会话 P 在设备 A 查看 | `context port list` | 列出本智能体在 P 及其直接创建的子会话中管理的有效端口 |
| 父会话 P 关闭子会话的预览 | `context port close "$PORT_ID"` | 校验协调者身份，关闭 B 的映射并通知 B，记录操作会话 P、执行设备 A 和实际 Run |

[端口服务](../../../server/internal/service/ingress/port_events.go)从登录身份或当前 Run 票据确定操作者，客户端不能自报身份。`v2_operations` 与配置变更同事务写入，按目标端口 ID 关联，删除配置后保留。`actor_type` 为 `user`、`agent` 或 `system`，历史接口分别展示为 `human`、`ai` 或 `system`。`actor_conversation_id` 记录谁在操作，`conversation_id` 和 `parent_conversation_id` 保留目标会话 C 和 P。`preview` 表示签发一次性启动页，独立于 `open` 开启映射。每个 HTTP 子请求无需重复记录。设备登记人可在设备页查看最近 100 条记录。审计表不保存票据、Cookie 或预览内容。

## 2. 端口与预览权限

- 设备操作人员配置一个或多个具名端口，目标限定为 `127.0.0.1` 或 `::1` 上的指定 TCP 端口。本地地址由 Proxy 查表决定。
- Server 按 `(namespace, device_id, managed, name)` 定位转发。设备所有者可打开和关闭预览。可按预览为指定成员或整个空间单独授权，并在数据请求时校验当前成员身份。设备和智能体已有的共享设置继续管理各自的权限。
- **主站路径模式（默认）**　留空 `proxy.preview_domain`，每个端口使用 `/proxy/<预览 ID>/`。反向代理应保留 Host 和路径，生产环境建议使用 HTTPS。Server 转发时去掉前缀，通过 `X-Forwarded-Prefix` 告知应用，并改写站内跳转和应用 Cookie。应用应使用相对资源路径或按前缀部署，代理不会改写 HTML 和 JavaScript 正文。
- **独立域名模式**　配置 `proxy.preview_domain`、`--proxy-preview-domain` 或 `AGENTUSE_PROXY_PREVIEW_DOMAIN` 并重启 Server，每个端口获得独立地址，例如 `https://<预览 ID>.preview.example.net/`。主站需启用 HTTPS，预览域与主站使用不同的可注册域名，并配置通配 DNS 和 TLS。无效配置会导致启动失败。
- 打开预览时，主站签发绑定当前用户与单个预览的短期一次性票据，通过 POST 交给预览入口。兑换后设置仅限当前主机和预览路径的短期会话 Cookie，再重定向到预览首页。Server 在代理请求时校验预览和成员权限，并在转发前移除平台认证头和预览会话 Cookie。预览会话到期、预览关闭或权限撤销时结束对应的长连接。 [用户服务](../userService/readme.md) · [工作空间服务](../workspaceService/readme.md)

### 路径预览安全设置

**升级注意：路径预览的 CSP 沙箱默认关闭。** 所有路径预览与主站同源。脚本可以读取主站浏览器存储，并以访问者身份调用 AgentUse API。仅在信任所有预览应用及其依赖时使用默认设置。

```yaml
security:
  preview:
    sandbox: false
    no_referrer: false
```

- `sandbox` 启用 CSP 沙箱，限制同源 Fetch、存储和 WebSocket。
- `no_referrer` 将 Referrer-Policy 从 `same-origin` 改为 `no-referrer`。部分 POST 可能因来源校验失败。

在 Server 的 `settings.yaml` 中分别设置，重启生效。要保留升级前的行为，请将两项都设为 `true`。独立域名模式不受影响。预览授权和 Origin 校验始终生效。[启动参数和环境变量](../../server/cli.md)

## 3. 库与连接管理

使用现有的 [`coder/websocket`](https://github.com/coder/websocket) 建立独立连接，完成设备认证后，用 [`yamux`](https://github.com/hashicorp/yamux) 在加密连接上复用字节流。Server 使用 Go 的 [`httputil.ReverseProxy`](https://pkg.go.dev/net/http/httputil#ReverseProxy)，由预览绑定对应的 Transport 经隧道拨号。连接池按转发和隧道代次隔离，旧连接下线时同时清理空闲连接。

每条数据连接设置心跳、并发流上限和拨号超时。默认接收窗口为每流 4 MiB，每条隧道默认最多 16 条转发流，两端均可配置。首版由一个 Server 实例接收数据连接并处理对应预览，在线端口、手动预览定义、票据和连接均为运行时状态。重连替换旧连接时，按连接实例清理映射，防止旧连接的退出处理移除新映射。Server 重启后，设备自动重连并重新登记，设备页配置自动恢复，手动预览需要所有者重新启用。

用 `--config proxy.yaml` 启动时，代理约每秒检查文件。两端协商启用热更新后，设备通过同一条 `/data` 连接里的独立 yamux 控制流提交有效的映射列表，Server 按名称及修订号更新对应的上游。未修改的映射保留连接池和已有连接。修改端口保留预览地址，新请求走新端口，已在处理的请求可继续。删除映射会让对应预览离线并关闭它的流。无效配置保留上一份有效映射。 [配置示例](../../../agentuse-proxy/README.md)

## 4. 运行与验证

设备用已注册的凭据启动 `agentuse-proxy`。登录用户在主站管理预览，接口前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}/devices/proxy`。用 `GET /forwards` 列出转发，`POST /previews` 保存预览，`POST /previews/{id}/open` 打开预览，`DELETE /previews/{id}` 关闭预览。 [启动参数与部署](../../../agentuse-proxy/README.md)

**本地对照测试。** Konnectivity v0.37.2 实际二进制与 WebSocket + yamux 原型都用 TLS 访问同一 HTTP 服务。在模拟 40 ms RTT 下，每组运行三次取中位数。并发列为四路下载加小请求。CPU 计代理 Server 和设备端的总时间，内存为两端进程合计峰值 RSS。

| 方案 | 单路 | 并发总吞吐 | 小请求 P95 | CPU 核秒/GiB | 峰值 RSS |
| --- | ---: | ---: | ---: | ---: | ---: |
| Konnectivity gRPC | 114 MiB/s | 206 MiB/s | 87 ms | 12.8 | 172 MiB |
| WebSocket + yamux，256 KiB | 4.5 MiB/s | 18 MiB/s | 46 ms | 15.6 | 23 MiB |
| WebSocket + yamux，4 MiB | 80 MiB/s | 228 MiB/s | 52 ms | 7.6 | 73 MiB |

gRPC 在该链路的单路下载更快。4 MiB 窗口的 yamux 在并发预览场景中提高了总吞吐，也减少了小请求延迟和两端资源开销。测试范围为本机与模拟延迟，部署入口、真实公网丢包和不同设备规格需要各自验证。 [Konnectivity v0.37.2](https://github.com/kubernetes-sigs/apiserver-network-proxy/releases/tag/v0.37.2)

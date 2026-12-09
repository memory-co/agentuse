# agentuse-proxy · 设备端口代理

[English](readme.en.md)

**设计稿。** `agentuse-proxy/` 放在仓库根目录，与 `harnessctl/` 平级，以 Go 构建为同名二进制，由设备侧独立运行。它把设备上显式选定的本地 Web 服务接到 AgentUse Server。设备主动发起出站连接，因此位于 NAT 后面的设备也能提供预览。

## 1. 进程与通道

| 组件 | 职责 |
| --- | --- |
| `agentuse-proxy` | 读取设备注册凭据，建立数据连接，注册本次进程允许访问的本地端口，接收转发请求并拨号。 |
| AgentUse Server | 验证设备身份，维护在线端口映射，验证用户访问权限，提供 HTTP 预览入口。 |
| AgentUse Client 和 `harnessctl` | Client 继续通过 `/api/client/ws` 处理登记、凭据续签、心跳和任务消息。harnessctl 继续接入本机执行器。 |

`agentuse-proxy` 连接 Server 的 **`GET /data`** 并升级为 WebSocket，使用独立的数据协议 `agentuse-proxy/1`。所有端口隧道字节和端口注册信息都走这条连接。反向代理在原有 HTTPS 入口把 `/data` 的 Upgrade 请求转发给 AgentUse Server。

| 步骤 | 行为 |
| --- | --- |
| 建连 | Proxy 读取已登记设备的证书、私钥和 CA，验证 Server 身份并证明自己持有设备私钥。Server 从有效证书和设备记录确定工作区、设备和凭据代次。 |
| 登记端口 | Proxy 一次性提交本次可用的转发名称，例如 `web`。Server 把名称绑定到已认证的连接。`web → 127.0.0.1:3000` 的实际地址映射由 Proxy 在本机维护。 |
| 访问 | Server 验证访问权限后，为预览上游连接开一个双向流并发送转发名称。Proxy 根据本机映射拨号，并在流内确认拨号结果。确认后，HTTP 请求和响应字节通过这个流传递。 |
| 断开 | Proxy 退出或连接中断后，Server 撤下该连接的映射并结束其中的流。Proxy 退避重连，重新读取凭据并登记端口。已中断的请求由访问方按自身语义决定是否重试。 |

复用 AgentUse 设备 CA、证书验证和撤销记录。认证握手和签名证明绑定到数据协议标识，数据通道使用加密传输。证书过期、重置或吊销时关闭数据连接。设备凭据由已登记的 Client 维护，Proxy 以同一操作系统用户读取。 [设备服务](../deviceService/readme.md) · [设备证书验证](../../../server/internal/service/device/certificates.go) · [现有认证握手](../../../internal/securews/channel.go)

## 2. 端口与预览权限

- 第一版由设备操作人员在启动时配置一个或多个具名端口，目标限定为 `127.0.0.1` 或 `::1` 上的指定 TCP 端口。流请求只携带已登记的名称，本地地址由 Proxy 查表决定。
- Server 按 `(workspace_id, device_id, name)` 定位转发。设备所有者可打开和关闭预览。工作区共享可按预览单独开启，并在数据请求时校验当前成员身份。设备和智能体已有的共享设置继续管理各自的权限。
- 第一版使用 HTTP 预览。管理请求在 AgentUse 主站上鉴权，预览请求在与主站分属不同可注册域名的预览域上处理，例如 `https://<preview-id>.preview.example.net/`。每个预览有自己的 Origin，可以服务应用自己的根路径、绝对资源路径和 WebSocket Upgrade。预览代理核对修改类请求和 WebSocket Upgrade 的浏览器 Origin。
- 打开预览时，主站签发绑定当前用户与单个预览的短期一次性票据，通过 HTTPS POST 交给预览域。预览域兑换后设置仅限当前主机的短期会话 Cookie，再重定向到预览首页。Server 在代理请求时校验预览和成员权限，并在转发前移除平台认证头和预览会话 Cookie。预览会话到期、预览关闭或权限撤销时结束对应的长连接。 [用户服务](../userService/readme.md) · [工作空间服务](../workspaceService/readme.md)

## 3. 库与连接管理

使用现有的 [`coder/websocket`](https://github.com/coder/websocket) 建立独立连接，完成设备认证后，用 [`yamux`](https://github.com/hashicorp/yamux) 在加密连接上复用字节流。Server 使用 Go 的 [`httputil.ReverseProxy`](https://pkg.go.dev/net/http/httputil#ReverseProxy)，由预览绑定对应的 Transport 经隧道拨号。连接池按转发和隧道代次隔离，旧连接下线时同时清理空闲连接。

每条数据连接设置心跳、并发流上限和拨号超时。首版由一个 Server 实例接收数据连接并处理对应预览，在线端口、票据和连接均为运行时状态。重连替换旧连接时，按连接实例清理映射，防止旧连接的退出处理移除新映射。Server 重启后，设备自动重连并重新登记，用户可重新打开预览。

验收时验证并发 HTTP 请求、流式响应和 WebSocket Upgrade。覆盖越权访问、未登记端口、证书撤销、预览关闭及断线重连，并确认大流量预览期间 Client 的执行心跳和消息依然可以独立传递。

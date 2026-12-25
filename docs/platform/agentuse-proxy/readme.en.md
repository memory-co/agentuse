# agentuse-proxy · Device port proxy

> The [node service](../nodeService/readme.en.md) owns ports. The [ingress service](../ingressService/readme.en.md) controls preview availability and expiry.

[简体中文](readme.md)

The root-level `agentuse-proxy/` directory sits alongside `harnessctl/`. Its Go binary runs independently on a registered device. It connects explicitly selected local web services to AgentUse Server. The device initiates the outbound connection, so previews can work behind NAT.

## 1. Processes and connections

| Component | Responsibility |
| --- | --- |
| `agentuse-proxy` | Load the device credentials, establish the data connection, register the local ports selected for this process, and dial them when requested. |
| AgentUse Server | Authenticate the device, track available forwards, authorize users, and serve HTTP previews. |
| AgentUse Client and `harnessctl` | Client uses `/api/client/ws` for enrollment, public key authentication, heartbeats, and execution messages. harnessctl connects to local runtimes. |

`agentuse-proxy` connects to **`GET /data`** on Server and upgrades to WebSocket using the dedicated `agentuse-proxy/2` protocol. Tunnel bytes and port registrations use this connection. The reverse proxy forwards `/data` upgrade requests from the existing HTTPS entry point to AgentUse Server.

| Step | Behavior |
| --- | --- |
| Connect | Proxy reads the Server fingerprint and private key from the profile, verifies the Server and signs the challenge. The matching public key registration determines the namespace and Client ID. |
| Register | Proxy sends the names of its configured forwards, such as `web`, in one registration. Server binds those names to the authenticated connection. Proxy keeps the local address mapping, such as `web → 127.0.0.1:3000`. |
| Access | After authorizing access, Server opens a bidirectional stream for the upstream connection and sends the forward name. Proxy looks up the address, dials it, and reports the outcome in the stream. On success, the stream carries the HTTP request and response bytes. |
| Disconnect | When Proxy exits or the connection drops, Server removes its forwards and ends its streams. Proxy reconnects with backoff, reloads credentials, and registers again. The caller decides whether it can retry an interrupted request. |

The tunnel requires inner TLS 1.3. Signatures bind to the proxy protocol, connection and TLS session. Execution proofs cannot authorize tunnels. The Server rechecks the registration before publishing ports and periodically while connected. Key reset or deletion closes the tunnel. See [Client service](../clientService/readme.en.md) and [key authentication](../../../server/internal/service/client/authentication.go).

### Device page

The device owner adds a local HTTP port in node details. Server stores the target in `v2_node_ports` and the preview in `v2_ingresses`. Ports start with owner access. [Resource permissions](../permissionService/readme.en.md) let viewers see port details, users access the application including writes, and editors toggle, rename or renew the same target. Resetting a device key or deleting the device removes its port configuration.

The execution connection carries the [enabled port list](../../../designs/v3/protocol.md) after each reconnect and each change. Client manages one separate `agentuse-proxy` process per registered device. It starts on the first enabled port, reloads an atomically written configuration, and stops when no ports remain enabled or the execution connection closes. Client retries an unexpected exit with exponential backoff from 1 to 30 seconds. If Client dies, Proxy detects EOF on its input pipe and exits. To disable managed ports locally, set `disable_device_ports: [work]` in `~/.agentuse/setting.yaml` and restart Client. This affects only `work`. For manual use, `agentuse-proxy --profile work --forward web=3000` reads the address and credentials from the [same profile](../clientService/readme.en.md).

Managed targets are restricted to `127.0.0.1`. The first registration sets `managed: true`. Each device has independent manual and managed tunnels. Server matches `port-<number>` to an enabled row, with a preview URL bound to the row ID. Changing targets invalidates all sessions. Removing access disconnects only affected users. A connected tunnel confirms registration. The first request tests the local service.

### Managed port lifetime and activity

Managed ports default to **60 minutes**. Device owners can set a lifetime in minutes or explicitly select indefinite access (`ttl_minutes=0`). Disabled ports start their timer when enabled. Server persists absolute deadlines. Reconnects, restarts and opening the preview do not extend them. At expiry the proxy refuses new grants and cancels existing streams. Every five seconds Server processes a batch of expired ports and notifies Clients. Manual entries remain disabled. Temporary AI entries are removed to release capacity. Closing a preview leaves the local application running. Standalone `--forward` entries remain locally managed.

First [report the process or container](../nodeService/readme.en.md) with `context node report`. Use the returned `node_id` as `NODE_ID`. The preview belongs to the child while the parent Client handles forwarding.

An active Run can use `context port open 7788 --node "$NODE_ID" --name demo --ttl 60` on its own execution device when the conversation owner owns that device. The port is private for 1 to 1440 minutes. Only the same agent in the same conversation can renew it. Editing it in the device page transfers control to the owner. The preview can outlive the Run. Use `device_path` to direct the user to the device page for authorized launch.

Suppose child C opens a port on device B. Its creating coordinator in parent P can run `context port list` on device A and `context port close "$PORT_ID"` to close that port on B. The [port service](../../../server/internal/service/ingress/port_events.go) derives identity from the authenticated user or accepted Run. It writes `v2_operations` in the same transaction as the change. The close event identifies P, A and the acting Run separately from the target C, P and B. The port ID connects the events even after deletion. The history API maps `user`, `agent` and `system` to `human`, `ai` and `system`. A `preview` event records issuing a launch page separately from opening the mapping. Owners can view the latest 100 events. No tickets, cookies or traffic content enter this log.

## 2. Ports and preview access

- The device operator configures one or more named forwards. The destination is a specified TCP port at `127.0.0.1` or `::1`. Proxy resolves it using its local mapping.
- Server identifies each forward by `(namespace, device_id, managed, name)`. The device owner can open and close previews. Each preview has its own user and namespace grants and data requests check current membership. Existing device and agent sharing settings govern their respective features.
- **Default path mode.** Leave `proxy.preview_domain` empty. Each port opens at `/proxy/<preview-id>/` on the main site. Preserve this path and the Host header at the ingress. Use HTTPS in production. Server removes the prefix before forwarding, passes it in `X-Forwarded-Prefix` and rewrites local redirects and app cookies. Configure the app for relative assets or the supplied prefix. The proxy does not rewrite HTML or JavaScript.
- **Separate domain mode.** Set `proxy.preview_domain`, `--proxy-preview-domain` or `AGENTUSE_PROXY_PREVIEW_DOMAIN` and restart Server. Each preview gets an origin such as `https://<preview-id>.preview.example.net/`. Use HTTPS on the main site and a different registrable domain with wildcard DNS and TLS for previews. Invalid domain settings fail startup.
- To open a preview, the main site issues a short-lived single-use ticket scoped to the current user and one preview and sends it to the preview origin with a POST. The preview origin exchanges it for a short-lived host-only session cookie and redirects to the preview home page. Server checks the preview and membership on proxy requests and strips platform auth headers and the preview session cookie upstream. It closes long-lived connections when a session expires, a preview closes, or access is revoked. [User service](../userService/readme.en.md) · [Workspace service](../workspaceService/readme.en.md)

### Path preview security

**Upgrade notice: the CSP sandbox for path previews is now off by default.** All path previews share the main site origin. Scripts can read browser storage on the main site and call AgentUse APIs as the viewer. Use the default only if you trust every preview application and its dependencies.

```yaml
security:
  preview:
    sandbox: false
    no_referrer: false
```

- `sandbox` enables the CSP sandbox, restricting same-origin fetch, browser storage and WebSockets.
- `no_referrer` changes Referrer-Policy from `same-origin` to `no-referrer`. Some POST requests may fail origin checks.

Set each option independently in Server settings and restart. To retain the previous behavior, enable both before upgrading. The corresponding flags are `--security-preview-sandbox` and `--security-preview-no-referrer`. Environment variables are `AGENTUSE_SECURITY_PREVIEW_SANDBOX` and `AGENTUSE_SECURITY_PREVIEW_NO_REFERRER`. Separate-domain previews are unchanged. Preview authorization and Origin checks always apply.

## 3. Libraries and connection management

The separate connection uses [`coder/websocket`](https://github.com/coder/websocket). After device authentication, [`yamux`](https://github.com/hashicorp/yamux) multiplexes byte streams over the encrypted connection. Server uses Go's [`httputil.ReverseProxy`](https://pkg.go.dev/net/http/httputil#ReverseProxy) with a transport that dials through the preview's tunnel. Connection pools are isolated by forward and tunnel generation. When a tunnel closes, Server clears its idle connections.

Each data connection has a heartbeat, a stream concurrency limit, and a dial timeout. The default receive window is 4 MiB per stream and the default concurrency limit is 16 per tunnel. Both settings are configurable at each endpoint. In the first version, one Server instance handles a device's data connection and its previews. Active forwards, manual preview definitions, tickets, and connections are runtime state. When a reconnect replaces a connection, cleanup checks the connection instance so an older connection cannot remove the replacement's mappings. After Server restarts, devices reconnect and register again, and managed previews recover automatically. Owners re-enable manual previews.

With `--config proxy.yaml`, Proxy checks the file roughly once a second. When both endpoints support hot reload, Proxy sends valid registrations on a dedicated yamux control stream inside the existing `/data` connection. Server updates routes by name and revision. Unchanged routes keep their connection pools and live connections. A port change preserves the preview URL, sends new requests to the new port, and lets in-flight requests finish. Removing a forward takes that preview offline and closes its streams. Invalid files leave the last valid mapping in effect. [Configuration example](../../../agentuse-proxy/README.md)

## 4. Operation and validation

Start `agentuse-proxy` with the device's registered credentials. Signed-in users manage previews on the main Server under `/apis/agentuse.net/v1/namespaces/{namespace}/devices/proxy`. Use `GET /forwards` to list forwards, `POST /previews` to save a preview, `POST /previews/{id}/open` to open it and `DELETE /previews/{id}` to close it. [Startup and deployment](../../../agentuse-proxy/README.md)

**Local benchmark.** The actual Konnectivity v0.37.2 binaries and a WebSocket + yamux prototype accessed the same HTTP service over TLS. Values are medians of three runs with 40 ms simulated RTT. The mixed workload used four downloads plus small requests. CPU and peak RSS cover both the proxy server and device processes.

| Transport | Single download | Mixed throughput | Small request P95 | CPU core-seconds/GiB | Peak RSS |
| --- | ---: | ---: | ---: | ---: | ---: |
| Konnectivity gRPC | 114 MiB/s | 206 MiB/s | 87 ms | 12.8 | 172 MiB |
| WebSocket + yamux, 256 KiB | 4.5 MiB/s | 18 MiB/s | 46 ms | 15.6 | 23 MiB |
| WebSocket + yamux, 4 MiB | 80 MiB/s | 228 MiB/s | 52 ms | 7.6 | 73 MiB |

gRPC delivered the faster single download. With a 4 MiB window, yamux delivered higher aggregate throughput and lower latency and resource usage on the mixed preview workload. The tests covered loopback and simulated latency. Production ingress, WAN loss, and device sizing require separate measurements. [Konnectivity v0.37.2](https://github.com/kubernetes-sigs/apiserver-network-proxy/releases/tag/v0.37.2)

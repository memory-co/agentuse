# agentuse-proxy · Device port proxy

[简体中文](readme.md)

**Design draft.** The root-level `agentuse-proxy/` directory sits alongside `harnessctl/`. Its Go binary runs independently on a registered device. It connects explicitly selected local web services to AgentUse Server. The device initiates the outbound connection, so previews can work behind NAT.

## 1. Processes and connections

| Component | Responsibility |
| --- | --- |
| `agentuse-proxy` | Load the device credentials, establish the data connection, register the local ports selected for this process, and dial them when requested. |
| AgentUse Server | Authenticate the device, track available forwards, authorize users, and serve HTTP previews. |
| AgentUse Client and `harnessctl` | Client uses `/api/client/ws` for enrollment, certificate renewal, heartbeats, and execution messages. harnessctl connects to local runtimes. |

`agentuse-proxy` connects to **`GET /data`** on Server and upgrades to WebSocket using the dedicated `agentuse-proxy/1` protocol. Tunnel bytes and port registrations use this connection. The reverse proxy forwards `/data` upgrade requests from the existing HTTPS entry point to AgentUse Server.

| Step | Behavior |
| --- | --- |
| Connect | Proxy loads the registered device certificate, private key, and CA. It verifies Server and proves possession of the device key. Server derives the workspace, device, and credential generation from the valid certificate and device record. |
| Register | Proxy sends the names of its configured forwards, such as `web`, in one registration. Server binds those names to the authenticated connection. Proxy keeps the local address mapping, such as `web → 127.0.0.1:3000`. |
| Access | After authorizing access, Server opens a bidirectional stream for the upstream connection and sends the forward name. Proxy looks up the address, dials it, and reports the outcome in the stream. On success, the stream carries the HTTP request and response bytes. |
| Disconnect | When Proxy exits or the connection drops, Server removes its forwards and ends its streams. Proxy reconnects with backoff, reloads credentials, and registers again. The caller decides whether it can retry an interrupted request. |

The data connection uses encryption and reuses the AgentUse device CA, certificate verification, and revocation records. The authentication handshake and signatures bind to the data protocol identifier. An expired, reset, or revoked credential closes the data connection. The registered Client maintains its credentials and Proxy reads them under the same operating-system user. [Device service](../deviceService/readme.en.md) · [Device certificate verification](../../../server/internal/service/device/certificates.go) · [Existing authentication handshake](../../../internal/securews/channel.go)

## 2. Ports and preview access

- In the first version, the device operator configures one or more named forwards at startup. The destination is a specified TCP port at `127.0.0.1` or `::1`. A stream request carries a registered name and Proxy resolves it using its local mapping.
- Server identifies each forward by `(workspace_id, device_id, name)`. The device owner can open and close previews. Workspace sharing is an explicit setting for each preview and data requests check current membership. Existing device and agent sharing settings govern their respective features.
- The first version serves HTTP previews. AgentUse authenticates management requests on its main site and serves previews under a separate registrable domain, such as `https://<preview-id>.preview.example.net/`. Each preview origin can serve the application's root, absolute asset paths, and WebSocket upgrades. The proxy checks browser origins on state-changing requests and WebSocket upgrades.
- To open a preview, the main site issues a short-lived single-use ticket scoped to the current user and one preview and sends it to the preview origin with an HTTPS POST. The preview origin exchanges it for a short-lived host-only session cookie and redirects to the preview home page. Server checks the preview and membership on proxy requests and strips platform auth headers and the preview session cookie upstream. It closes long-lived connections when a session expires, a preview closes, or access is revoked. [User service](../userService/readme.en.md) · [Workspace service](../workspaceService/readme.en.md)

## 3. Libraries and connection management

The separate connection uses [`coder/websocket`](https://github.com/coder/websocket). After device authentication, [`yamux`](https://github.com/hashicorp/yamux) multiplexes byte streams over the encrypted connection. Server uses Go's [`httputil.ReverseProxy`](https://pkg.go.dev/net/http/httputil#ReverseProxy) with a transport that dials through the preview's tunnel. Connection pools are isolated by forward and tunnel generation. When a tunnel closes, Server clears its idle connections.

Each data connection has a heartbeat, a stream concurrency limit, and a dial timeout. In the first version, one Server instance handles a device's data connection and its previews. Active forwards, tickets, and connections are runtime state. When a reconnect replaces a connection, cleanup checks the connection instance so an older connection cannot remove the replacement's mappings. After Server restarts, devices reconnect and register again, and users can reopen their previews.

Acceptance testing covers concurrent HTTP requests, streaming responses, WebSocket upgrades, unauthorized access, unregistered ports, revoked credentials, closed previews, and reconnects. It also verifies that high-volume previews leave execution heartbeats and message delivery responsive.

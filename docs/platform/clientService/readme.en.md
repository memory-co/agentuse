# clientService · Client service

[简体中文](readme.md)

> In the [unified design](../agentuse/readme.en.md), Client manages upstream Profiles, task delivery and `agentuse client proxy`. The same instance can enable Server for downstream connections. Both roles share local Harness, Infra and capacity. Server registers its own node without a loopback Profile. The image, settings and enrollment steps below describe current releases.

[Node service](../nodeService/readme.en.md) owns node identity and lifecycle. Client service authenticates connections and tracks harnesses. The key is `(namespace, id)` where `id` is the canonical serial. The wire field `deviceID` uses `client_id` to route work to the right connection across namespaces.

During a Run, `context node report` registers a [process or container](../nodeService/readme.en.md) under the current node. Client inspects the listener before preview and continues forwarding for the child. No additional profile or Client is needed.

## Client container image

The build workflow takes the Linux Client and port proxy from the matching Server distribution. It publishes `ghcr.io/memory-co/agentuse-client` for amd64 and arm64 with the Server tags and exports `agentuse-client-image-linux-<arch>.tar.gz` on release. Python and the built-in harnessctl adapters are included. Supply the native CLI separately.

The image runs as UID/GID 65532 and defaults to `agentuse daemon`, which needs a registered profile. For persistence, give each Client its own writable `/data`. Keep `/data/.agentuse/profiles` private. Share only the workspace and mount CLI entry points read-only at `/opt/harness/bin`. Containers in the same group share loopback networking and have separate filesystems.

The [two-container smoke test](../../../test/e2e/client-pod/README.md) applies a child Node with kubectl, registers the running Client via stdin and checks two conversation turns.

## One process, multiple profiles

Start `agentuse start` or the background service once per host. Each **profile** holds one Server, one namespace and one Client identity. The same process can connect to several Servers or several namespaces on one Server. Each connection authenticates, reconnects and reports independently. All share local execution capacity.

Both `start` and `daemon` acquire a system lock before opening any connections. Linux uses an abstract Unix socket per network namespace, macOS uses a shared file lock under `/tmp`, and Windows uses a global named mutex. Linux containers with isolated networks can run their own Client. Containers sharing the host network share its lock. Process exit releases the lock.

### Client directories

These are the main paths for a default installation. Registration, the local UI and task execution create files as needed.

```text
~/.agentuse/
├── bin/
│   ├── agentuse
│   └── agentuse-proxy
├── setting.yaml
├── profiles/
│   ├── .node-sn             # shared by local profiles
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

| Path | Purpose |
| --- | --- |
| `bin/` and `harness/` | The installer places the Client and Proxy in `bin/` by default. Built-ins ship with the Client. Local adapter packages use `harness/` |
| `setting.yaml` | Local connection selection, managed ports, UI and execution settings |
| `profiles/*.yaml` | One registration per file. Registration writes it. Client and Proxy read it. The filename stem is the local name |
| `workspace/` | Execution root. Local debugging uses `local/`. Remote conversations use separate endpoint and conversation directories. Each conversation stores work files under `workspace/` and execution records under `sessions/` |
| `ui.addr` and `ui.token` | Local UI address and login token read by `agentuse ui` |

`--config /opt/agentuse/profiles` selects a directory. Its parent holds `setting.yaml` and `harness/`. Set `session.work_root` separately to relocate the execution root. UI files stay under the current user's `~/.agentuse/`.

### Enrolling a profile

Create a Client under **Nodes** on the target Server. Write `profiles/work.yaml` as shown below and run `agentuse register --profile work`. Enter the registration's Ed25519 private key when prompted. To create the file during enrollment, run `agentuse register --profile work --server https://work.example.com`. Initial HTTP enrollment requires the trusted `--server-pin` from the Server UI if the profile has no fingerprint.

```yaml
server: https://work.example.com
namespace: default
```

The Client verifies the Server, then sends its public key and a signature over the current handshake. The Server finds the registration by its public key fingerprint and returns the Client ID and namespace. The Client checks the response and atomically writes five fields.

```yaml
server: https://work.example.com
namespace: default
client-id: dev_0123456789abcdef
server-fingerprint: <sha256-hex>
client-key-data: <base64-client-private-key-pem>
```

The registration command carries the Ed25519 private key in `TOKEN` as an OpenSSH key body. The Server generates it when creating or resetting the registration. The Client [imports the key](../../../internal/securews/device_key.go) and stores Base64-encoded PKCS#8 PEM in `client-key-data`.

`server-fingerprint` is the hexadecimal SHA-256 fingerprint of the AgentUse transport CA. Initial trust comes from `SERVER_PIN` or verified HTTPS. Only the private key is Base64-encoded in the [profile](../../../internal/clientprofile/profile.go). An address and namespace alone cannot authorize enrollment.

**Anyone with this file can act as the registered Client.** Base64 provides no secrecy. Unix files use mode `0600`. Windows restricts access to the current user. Keep profiles out of logs, repositories and attachments. If a file leaks, reset the affected registration, enroll it again and restart the Client.

### Connection selection and key management

This `setting.yaml` example connects to both Servers and disables managed ports only for `lab`. A manual proxy can reuse the profile with `agentuse-proxy --profile work --forward web=3000`.

```yaml
profiles: [work, lab]
disable_device_ports: [lab]
```

- **Startup.** Omit `profiles` to connect all registered profiles, use `profiles: [work]` for work alone, or `profiles: []` for local debugging only. The Client validates every `*.yaml` in the directory. Each normalized URL and namespace pair must be unique. Unenrolled files do not connect.
- **Inspection and renaming.** `agentuse profile list` shows configured selections. `agentuse status --profile work` checks credentials. `agentuse profile rename work office` updates references in both lists. Session paths depend on the Server URL and namespace, so renaming preserves sessions. Restart after manual changes or renaming.
- **Reconnect.** Verify the Server fingerprint and sign a new challenge. Pending enrollment expires after 24 hours. An enrolled key remains valid until reset or removal.

## 1. From registration to execution

[![One Client uses work.yaml and lab.yaml to connect to two independent Servers.](./connections.en.svg)](./connections.en.svg)

1. **Provision.** A user creates a device in the target workspace. The server saves its workspace, owner, and public-key fingerprint. The registration command returned on creation or reset contains the Ed25519 private key. Device lists omit the key.
2. **Connect.** The Client imports the key, initiates `/api/client/ws`, and proves possession. The server derives the workspace from the device identity. Once authenticated, the Client reports its version, capabilities, and locally detected harnesses. Heartbeats report execution capacity.
3. **Execute.** A conversation message pins its target Agent version, device, and harness. The server dispatches over that device's connection, and the Client calls the local harness and reports events and results. The public key proof authenticates the connection. Short-lived input or Run credentials authorize business HTTP calls such as reading context and attachments. [How dispatch and Run recording work](../runService/readme.en.md)

## 2. Connection, availability and harness access

A device is `pending` before registration, `online` while connected, and `offline` once disconnected. Recorded Runs retain their actual execution state when a device goes offline.

### Serial selection during enrollment

[Enrollment](../../../client/internal/machine/enrollment.go) selects a serial before signing. Profiles in the same installation share `profiles/.node-sn` and keep independent keys.

1. For a known node, the owner selects `target_node_id` or links a pending registration first. Set `AGENTUSE_NODE_SN` to its ID. This overrides the cache without modifying it. Managed Docker and Podman containers receive it automatically.
2. Read `.node-sn` under the profile lock. A corrupt or incompatible value stops enrollment.
3. [Container detection](../../../client/internal/machine/serial.go) checks environment, marker files and cgroups. Set `AGENTUSE_CONTAINER=1` if needed. Containers skip host firmware and `AGENTUSE_DEVICE_SN` and persist a generated `container-<uuid>`. Use a separate persistent directory for each independent container.
4. Machines probe Linux DMI and device tree, macOS ioreg or Windows BIOS. After rejecting placeholders, try `AGENTUSE_DEVICE_SN` and finally a local UUID. Cache the chosen serial.
5. [Normalization](../../../internal/protocol/node_sn.go) lowercases the serial and replaces underscores with hyphens. For example, `ABC_123` becomes `machine-abc-123`. A collision within a namespace rejects automatic enrollment.

Heartbeats update observations and never change the node ID.

### Hostname, networking and resources

**Hostname and IP addresses** are visible to people who can view the device. The hostname is stored separately from the display name. The list shows the first local address and a count of additional addresses. Device details show all reported IPv4 and IPv6 addresses.

When a remote endpoint is enabled, the Client reads the hostname and local IPs once at startup. It checks public IPv4 and IPv6 in parallel. Each lookup tries the corresponding HTTPS endpoints of ipify, icanhazip and ident.me in order, allowing up to two seconds per service. Each stops at the first valid address of the requested family. If a lookup fails, its field stays empty. With NAT or a proxy, the IP reflects the outbound address observed by the external service.

All connections and reconnects share the result in memory. Restart the Client after changing networks to refresh the addresses. Offline devices keep the last report. Resetting a device clears it.

**Account quotas** follow device visibility. The Client queries [`usage`](../../../harnessctl/README.md#23-usage--查询账号剩余额度) for adapters advertising the command on connection, installation, upgrade or reactivation and every 30 minutes alongside model discovery. Results are independent and travel in the same heartbeat. Every successful quota report refreshes the timestamp, even when the percentages stay unchanged. An explicit empty list clears the snapshot. A failed query preserves it. Token counts still come from individual Runs.

Device details show the remaining percentage, name, optional group and reset time for each limit. The UI marks the snapshot stale when the device is offline, the harness is unavailable or the report is over 35 minutes old. A limit past its reset time is also stale. Harness access alone does not expose quotas through `GET /devices/runtimes`.

**Resource usage** follows device visibility. When remote connections are enabled, a [background sampler](../../../client/internal/service/run/device_metrics.go) refreshes a shared snapshot every 10 seconds. Each connection sends the latest completed sample in its heartbeat. The first heartbeat may arrive before sampling finishes. Sampling runs independently of dispatch capacity.

| Metric | Measurement |
| --- | --- |
| Load average | OS averages over 1, 5 and 15 minutes |
| CPU | The fraction of time the CPU was busy over one second times the logical core count. An eight-core machine at 25% shows 2 / 8 cores. |
| Memory | Total physical memory minus available memory, including usage by other processes |
| Disk | Used space and capacity of the filesystem holding the Client session directory |

The Server replaces `devices.metrics` in the same write as `last_seen_at`. This field stores the latest sample. The [metric service](../metricService/readme.en.md) saves history for device charts asynchronously. Offline devices retain their last sample and timestamp. Resetting the device clears the snapshot. Missing measurements appear as a dash.

A **harness is a local execution integration**, such as Codex, Claude, or Pi. The Client reports detection through `available`. Built-in harnesses ship with the Client and report their name and availability. Custom harnesses also report their installed version and revision. Dispatch requires an online connection and an available harness the agent owner can use. Starting new work also depends on the capacity reported by the Client. Device details show detection results. Server settings show custom workspace packages and their reported revisions. The next heartbeat acknowledgement or reconnect delivers the administrator’s selection. Only missing packages require a download from the [Harness service](../harnessService/readme.en.md).

Reset revokes the old key and locks the new registration to the original node using `target_locked`. Removing the registration leaves the node intact.

**Device information access** governs details, network addresses and telemetry. Editors can rename the device. The owner and namespace administrators can manage device information access, reset credentials, upgrade and delete.

**Harness access** is set independently for each installation by the device owner. New installations default to **Only me**. Selecting **Everyone in this namespace** lets other members run their own agents on this machine through that harness. Device details, other harnesses and ports keep their own permissions.

```yaml
spec:
  harnesses:
    codex: namespace
    claude: private
```

The [permission service](../permissionService/readme.en.md) keys each installation by `node_harnesses.id`. `private` has no grants. `namespace` assigns `user` to `NamespaceMembers`. Reconnects, adapter updates and missing reports preserve the permissions. Resetting or deleting the device clears them. New installations default to private access.

Publishing an agent, submitting work and dispatching queued messages all check the agent owner's harness access. Returning a harness to private blocks new submissions for other owners and pauses queued work until sharing resumes. Already dispatched work continues. The device owner can still offer their own [shared agents](../agentService/readme.en.md).

**Ports.** The device owner configures a [device port](../agentuse-proxy/readme.en.md). Client manages the independent Proxy process. Port access is independent of device access. Resetting a key removes managed previews and retains declared targets.

An accepted Run may also open private previews on its execution device if the conversation owner owns that device. An agent coordinating a parent conversation can list and close previews from direct children it created. Server records both the acting Run and the target conversation pair. See [preview lifecycle](../agentuse-proxy/readme.en.md).

## 3. Server identity and device credentials

**Server authentication.** The [settings service](../settingService/readme.en.md) persists the Server CA, channel identity and signing keys in `v2_settings` under `server.security`. During the [handshake](../../../internal/securews/channel.go) the Client verifies the pinned CA fingerprint, transport certificate and Server signature. The Server renews its transport certificate under the same CA without changing the pin.

**First enrollment.** Provisioning creates only a pending record. The Server returns the private key body only at creation or reset. The Client signs a channel-bound challenge including hostname, SN, container flag and requested namespace. A serial and Server address alone cannot enroll a Client.

**Transaction.** The Server locks the pending fingerprint, checks expiry, namespace and target, creates a node and its self path or binds an authorized target, then deletes the pending row. Failures roll back. If the reply is lost, the same key and serial can recover the result with a fresh proof. Reset expired keys.

**Revocation.** Later authentication checks `client_public_key_hash` on the node. Reset or deletion invalidates the prior connection, Run tickets and voice bindings.

## 4. Database tables

These are the core database v2 tables. Each table name links to its Go definition.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`v2_node_pendings`](../../../server/internal/database/models/clients.go) | `client_public_key_hash` | Pending enrollment, target and 24-hour expiry |
| [`v2_nodes`](../../../server/internal/database/models/nodes.go) | `(namespace, id)` | Node and verified Client binding |
| [`v2_node_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | Permission key `id`, detection state `available`, custom package version, and its `harness_revision`, model catalog `models`, `default_model`, quota snapshot `usage` and last successful report `usage_updated_at` in Unix seconds |

The [Go query](../../../server/internal/service/nodequery/queries.go) combines registered clients and pending requests within the requested namespace using `UNION ALL`. The caller applies permission and list filters. Authentication and dispatch query `v2_nodes` directly and require both `client_id` and `client_public_key_hash`. Pending credentials cannot authorize a task.

The Client replaces `v2_nodes.capabilities` on each connection. An empty report, key reset or unbinding clears the snapshot. Heartbeats retain it. Scheduling checks the selected host for `node-docker` or `node-podman`. Per-harness capabilities and model lists remain in `v2_node_harnesses`. See [node storage](../nodeService/readme.en.md) for ports, routes and audit history.

## 5. APIs

The list accepts grouped `filters` on status, owner and sharing. Details use the same read permissions, including for shared devices. [Saved views](../viewService/readme.en.md)

Prefix management paths with `/apis/agentuse.net/v1/namespaces/{namespace}`. Users manage their own devices. Workspace admins can manage devices in that workspace. See the [Server API](../../server/api.md) for payloads and access rules.

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md). Creation in this format returns one-time registration credentials. After YAML creation, call `POST /devices/{name}/reset` to obtain the registration command.

| Scenario | Method and path |
| --- | --- |
| Read device details | `GET /devices/{id}` |
| Manage device ports | `GET /devices/{id}/ports`, `POST /devices/{id}/ports`, `PUT /devices/{id}/ports/{port_id}`, `DELETE /devices/{id}/ports/{port_id}` |
| Owner activity log | `GET /devices/{id}/ports/history` |
| Active Run previews | `GET /conversations/{id}/ports`, `POST /conversations/{id}/ports`, `POST /conversations/{id}/ports/{port_id}/close` |
| List or provision a device | `GET /devices`, `POST /devices` |
| Port sharing | `GET /deviceports` lists accessible ports. The device owner manages grants via `GET /deviceports/{id}/access` and `PUT /deviceports/{id}/access` |
| Manage sharing | `GET /devices/{id}/access` and `PUT /devices/{id}/access` |
| Reset credentials or remove a device | `POST /devices/{id}/reset`, `DELETE /devices/{id}` |
| List harness names and accessible runtimes | `GET /harnesses`, `GET /devices/runtimes`. Runtimes include the stored model list and nullable default for each authorized installation, including offline devices. |
| Set harness access | `PUT /devices/{id}/harnesses/{harness}` with `{"scope":"private"}` or `{"scope":"namespace"}` |
| Look up the latest release or request an upgrade | `GET /devices/latest-release`, `POST /devices/{id}/upgrade` |

Read status and harnesses at `GET /devices/{name}/status` and `GET /devices/{name}/harnesses`. Use `metadata.name` for `{name}`. The default mapping changes the `dev_` prefix to `dev-`. The device resource exposes the last valid machine serial or the registration-specific container serial in `status.sn`.

The device channel upgrades `GET /api/client/ws` to WebSocket and uses `agentuse-client/4`. First registration, authenticated connections, and execution reporting use this channel. [Secure channel and run access](../../../designs/v3/client-server-security.md)

## Related docs

- [Device help](../../server/devices/schema/readme.en.md) · [Client setup](../../client/cli.md#接入-server)
- [Workspace service](../workspaceService/readme.en.md) · [Historical design · Devices](../../../designs/v3/server-device.md)

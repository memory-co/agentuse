# deviceService · Device authentication service

[简体中文](readme.md)

Device service retains enrollment, certificate issuance and revocation, control channel authentication, heartbeat and harness reporting. [Node service](../nodeService/readme.en.md) manages compute resources and placement. It links existing Devices via [node_connections](../../../server/internal/database/models/node_connections.go), preserving device IDs, credential generations and harness permissions. Reset affects only that registration. See [Ingress service](../ingressService/readme.en.md) for the proposed publication design.

**A Device is a Client's execution identity in one workspace.** One Client process on a computer can connect to multiple workspaces. Each registration has its own device ID, credentials, and WebSocket connection. The Client manages one shared pool of local execution capacity.

## 1. From registration to execution

[![One Client connects to two workspaces on the same server through distinct devices, credentials, and WebSocket connections. The Client manages local harnesses and execution capacity.](./connections.en.svg)](./connections.en.svg)

1. **Provision.** A user creates a device in the target workspace. The server saves its workspace, owner, and public-key fingerprint. The registration command returned on creation or reset contains the Ed25519 private key. Device lists omit the key.
2. **Connect.** The Client imports the key, initiates `/api/client/ws`, and proves possession to get a device certificate. The server derives the workspace from the device identity. Once authenticated, the Client reports its version, capabilities, and locally detected harnesses. Heartbeats report execution capacity.
3. **Execute.** A conversation message pins its target Agent version, device, and harness. The server dispatches over that device's connection, and the Client calls the local harness and reports events and results. The device certificate authenticates the connection. Short-lived input or Run credentials authorize business HTTP calls such as reading context and attachments. [How dispatch and Run recording work](../runService/readme.en.md)

## 2. Connection, availability and harness access

A device is `pending` before registration, `online` while connected, and `offline` once disconnected. Recorded Runs retain their actual execution state when a device goes offline.

**Serial number (SN).** At startup, the Client tries once in the background with its existing privileges. Linux reads DMI `product_serial` and falls back to the device tree `serial-number`. macOS reads `IOPlatformSerialNumber`. Windows queries `Win32_BIOS.SerialNumber`. Missing, inaccessible, invalid or placeholder values yield an empty string. If the first heartbeat precedes the lookup, a later heartbeat delivers the result.

The server stores the last report in `devices.sn`. Device details and [control plane](../cloudNativeControlPlane/readme.en.md) `status.sn` follow device visibility. All registrations of the same Client receive the same host serial. Serial numbers may repeat and serve only as inventory information. Credentials continue to establish identity.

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

**Reset and deletion** both revoke certificates and disconnect the device. Reset keeps its ID, replaces the public-key fingerprint, and advances the credential generation. The Client must register again. Deletion removes the device, harness, and capability records. Historical Agent versions still reference the old device. Switching devices requires publishing a new Agent version. [Agent service](../agentService/readme.en.md)

**Device information access** governs details, network addresses and telemetry. Editors can rename the device. The owner and namespace administrators can manage device information access, reset credentials, upgrade and delete.

**Harness access** is set independently for each installation by the device owner. New installations default to **Only me**. Selecting **Everyone in this namespace** lets other members run their own agents on this machine through that harness. Device details, other harnesses and ports keep their own permissions.

```yaml
spec:
  harnesses:
    codex: namespace
    claude: private
```

The [permission service](../permissionService/readme.en.md) keys each installation by `device_harnesses.id`. `private` has no grants. `namespace` assigns `user` to `NamespaceMembers`. Reconnects, adapter updates and missing reports preserve the permissions. Resetting or deleting the device clears them. New installations default to private access.

Publishing an agent, submitting work and dispatching queued messages all check the agent owner's harness access. Returning a harness to private blocks new submissions for other owners and pauses queued work until sharing resumes. Already dispatched work continues. The device owner can still offer their own [shared agents](../agentService/readme.en.md).

**Ports.** The device owner configures a [device port](../agentuse-proxy/readme.en.md). Client manages the independent Proxy process. Port access is independent of device access. Resetting a device key removes all managed ports.

An accepted Run may also open private previews on its execution device if the conversation owner owns that device. An agent coordinating a parent conversation can list and close previews from direct children it created. Server records both the acting Run and the target conversation pair. See [preview lifecycle](../agentuse-proxy/readme.en.md).

## 3. Server identity and device credentials

**Devices trust the Server's CA.** At enrollment, the Client checks the CA fingerprint from its registration command and saves the trust root. On reconnect, it checks `ServerID` and verifies the transport certificate signed by that CA. The Server checks the device certificate against the recorded device ID, public-key fingerprint, credential generation, validity, and revocation status. After enrollment, the Client holds its own private key. [Enrollment and authentication](../../../designs/v3/client-server-security.md)

The configuration service stores the instance's device CA, transport identity, and signing keys under `server.security` in `settings`. The device service tracks device certificate registration and revocation in `device_certificates` within each device's workspace. [Configuration service](../settingService/readme.en.md)

On a restart, upgrade, or Pod replacement, the Server reads the security material from the same database. It renews the transport certificate under the original CA, whose fingerprint remains the `ServerID`. Devices with valid, unrevoked certificates can reconnect after a WebSocket interruption and report their status and capacity again.

Migration `0011_nodes_ingresses` preserves registrations, certificates and credential generations on supported databases. A separate empty database requires fresh enrollments. You can import the original CA and signing keys at first startup and verify the logged `ServerID`. Device registrations, access grants and accounts must be created again. [Initialization and recovery](../../server/database.md#服务端安全身份)

## 4. Database tables

These are the core v4 tables. Each table name links to its Go definition.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`devices`](../../../server/internal/database/models/devices.go) | `id`, linked to `workspace_id` and `user_id` | Registration identity, `public_key_hash`, `credential_generation`, connection state, hostname, IP addresses, and Client version |
| [`device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`, linked by `device_id` | Certificate generation, validity, and revocation |
| [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | Permission key `id`, detection state `available`, custom package version, and its `harness_revision`, model catalog `models`, `default_model`, quota snapshot `usage` and last successful report `usage_updated_at` in Unix seconds |
| [`device_ports`](../../../server/internal/database/models/device_ports.go) | `id`, unique `(device_id, port)` | Workspace, HTTP port, name, enabled state and timestamps, TTL, expiry and originating conversations |
| [`device_port_events`](../../../server/internal/database/models/device_ports.go) | `id` | Action, actor, Run, devices, source and parent conversations, port snapshot |
| [`device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Device-wide capabilities reported by the Client, such as remote upgrade |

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

Read status and harnesses at `GET /devices/{name}/status` and `GET /devices/{name}/harnesses`. Use `metadata.name` for `{name}`. The default mapping changes the `dev_` prefix to `dev-`. The device resource includes `status.sn` when the Client can read the hardware serial number.

The device channel upgrades `GET /api/client/ws` to WebSocket and uses `agentuse-client/3`. First registration, authenticated connections, certificate renewal, and execution reporting use this channel. [Secure channel and run access](../../../designs/v3/client-server-security.md)

## Related docs

- [Device help](../../server/devices/schema/readme.en.md) · [Client setup](../../client/cli.md#接入-server)
- [Workspace service](../workspaceService/readme.en.md) · [Historical design · Devices](../../../designs/v3/server-device.md)

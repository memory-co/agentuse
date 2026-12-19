# clientService · Client service

[简体中文](readme.md)

[Node service](../nodeService/readme.en.md) manages compute resources, placement and node bindings. Client service handles enrollment, public key authentication, control connections, heartbeats and harness reports within each namespace. [`v2_clients.node_id`](../../../server/internal/database/models/clients.go) links a registration to a node. The protocol field `deviceID` identifies that registration. See [Ingress service](../ingressService/readme.en.md) for port publication.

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

Create a Client under **Nodes → Clients** on the target Server. Write `profiles/work.yaml` as shown below and run `agentuse register --profile work`. Enter the registration's Ed25519 private key when prompted. To create the file during enrollment, run `agentuse register --profile work --server https://work.example.com`. Initial HTTP enrollment requires the trusted `--server-pin` from the Server UI if the profile has no fingerprint.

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
- **Reconnect.** Each connection rechecks the Server fingerprint and signs a fresh challenge. The private key has no scheduled expiration. Resetting a registration invalidates the previous key and authorizations issued for its generation.
- **Upgrade.** Upgrade Server, Client and Proxy together. Securely move old certificate profiles outside `profiles/` and enroll again using the original registration command. Reset the key if the command is unavailable.

## 1. From registration to execution

[![One Client uses work.yaml and lab.yaml to connect to two independent Servers.](./connections.en.svg)](./connections.en.svg)

1. **Provision.** A user creates a device in the target workspace. The server saves its workspace, owner, and public-key fingerprint. The registration command returned on creation or reset contains the Ed25519 private key. Device lists omit the key.
2. **Connect.** The Client imports the key, initiates `/api/client/ws`, and proves possession. The server derives the workspace from the device identity. Once authenticated, the Client reports its version, capabilities, and locally detected harnesses. Heartbeats report execution capacity.
3. **Execute.** A conversation message pins its target Agent version, device, and harness. The server dispatches over that device's connection, and the Client calls the local harness and reports events and results. The public key proof authenticates the connection. Short-lived input or Run credentials authorize business HTTP calls such as reading context and attachments. [How dispatch and Run recording work](../runService/readme.en.md)

## 2. Connection, availability and harness access

A device is `pending` before registration, `online` while connected, and `offline` once disconnected. Recorded Runs retain their actual execution state when a device goes offline.

### How device serial numbers (SNs) are selected

Two Client containers on one machine may see identical firmware. **Register each replica separately and keep its credentials private.** The `v2_clients.id` primary key guarantees unique `metadata.uid` values within a Server. Use the full UID for device joins and include the ServerID when combining inventories across Servers.

| Step | Selection | Result |
| --- | --- | --- |
| 1. Detect the environment | Before probing firmware, check `AGENTUSE_CONTAINER=1` and runtime markers when a remote connection is enabled | Containers use step 2 and skip steps 3–4. Machines go to step 3 |
| 2. Isolate containers | Skip host firmware and `AGENTUSE_DEVICE_SN`. Send `containerized: true` in the heartbeat | The Server ignores any reported SN and generates `container:<full UID>` from the authenticated registration |
| 3. Probe machines | On Linux, try `/sys/class/dmi/id/product_serial`, `/sys/firmware/devicetree/base/serial-number` and `/proc/device-tree/serial-number` in order. macOS uses ioreg's `IOPlatformSerialNumber`. Windows queries `Win32_BIOS.SerialNumber` | Accept the first valid candidate with existing privileges. Physical and virtual machines follow the same rules |
| 4. Machine fallback | If probes fail, read the real machine serial from the Client service environment variable `AGENTUSE_DEVICE_SN` | Leave empty if unavailable. Hostnames, IPs, MACs, disk IDs and `machine-id` can change or repeat |
| 5. Validate and store | The Server rechecks machine reports and reserves the `container:` prefix. If the first heartbeat precedes the background lookup, a subsequent heartbeat sends the result | `v2_clients.sn` stores the last valid value. Device details and [control plane](../cloudNativeControlPlane/readme.en.md) `status.sn` follow device visibility. Empty and invalid values preserve it. Resetting credentials clears it until a new report |

[Validation](../../../internal/protocol/device.go) trims surrounding whitespace and strips trailing NULs from device tree data. Reject empty values, values over 128 bytes, invalid UTF-8, control characters, all zeros or Fs, and placeholders such as `Unknown`, `System Serial Number` and `To be filled by O.E.M.`. Manufacturers can reuse serials. Two cloned VMs with the same SN keep separate registrations. There is no unique constraint on `sn`. Never merge nodes, bind credentials or claim connections based on it. [Cloud discovery](../nodeService/readme.en.md) deduplicates by namespace and cloud resource identity.

#### Containers sharing one host

[Client detection](../../../client/internal/service/run/serial.go) looks for Docker's `/.dockerenv`, Podman's `/run/.containerenv`, systemd container markers, Kubernetes service environment or ServiceAccount mounts, common Linux cgroup paths, the `container` environment variable and Windows container environment markers. Minimal images, disabled token mounts and private cgroup namespaces can hide these signals. **Set `AGENTUSE_CONTAINER=1` explicitly in container templates**. No privileged access or host DMI mount is needed.

| Scenario | Registration UID (abbreviated) | Server-generated SN |
| --- | --- | --- |
| First container on a host | `dev_a1` | `container:dev_a1` |
| Same image, second registration | `dev_b2` | `container:dev_b2` |
| Rebuild the first container and restore its own credentials | `dev_a1` | `container:dev_a1` |
| Delete the registration and create another using the old container name | `dev_c3` | `container:dev_c3` |

The container SN is unique per registration on one Server. A Client registered in several namespaces has a distinct container SN for each registration. Keep credentials out of images and give replicas separate Client state directories. Processes sharing a private key present the same identity. The Server cannot distinguish them using heartbeats alone. Reset exposed credentials and provision independent credentials for each replica.

#### Troubleshooting a missing machine serial

On Linux, run `test -r /sys/class/dmi/id/product_serial && echo readable || echo unavailable` as the Client account to check access without printing the serial. The file may be readable only by root. Check the `device SN unavailable` startup log for missing files, permissions and placeholders. Probes run once per process. After fixing permissions or configuration, restart the Client and wait for a heartbeat. Diagnostics omit serial values.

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

**Reset and deletion** both revoke keys and disconnect the device. Reset keeps its ID, replaces the public-key fingerprint, and advances the credential generation. The Client must register again. Deletion removes the device, harness, and capability records. Historical Agent versions still reference the old device. Switching devices requires publishing a new Agent version. [Agent service](../agentService/readme.en.md)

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

**Server authentication.** The [settings service](../settingService/readme.en.md) persists the Server CA, channel identity and signing keys in `v2_settings` under `server.security`. During the [handshake](../../../internal/securews/channel.go) the Client verifies the pinned CA fingerprint, transport certificate and Server signature. The Server renews its transport certificate under the same CA without changing the pin.

**Client authentication.** The Ed25519 proof covers both nonces, connection ID, Server identity, protocol and encryption policy. Inner TLS 1.3 also binds it to the current TLS session. Enrollment and authentication use distinct signature domains. The Server [checks the signature and registration](../../../server/internal/service/client/authentication.go) and derives the namespace, owner and credential generation from `v2_clients`. Unknown or reset keys cannot authenticate.

**Revocation.** Control connections, harness downloads and Proxy recheck the fingerprint and generation. Reset replaces the fingerprint and advances the generation. Deleting the registration removes the binding. Clients have no certificate or renewal job.

**Run token revocation.** Each registration starts with `credential_generation` set to 1. Reconnecting leaves it unchanged. Server records the current generation in the Run token at [dispatch](../../../server/internal/service/conversation/targets.go) and checks it against the registration on [each access](../../../server/internal/service/run/access.go). A key reset from generation 1 to 2 invalidates all generation 1 tokens even if the Client ID stays the same and the tokens have time left.

A v1 import preserves public key fingerprints and credential generations. Keep the Server security material. [Migration guide](../../server/database.md#结构版本)

## 4. Database tables

These are the core database v2 tables. Each table name links to its Go definition.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`v2_clients`](../../../server/internal/database/models/clients.go) | `id`, linked to `namespace` and `user_id` | Registration identity, `public_key_hash`, `credential_generation`, connection state, hostname, IP addresses, and Client version |
| [`v2_device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | Permission key `id`, detection state `available`, custom package version, and its `harness_revision`, model catalog `models`, `default_model`, quota snapshot `usage` and last successful report `usage_updated_at` in Unix seconds |
| [`v2_device_ports`](../../../server/internal/database/models/device_ports.go) | `id`, unique `(device_id, port)` | Workspace, HTTP port, name, enabled state and timestamps, TTL, expiry and originating conversations |
| [`v2_device_port_events`](../../../server/internal/database/models/device_ports.go) | `id` | Action, actor, Run, devices, source and parent conversations, port snapshot |
| [`v2_device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Device-wide capabilities reported by the Client, such as remote upgrade |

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

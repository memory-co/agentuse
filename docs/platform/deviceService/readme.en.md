## deviceService · Device service

**A Device is a Client's execution identity in one workspace.** One Client process on a computer can connect to multiple workspaces. Each registration has its own device ID, credentials, and WebSocket connection. The Client manages one shared pool of local execution capacity.

### 1. From registration to execution

[![One Client connects to two workspaces on the same server through distinct devices, credentials, and WebSocket connections. The Client manages local harnesses and execution capacity.](./topology.en.svg)](./topology.en.svg)

1. **Provision.** A user creates a device in the target workspace. The server saves its workspace, owner, and public-key fingerprint. The registration command returned on creation or reset contains the Ed25519 private key. Device lists omit the key.
2. **Connect.** The Client imports the key, initiates `/api/client/ws`, and proves possession to get a device certificate. The server derives the workspace from the device identity. Once authenticated, the Client reports its version, capabilities, and locally detected harnesses. Heartbeats report execution capacity.
3. **Execute.** A conversation message pins its target Agent version, device, and harness. The server dispatches over that device's connection, and the Client calls the local harness and reports events and results. The device certificate authenticates the connection. Short-lived input or Run credentials authorize business HTTP calls such as reading context and attachments. [How dispatch and Run recording work](../runService/readme.en.md)

### 2. Connection, availability, and enablement

A device is `pending` before registration, `online` while connected, and `offline` once disconnected. Recorded Runs retain their actual execution state when a device goes offline.

A **harness is a local execution integration**, such as Codex, Claude, or Pi. The Client reports `available`, while a user sets `enabled` on each device. New reports refresh availability and versions and preserve the enablement setting. Dispatch requires an online connection and an available, enabled harness. Starting new work also depends on the capacity reported by the Client. Device details show detection results. The built-in catalog in Server settings and the Client comes from the adapter manifests.

**Reset and deletion** both revoke certificates and disconnect the device. Reset keeps its ID, replaces the public-key fingerprint, and advances the credential generation. The Client must register again. Deletion removes the device, harness, and capability records. Historical Agent versions still reference the old device. Switching devices requires publishing a new Agent version. [Agent service](../agentService/readme.en.md)

**Visibility.** Devices default to `private`, so only the owner can select them when configuring an Agent. With `workspace` visibility, members can configure their own Agents to run on enabled harnesses on the device. The owner and workspace admins can change visibility, reset credentials, toggle harnesses, upgrade, and delete the device.

Switching back to `private` blocks new tasks from Agents configured on the device by other members until they switch devices or the device is shared again. Submitted tasks retain their pinned versions. Agent visibility is independent, so the device owner can still provide execution through their own shared Agents. [Agent service](../agentService/readme.en.md)

### 3. Server identity and device credentials

**Devices trust the Server's CA.** At enrollment, the Client checks the CA fingerprint from its registration command and saves the trust root. On reconnect, it checks `ServerID` and verifies the transport certificate signed by that CA. The Server checks the device certificate against the recorded device ID, public-key fingerprint, credential generation, validity, and revocation status. After enrollment, the Client holds its own private key. [Enrollment and authentication](../../../designs/v3/client-server-security.md)

The Server stores one set of security material in `server_security` for the installation across all workspaces. The record includes the device CA and its private key, the transport certificate and its private key, the execution signing key, and the browser JWT signing key. SQLite stores these in the database file by default. MySQL and PostgreSQL encrypt the record using `AGENTUSE_SECURITY_KEY` injected from the deployment Secret. The `device_certificates` table tracks registration and revocation in each device's workspace. [Database and key configuration](../../server/database.md#服务端安全身份)

On a restart, upgrade, or Pod replacement, the Server reads the security material from the same database. It renews the transport certificate under the original CA, whose fingerprint remains the `ServerID`. Devices with valid, unrevoked certificates can reconnect after a WebSocket interruption and report their status and capacity again.

When upgrading from a version that used local files, import the active `identity.json`, `access-signing.key`, and `jwtKey` on the first start and verify the logged `ServerID`. The Server stops startup if an existing database has no security record and the legacy material is incomplete, or if an encrypted record cannot be decrypted. Restoring the original material preserves device trust. If the original CA private key is lost, the affected devices must enroll again. [Migration and recovery](../../server/database.md#服务端安全身份)

### 4. Database tables

These are the core v4 tables. Each table name links to its Go definition.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`devices`](../../../server/internal/database/models/devices.go) | `id`, linked to `workspace_id` and `user_id` | Registration identity, `visibility`, `public_key_hash`, `credential_generation`, connection state, and Client version |
| [`device_certificates`](../../../server/internal/database/models/device_certificates.go) | `serial`, linked by `device_id` | Certificate generation, validity, and revocation |
| [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `(device_id, harness)` | `available`, `enabled`, native program version, and integration revision `harness_revision` |
| [`device_capabilities`](../../../server/internal/database/models/device_capabilities.go) | `(device_id, capability)` | Device-wide capabilities reported by the Client, such as remote upgrade |
| [`server_security`](../../../server/internal/database/models/server_security.go) | Server-wide singleton `id = 1` | Device CA, transport certificate and their private keys, execution signing key, browser JWT signing key |

### 5. APIs

Prefix management paths with `/api/workspaces/{workspace_id}`. Users manage their own devices. Workspace admins can manage devices in that workspace. See the [Server API](../../server/api.md) for payloads and access rules.

| Scenario | Method and path |
| --- | --- |
| List or provision a device | `GET /devices`, `POST /devices` |
| Change visibility | `PATCH /devices/{id}/visibility` |
| Reset credentials or remove a device | `POST /devices/{id}/reset`, `DELETE /devices/{id}` |
| Read or toggle harnesses | `GET /harnesses`, `PUT /devices/{id}/harnesses/{harness}` |
| Look up the latest release or request an upgrade | `GET /devices/latest-release`, `POST /devices/{id}/upgrade` |

The device channel upgrades `GET /api/client/ws` to WebSocket and uses `agentuse-client/3`. First registration, authenticated connections, certificate renewal, and execution reporting use this channel. [Secure channel and run access](../../../designs/v3/client-server-security.md)

### Related docs

- [Device help](../../server/devices/schema/readme.en.md) · [Client setup](../../client/cli.md#接入-server)
- [Workspace service](../workspaceService/readme.en.md) · [Historical design · Devices](../../../designs/v3/server-device.md)

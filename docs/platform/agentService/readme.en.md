## agentService · Agent service

> The [node proposal](../nodeService/readme.en.md) selects Node + Harness for managers and executors. Dispatch resolves a workspace Client connection. Historical versions retain their execution identities. The current behavior follows.

Users can address an Agent by the same `@ID` as its instructions, assets, or execution device change. The Agent service keeps a stable identity and a snapshot of each published configuration. New conversation bindings use the current configuration. Past executions retain the version they used.

### 1. Identity and versions

Creating an Agent also publishes version 1. The identity records its namespace, owner and current version. Each version records the name, avatar, description, manager, ordered executors, instructions, and pinned asset versions.

Select a device and harness for the manager and each executor. Search suggestions by name or ID, enter a custom endpoint’s model ID directly, or leave the field empty for the CLI default. Selecting a suggestion stores its ID. Changing the device or harness clears the model for that row. Manual entry remains available when discovery fails.

The Client runs [`harnessctl models`](../../../harnessctl/README.md#21-models--列出可用模型) asynchronously under the device account after connecting. It probes supported harnesses on installation, upgrade or reactivation and refreshes them every 30 minutes. The first successful result and subsequent changes travel with the device heartbeat. The Server stores `models` and `default_model` in `node_harnesses`. A failed probe keeps the last result. An explicit empty list clears it.

The editor reads suggestions from `GET /devices/runtimes` for installations the caller can use. Opening the picker sends no request to the device. The last report remains available offline and suggestions never restrict the model IDs that can be saved.

Owners, editors and namespace admins can select an Agent to edit and publish its configuration in the settings pane. To restore an earlier configuration, load it from **Version history** below **Recent runs** in the right sidebar, review it in the same pane, and publish it.

Each version can set `avatar` to one emoji or a JPEG thumbnail that starts with `data:image/jpeg;base64,`. An empty or omitted value uses the default avatar. The JPEG must be at most 128 pixels per side and 12 KiB before Base64 encoding. The web app accepts JPG, PNG and WebP files up to 10 MiB. It crops a centered square and uploads only the compressed thumbnail. Lists and conversations display the current avatar. Loading a previous version restores its avatar in the draft until you publish.

Publishing requires the full configuration and a `base_version_id`. When the base is current, the Server writes the version and updates the pointer in one transaction. Identical configurations return the current version. An outdated base returns 409. Restoring an earlier configuration publishes a new version.

Agents default to owner use. [Resource permissions](../permissionService/readme.en.md) grant members view, use or edit access. Tasks run on the Agent’s configured device. Revocation blocks new invocations. Submitted tasks retain the pinned version.

#### Filters and saved views

Filter Agents by creator, sharing and harness. Every condition in a group must match, and any group can qualify an Agent. A harness can match the current manager or any executor. Each Agent appears once. Harness filters only match configurations the viewer can read. Shared views respect the viewer’s permissions.

After changing filters, click **Save view** on the left. On the first save, choose a personal or workspace view. Saving changes to your own view replaces its filters and keeps the link. Other members can copy a shared view from its menu. [View service](../viewService/readme.en.md)

### 2. Manager and executors

Every version defines one `manager` and 1–64 ordered `executors`. Each entry sets a device, a CLI harness and an optional model. An empty model uses the CLI default.

Single mode chooses a permitted, available executor at random on the first assignment, giving online devices priority. If every eligible device is offline, the message queues for one of them. A collaborative root uses the Agent’s manager. That manager lists available executors and run statistics from the same conversation tree with `agentuse harness context conversation executors`, then selects an executor by its version-local number with `agentuse harness context conversation create --executor N MESSAGE`. Each child keeps its selected runtime and the same Agent identity. Assigning a different executor requires a new child and a handoff of the task context.

The Server pins the Agent version and runtime for each conversation and Agent, including later messages and child results. New bindings use the current Agent version. An offline import preserves existing bindings. Upgrade Server and Client together.

### 3. Devices, assets, and execution

- **Device and harness.** When publishing a version, submitting work or dispatching a message, the Server checks that the Client detected the harness and the agent owner may use it on that specific device. Switching devices requires publishing a new configuration. Historical versions retain their original device and harness. [Device service](../clientService/readme.en.md)
- **Assets.** Each Agent version pins an ordered list of up to 64 `asset_id` and `asset_version` pairs. Publish a new Agent version to change the list. [Asset service](../assetService/readme.en.md)
- **Conversations and execution.** When saving a message, the Server pins each target's `agent_version_id`, `device_id`, `harness`, and model from the binding. The Client takes the runtime from the delivery and fetches the pinned instructions and assets using its execution credentials. Deleting an Agent removes it from recipient selection and keeps its versions available for tracing past execution. [Conversation service](../conversationService/readme.en.md) · [Execution service](../runService/readme.en.md)

### 4. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`agents`](../../../server/internal/database/models/agents.go) | Primary key `id`, with `namespace`, `user_id`, and `current_version_id` | Stable identity, owner, current version, and soft-deletion state |
| [`agent_versions`](../../../server/internal/database/models/agent_versions.go) | Primary key `id`, unique `(agent_id, version)` | Immutable configuration with `manager`, ordered `executors`, and instructions |
| [`agent_assets`](../../../server/internal/database/models/agent_assets.go) | Primary key `(agent_version_id, asset_id)`, unique `(agent_version_id, position)` | Pinned `asset_version` and load order for each asset |

### 5. API

All paths are under `/apis/agentuse.net/v1/namespaces/{namespace}`. Regular users manage their own Agents. Workspace admins can manage Agents in their workspace. [Server API](../../server/api.md)

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md).

| Task | Method and path |
| --- | --- |
| List or create Agents | `GET /agents`, `POST /agents` |
| Read the current configuration | `GET /agents/{id}` |
| List recent runs | `GET /agents/{id}/runs` |
| Manage sharing | `GET /agents/{id}/access` and `PUT /agents/{id}/access` |
| Publish a configuration or list version history | `POST /agents/{id}/versions`, `GET /agents/{id}/versions` |
| Read a pinned version | `GET /agents/{id}/versions/{version_id}` |
| Delete an Agent | `DELETE /agents/{id}` |

Recent runs lists the 10 newest runs for this Agent in the workspace, including runs from pinned versions and child conversations. Select a run to open its first input in a new tab. The list contains summaries only. The conversation loads run events on demand.

The optional `filters` query parameter on `GET /agents` accepts a URL-encoded JSON array. Use an account ID from `GET /users/filter-people` for `user_id`. This example matches Agents usable by the namespace with Codex or Agents owned by Alice.

```json
[
  [{"field":"access","value":"namespace"},{"field":"harness","value":"codex"}],
  [{"field":"user_id","value":"alice"}]
]
```

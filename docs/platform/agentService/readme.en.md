## agentService · Agent service

Users can address an Agent by the same `@ID` as its instructions, skills, or execution device change. The Agent service keeps a stable identity and a snapshot of each published configuration. New messages use the current configuration, while past executions can be traced back to the version they used.

### 1. Identity and versions

Creating an Agent also publishes version 1. The identity records its workspace, owner, visibility, and current version. Each version records the name, description, device, harness, model choice, instructions, and pinned skill versions. An empty model lets the harness use its native default.

Publishing requires the full configuration and a `base_version_id`. When the base is current, the Server writes the version and updates the pointer in one transaction. Identical configurations return the current version. An outdated base returns 409. Restoring an earlier configuration publishes a new version.

Agents default to `private`, which limits use to the owner in their own conversations. `workspace` lets members use the Agent in their conversations while tasks run on the configured device. Execution credentials are scoped to the caller's conversation. Configuration and version history are managed by the owner or workspace admins. Visibility can change independently of configuration versions. Switching to `private` blocks new calls from other members, and submitted tasks retain their pinned version.

### 2. Devices, skills, and execution

- **Device and harness.** An Agent can run on a device belonging to its owner or a shared device in the workspace. Publishing versions and submitting new tasks checks device access and whether the harness is available and enabled. Switching devices requires publishing a new configuration. Historical versions retain their original device and harness. [Device service](../deviceService/readme.en.md)
- **Skills.** Each Agent version holds an ordered list of specific `skill_version_id` references. Skills are published independently. Updating a skill dependency requires publishing a new Agent version.
- **Conversations and execution.** When saving a message, the Server pins each target's `agent_version_id`, `device_id`, and `harness`. The Client reads the pinned configuration using its execution credentials. Deleting an Agent removes it from recipient selection and keeps its versions available for tracing past execution. [Conversation service](../conversationService/readme.en.md) · [Execution service](../runService/readme.en.md)

### 3. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`agents`](../../../server/internal/database/models/agents.go) | Primary key `id`, with `workspace_id`, `user_id`, and `current_version_id` | Stable identity, owner, `visibility`, current version, and soft-deletion state |
| [`agent_versions`](../../../server/internal/database/models/agent_versions.go) | Primary key `id`, unique `(agent_id, version)` | Immutable configuration with `device_id`, `harness`, model, and instructions |
| [`agent_version_skills`](../../../server/internal/database/models/agent_version_skills.go) | Primary key `(agent_version_id, skill_id)`, unique `(agent_version_id, position)` | Pinned `skill_version_id` and load order for each skill |

### 4. API

All paths are under `/api/workspaces/{workspace_id}`. Regular users manage their own Agents. Workspace admins can manage Agents in their workspace. [Server API](../../server/api.md)

| Task | Method and path |
| --- | --- |
| List or create Agents | `GET /agents`, `POST /agents` |
| Read the current configuration | `GET /agents/{id}` |
| Set visibility | `PATCH /agents/{id}/visibility` with `visibility` |
| Publish a configuration or list version history | `POST /agents/{id}/versions`, `GET /agents/{id}/versions` |
| Read a pinned version | `GET /agents/{id}/versions/{version_id}` |
| Delete an Agent | `DELETE /agents/{id}` |

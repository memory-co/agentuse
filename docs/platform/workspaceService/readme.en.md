## workspaceService · Workspace service

**A workspace defines who owns and can access a set of business records on the Server.** One person can use the same account to manage members in one workspace and participate in conversations in another.

[![The same account is an administrator in Default and a regular member in Research. Each workspace owns its own business records.](./topology.en.svg)](./topology.en.svg)

### 1. Initialization and membership

- A fresh v4 database starts with a workspace whose ID is `default` and whose initial name is `Default`. An instance administrator can create another workspace and becomes its first administrator. Renaming a workspace preserves the ID used in links.
- An account joins workspaces through `workspace_members`. The `admin` and `user` roles are specific to each membership. Workspace administrators can rename their workspace, add or remove members, and update member roles. Each workspace needs at least one administrator after a removal or downgrade.
- The instance role governs workspace creation and instance-wide administration. For a workspace API request, the Server resolves membership and role before checking access to the requested resource.

### 2. Record ownership and connections

Conversations, Issues, devices, Agents, skills, and execution records each belong to a `workspace_id`. Binding an Issue to a conversation or selecting a device for an Agent checks ownership within that workspace. An account has one instance-wide login identity. The account record's owning workspace and its memberships are stored separately.

The browser loads memberships from `GET /api/workspaces`. Deep links use `/{workspace_id}/...`, while workspace API requests use `/api/workspaces/{workspace_id}/...`. Switching workspaces from the avatar menu changes the browser query cache and WebSocket subscription. Notifications identify changed resources in that space. Reading a resource still requires its normal access checks.

One Client can register with multiple workspaces on the same Server URL. Each registration has its own device ID, credentials, and WebSocket connection. The Server derives the workspace from the authenticated device identity. Local execution capacity is managed by the shared Client process. [Device service and workspace connections](../deviceService/readme.en.md)

### 3. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`workspaces`](../../../server/internal/database/models/workspaces.go) | `id`, with `created_by` identifying the creator | Workspace identity, display name, and creation record |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | Account membership and workspace role |
| [`users`](../../../server/internal/database/models/users.go) | `id`, with `workspace_id` identifying where the account record belongs | Instance-wide login identity and instance role |

### 4. APIs

| Scenario | Method and path |
| --- | --- |
| List the current account's workspaces | `GET /api/workspaces` |
| Create a workspace | `POST /api/workspaces`, requires an instance administrator |
| Rename a workspace | `PATCH /api/workspaces/{workspace_id}` |
| Add an existing account or change its role | `PUT /api/workspaces/{workspace_id}/members/{id}` |
| Remove a member | `DELETE /api/workspaces/{workspace_id}/members/{id}` |

Renaming and membership management require the target workspace's administrator role. [Server API](../../server/api.md) · [Conversation service](../conversationService/readme.en.md) · [View service](../viewService/readme.en.md) · [User service](../userService/readme.en.md)

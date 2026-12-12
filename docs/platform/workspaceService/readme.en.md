## workspaceService · Workspace service

**A workspace defines who owns and can access a set of business records on the Server.** One person can use the same account to manage members in one workspace and participate in conversations in another.

[![The same account is an administrator in Default and a regular member in Research. Each workspace owns its own business records.](./topology.en.svg)](./topology.en.svg)

### 1. Initialization and membership

- A fresh v4 database starts with a workspace named `Default` whose ID is `default`. An instance administrator can create another workspace and becomes its first administrator. The name and the ID used in links are fixed at creation.
- An account joins workspaces through `workspace_members`. The `admin` and `user` roles are specific to each membership. Workspace administrators can add or remove members and update member roles. Each workspace needs at least one administrator after a removal or downgrade.
- The instance role governs workspace creation and instance-wide administration. For a workspace API request, the Server resolves membership and role before checking access to the requested resource.

### 2. Record ownership and connections

Conversations, Issues, devices, Agents, assets, and execution records each belong to a `workspace_id`. Binding an Issue to a conversation or selecting a device for an Agent checks ownership within that workspace. An account has one instance-wide login identity. The `workspace_members` table records which workspaces the account joins and its role in each.

The browser loads memberships from `GET /api/v1/namespaces`. Deep links use `/{namespace}/...`, while workspace API requests use `/apis/agentuse.net/v1/namespaces/{namespace}/...`. Switching workspaces from the avatar menu changes the browser query cache and WebSocket subscription. Notifications identify changed resources in that space. Reading a resource still requires its normal access checks.

Use the workspace ID (for example, `default`) as `{namespace}`. The database keeps `workspace_id`. The web app reads a Namespace list and sends `Accept: application/vnd.agentuse.dto+json` when creating a workspace.

One Client can register with multiple workspaces on the same Server URL. Each registration has its own device ID, credentials, and WebSocket connection. The Server derives the workspace from the authenticated device identity. Local execution capacity is managed by the shared Client process. [Device service and workspace connections](../deviceService/readme.en.md)

Workspace administrators set the item definition in General settings. The configured code is part of the URL. [Item service](../itemService/readme.en.md)

### 3. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`workspaces`](../../../server/internal/database/models/workspaces.go) | `id`, with `created_by` identifying the creator | Workspace identity, creation record, item URL code, and item name |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | Account membership and workspace role |

`workspace_members.user_id` identifies the instance-wide account. The User service manages account identity and credentials. [User service](../userService/readme.en.md)

### 4. APIs

| Scenario | Method and path |
| --- | --- |
| List the current account's workspaces | `GET /api/v1/namespaces` |
| Create a workspace | `POST /api/v1/namespaces`, requires an instance administrator |
| Add an existing account or change its role | `PUT /api/v1/namespaces/{namespace}/members/{id}` |
| Remove a member | `DELETE /api/v1/namespaces/{namespace}/members/{id}` |
| Configure the item name, code and icon | `PUT /api/v1/namespaces/{namespace}/item-definition` |

Membership management requires the target workspace's administrator role. [Server API](../../server/api.md) · [Conversation service](../conversationService/readme.en.md) · [View service](../viewService/readme.en.md)

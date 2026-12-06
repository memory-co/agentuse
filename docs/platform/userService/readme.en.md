## userService · User service

**An account signs in to a Server with one email address and can join multiple workspaces.** The user service manages account identity and credentials. For a workspace request, the Server then checks the account's membership role and access to the requested resource.

### Accounts and memberships

- Account IDs and names are unique on a Server. An integration can supply its existing user ID. When the ID is omitted, the Server generates a UUID.
- Creating an account also creates a membership in the workspace. An account created within a workspace has the regular instance role and can hold the administrator role in that workspace.
- When an existing account joins another workspace, the workspace service adds a membership. The same account can be an administrator in Default and a regular member elsewhere. [Workspace service](../workspaceService/readme.en.md)

### Login and credentials

1. Every account requires an email address. Email addresses are unique on the Server and matched case-insensitively. A workspace administrator enters the member's email, and the Server creates the account and membership and returns a password setup link.
2. The member opens the link and chooses a password. The browser reads the one-time password from the URL fragment and clears the fragment. The Server stores the new password hash, clears the one-time password hash, and creates a browser session in one transaction.
3. The browser uses an HttpOnly session cookie. Signing out revokes that session. SDK and API clients use separate `Authorization: Bearer <token>` credentials.

### Database tables

| Table source | Primary key | Responsibility |
| --- | --- | --- |
| [`users`](../../../server/internal/database/models/users.go) | `id` | Account name, instance role, unique email, and separate `token_hash`, `one_time_password_hash`, and `password_hash` fields |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | Workspace membership and the account's role in that workspace |
| [`browser_sessions`](../../../server/internal/database/models/browser_sessions.go) | `token_hash` | Account and session expiration |

### API

| Action | Method and path |
| --- | --- |
| Invite a member by email | `POST /api/workspaces/{workspace_id}/users/invitations`, requires a workspace administrator |
| Sign in or choose a password on first sign-in | `POST /api/login/email`. After verifying the one-time password, submit again with `new_password` |
| Sign out of the browser | `POST /api/logout` |
| Read the current account | `GET /api/me` |
| List members or create an account in a workspace | `GET` / `POST /api/workspaces/{workspace_id}/users`, requires a workspace administrator |
| Reset a workspace member's API token | `POST /api/workspaces/{workspace_id}/users/{id}/token`, requires an instance administrator with administrative access to the workspace |

On supported business endpoints, workspace administrators can use `X-Agentuse-User` to act as another member of the workspace. The Server validates the signed-in account and target membership before processing the request as the target member. [Server API](../../server/api.md)

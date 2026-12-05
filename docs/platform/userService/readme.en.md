## userService · User service

**An account uses one login credential on a Server and can join multiple workspaces.** The user service manages account identity and credentials. For a workspace request, the Server then checks the account's membership role and access to the requested resource.

### Accounts and memberships

- Account IDs and names are unique on a Server. An integration can supply its existing user ID. When the ID is omitted, the Server generates a UUID.
- Creating an account also creates a membership in the workspace. An account created within a workspace has the regular instance role and can hold the administrator role in that workspace.
- When an existing account joins another workspace, the workspace service adds a membership. The same account can be an administrator in Default and a regular member elsewhere. [Workspace service](../workspaceService/readme.en.md)

### Login and credentials

1. The Server returns the login token and link when it creates an account and stores the token hash in the database. The administrator password configured during installation uses the same credential check.
2. The web app uses an HttpOnly cookie after login. SDK and API clients send `Authorization: Bearer <token>`. The Server resolves the account from the current token on each request.
3. Resetting a token immediately invalidates the previous token and any cookie that carries it. Logging out clears the cookie in the current browser.

### Database tables

| Table source | Primary key | Responsibility |
| --- | --- | --- |
| [`users`](../../../server/internal/database/models/users.go) | `id` | Account name, instance role, the account record's home `workspace_id`, and `token_hash` |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | Workspace membership and the account's role in that workspace |

### API

| Action | Method and path |
| --- | --- |
| Sign in or sign out of the browser | `POST /api/login`, `POST /api/logout` |
| Read the current account | `GET /api/me` |
| List members or create an account in a workspace | `GET` / `POST /api/workspaces/{workspace_id}/users`, requires a workspace administrator |
| Reset a workspace member's login token | `POST /api/workspaces/{workspace_id}/users/{id}/token`, requires an instance administrator with administrative access to the workspace |

On supported business endpoints, workspace administrators can use `X-Agentuse-User` to act as another member of the workspace. The Server validates the signed-in account and target membership before processing the request as the target member. [Server API](../../server/api.md)

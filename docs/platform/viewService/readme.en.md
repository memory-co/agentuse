## viewService · View service

A view describes how to filter and present the resources in a feature. **Created by me** is a filter preset for Issues. **List** and **Board** are different presentations of the same matching resources. Switching views leaves the Issues themselves untouched.

### Current views

| Feature | Views | Storage |
| --- | --- | --- |
| Explore | Inbox and Overview | Built-in entry points |
| Issues | Presets such as Created by me, Participating, and Open, plus named personal and shared views | Only user-saved views are written to `views` |
| Agents | Created by me, All, and per-Harness views | Presets generated from the current data |
| Devices | My devices, All, and connection states | Built-in filters |
| Models | Used by me, All, Run failures, and Not reported | Built-in filters |
| Assets | My assets, All, and filters for Skills and file assets | Built-in filters |
| Navigation | Mobile bottom bar and desktop sidebar | Separate personal settings in `views` |

A personal Issue view is visible to its creator. A shared view exposes the configuration within the workspace. The Server still queries the Issues each viewer can access. For example, **Created by me** applies to the person using the view. The list reflects current Issue data and execution status.

### Database table

All saved views live in [`views`](../../../server/internal/database/models/views.go). Its composite primary key is `(workspace_id, kind, owner, view_key)`, with the account ID stored in `owner`. The `name` and `public` columns hold the display name and sharing scope. The `config` column stores JSON.

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `issue` | UUID of the saved view | `created_by`, `follower`, `conversation_member`, `match_any_person`, `status`, `execution`, and `layout` (list or board) |
| `navigation` | `mobile` or `desktop` | Ordered `items` array containing pinned shortcuts on mobile or all shortcuts on desktop |

Both navigation views belong to the signed-in account and are available across devices in the same workspace. With no saved mobile view, Explore and Agents are pinned and More opens all other sections. With no saved desktop view, all sections appear in the default order. If more features add saved views, they can use their own `kind` in this table.

### API

| Action | Method | Path |
| --- | --- | --- |
| Read views | `GET` | `/api/workspaces/{workspace_id}/views?kind={kind}`, with an optional `key` filter |
| Save a view | `POST` | `/api/workspaces/{workspace_id}/views` |
| Delete an issue view you saved | `DELETE` | `/api/workspaces/{workspace_id}/views/{key}` |

Reads return an array of views. Each record contains `kind`, `key`, `owner`, `name`, `public`, and `config`. A save returns the saved record.

- **Issues** use `kind: "issue"` with a name, sharing scope, and filter configuration. The Server assigns a UUID. Members can read their own views and workspace-shared views.
- People filters store the selected account IDs. A shared view uses the same accounts for every viewer, subject to each viewer's item access. Set `match_any_person: true` to match any populated people condition. Status and execution conditions still apply. Existing personal-scope filters use the view owner's account when opened.
- **Navigation** uses `kind: "navigation"` with `key: "mobile"` or `key: "desktop"` for the signed-in account. Supply an ordered list in `config`, such as `{"items":["explore","agents"]}`. Mobile accepts an empty list, with every section still available from More. Desktop requires the full order of all six sections.

Features that add saved views can register their own `kind` and configuration validation and use these same endpoints.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

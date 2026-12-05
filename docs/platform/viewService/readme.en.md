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
| Assets | My assets, All, and filters for Skills, repositories, and artifacts | Built-in filters |
| Navigation | Mobile bottom bar and desktop sidebar | Separate personal settings in `views` |

A personal Issue view is visible to its creator. A shared view exposes the configuration within the workspace. The Server still queries the Issues each viewer can access. For example, **Created by me** applies to the person using the view. The list reflects current Issue data and execution status.

### Database table

All saved views live in [`views`](../../../server/internal/database/models/views.go). Its composite primary key is `(workspace_id, kind, owner, view_key)`, with the account ID stored in `owner`. The `name` and `public` columns hold the display name and sharing scope. The `config` column stores JSON.

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `issue` | UUID of the saved view | `scope`, `status`, and `execution` filters, plus `layout` (list or board) |
| `navigation` | `mobile` or `desktop` | Ordered `items` array containing pinned shortcuts on mobile or all shortcuts on desktop |

Both navigation views belong to the signed-in account and are available across devices in the same workspace. With no saved mobile view, Explore and Agents are pinned and More opens all other sections. With no saved desktop view, all sections appear in the default order. If more features add saved views, they can use their own `kind` in this table.

### API

| Action | Method | Path |
| --- | --- | --- |
| List or save Issue views | `GET` / `POST` | `/api/workspaces/{workspace_id}/issues/views` |
| Read or save one navigation view | `GET` / `PUT` | `/api/workspaces/{workspace_id}/views/navigation/{surface}` |

Save navigation with an ordered list such as `{"items":["explore","agents"]}`. Mobile accepts an empty list, with every section still available from More. Desktop requires the full order of all six sections.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

## viewService · View service

A view describes how to filter and present the resources in a feature. **List** and **Board** are different presentations of the same matching resources. Switching views leaves the Issues themselves untouched.

### Current views

| Feature | Views | Storage |
| --- | --- | --- |
| Explore | Inbox and Overview | Built-in entry points |
| Issues | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Agents | Created by me, All, and per-Harness views | Presets generated from the current data |
| Devices | My devices, All, and connection states | Built-in filters |
| Models | Used by me, All, Run failures, and Not reported | Built-in filters |
| Assets | My assets, All, and filters for Skills and file assets | Built-in filters |
| Navigation | Mobile bottom bar and desktop sidebar | Separate personal settings in `views` |

The item page initially shows all accessible items. Personal and shared views both start empty. Selecting a view changes the URL to `/{workspace_id}/{item_code}?view_key={key}`. The link points to the saved view, and opening an item keeps the key in the URL. Workspace members can open shared views. Personal views are visible only to their owner. Only the owner can replace filters or delete the view.

### Database table

All saved views live in [`views`](../../../server/internal/database/models/views.go). Its composite primary key is `(workspace_id, kind, owner, view_key)`, with the account ID stored in `owner`. The `name` and `public` columns hold the display name and sharing scope. The `config` column stores JSON.

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `issue` | UUID of the saved view | `layout` (list or board) and `filters` (condition groups) |
| `navigation` | `mobile` or `desktop` | Ordered `items` array containing pinned shortcuts on mobile or all shortcuts on desktop |

Both navigation views belong to the signed-in account and are available across devices in the same workspace. With no saved mobile view, Explore and Agents are pinned and More opens all other sections. With no saved desktop view, all sections appear in the default order. If more features add saved views, they can use their own `kind` in this table.

### API

| Action | Method | Path |
| --- | --- | --- |
| Read views | `GET` | `/api/workspaces/{workspace_id}/views?kind={kind}`, with an optional `key` filter |
| Create an issue view or save navigation settings | `POST` | `/api/workspaces/{workspace_id}/views` |
| Update the filters of an issue view you saved | `PATCH` | `/api/workspaces/{workspace_id}/views/{key}` |
| Delete an issue view you saved | `DELETE` | `/api/workspaces/{workspace_id}/views/{key}` |

Reads return an array of views. Each record contains `kind`, `key`, `owner`, `name`, `public`, and `config`. A save returns the saved record.

- **Issues** use `kind: "issue"` with a name, sharing scope, and filter configuration. The Server assigns a UUID. Members can read their own views and workspace-shared views.
- To update a saved view, send `{"filters":[...]}`. The Server replaces its filters and returns the same view with its saved name, visibility, and layout. Send `{"filters":[]}` to clear the conditions.
- Each nonempty array in `filters` is one group. An issue must match every condition in at least one group. A condition holds a `field` and `value`. `created_by` and `follower` store account IDs, `status` accepts `open` or `closed`, and `tag` stores a workspace tag ID. Omit `filters` or pass an empty array to show all accessible issues. Shared views use the saved account IDs and each viewer's item access.
- **Navigation** uses `kind: "navigation"` with `key: "mobile"` or `key: "desktop"` for the signed-in account. Supply an ordered list in `config`, such as `{"items":["explore","agents"]}`. Mobile accepts an empty list, with every section still available from More. Desktop requires the full order of all six sections.

The following Issue view matches open issues created by Alice or any issue followed by Bob.

```json
{
  "layout": "list",
  "filters": [
    [{"field": "created_by", "value": "alice"}, {"field": "status", "value": "open"}],
    [{"field": "follower", "value": "bob"}]
  ]
}
```

The `filters` query parameter of `GET /api/workspaces/{workspace_id}/issue` accepts the same condition array as a JSON string. Conversation execution status is for display only. On upgrade, the Server removes conversation membership and execution conditions from saved views and keeps the remaining filters. If no conditions remain, the view shows all accessible items.

Features that add saved views can register their own `kind` and configuration validation and use these same endpoints.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

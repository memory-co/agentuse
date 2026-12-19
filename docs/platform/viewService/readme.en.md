## viewService · View service

A view describes how to filter and present the resources in a feature. **List** and **Board** are different presentations of the same matching resources. Switching views leaves the Issues themselves untouched.

### Current views

| Feature | Views | Storage |
| --- | --- | --- |
| Explore | Inbox and Overview | Built-in entry points |
| Issues | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Agents | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Nodes and Clients | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Models | Used by me, All, Run failures, and Not reported | Built-in filters |
| Assets | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Pages | Personal and shared views saved by users | Only user-saved views are written to `views` |
| Navigation | Mobile bottom bar and desktop sidebar | Separate personal settings in `views` |

Items, Agents, Nodes, Clients, Assets and Pages each start with all accessible records and empty personal and shared view lists. Changing a filter reveals **Save view** on the left. The first save asks for a name and visibility and shows the filters. When editing your own saved view, **Save view** replaces the filters and keeps the same link.

- Item views use `/{namespace}/{item_code}?view_key={key}`.
- Agent views use `/{namespace}/agents?view_key={key}`. Opening an Agent keeps the view key and adds `agent_id`.
- Node views use `/{namespace}/node?view_key={key}`. Details add `node_name`.
- Client views use `/{namespace}/node/clients?view_key={key}`. Details add `device_id`.
- Asset views use `/{namespace}/assets?view_key={key}`. Details add `asset_id`.
- Page views use `/{namespace}/pages?view_key={key}`. Opening a dashboard keeps the view at `/{namespace}/pages/{name}?view_key={key}`.

Members can open and copy shared views. Only the owner can open a personal view, replace a view’s filters or delete it. Links resolve to the saved configuration. Unsaved changes stay local to the page. The frontend reads the view and sends its `filters` to the corresponding list endpoint. Each service applies those filters within the viewer’s permissions.

### Database table

All saved views live in [`v2_views`](../../../server/internal/database/models/views.go). Its composite primary key is `(namespace, kind, owner, view_key)`, with the account ID stored in `owner`. The `name` and `public` columns hold the display name and sharing scope. The `config` column stores JSON.

The `category` column scopes named views to a registered [category](../routerService/readme.en.md) or the full module when empty. Send the key on creation and as a query parameter when listing views. Clearing the filters keeps this scope.

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `item` | UUID of the saved view | `layout` (list or board) and `filters` (condition groups) |
| `agent` | UUID of the saved view | `filters` (condition groups) |
| `device` | UUID of the saved view | `filters` (condition groups) |
| `asset` | UUID of the saved view | `filters` (condition groups) |
| `page` | UUID of the saved view | `filters` (condition groups) |
| `navigation` | `mobile` or `desktop` | Ordered `items` array containing pinned shortcuts on mobile or all shortcuts on desktop |

Both navigation views belong to the signed-in account and are available across devices in the same workspace. With no saved mobile view, Explore and Agents are pinned and More opens all other sections. With no saved desktop view, all sections appear in the default order. If more features add saved views, they can use their own `kind` in this table.

### API

| Action | Method | Path |
| --- | --- | --- |
| Read views | `GET` | `/apis/agentuse.net/v1/namespaces/{namespace}/views?kind={kind}`, with an optional `key` filter |
| Create an Item, Agent, Device, Asset or Page view, or save navigation settings | `POST` | `/apis/agentuse.net/v1/namespaces/{namespace}/views` |
| Update the filters of an Item, Agent, Device, Asset or Page view you saved | `PATCH` | `/apis/agentuse.net/v1/namespaces/{namespace}/views/{key}` |
| Delete an Item, Agent, Device, Asset or Page view you saved | `DELETE` | `/apis/agentuse.net/v1/namespaces/{namespace}/views/{key}` |

Reads return an array of views. Each record contains `kind`, `key`, `owner`, `name`, `public`, and `config`. A save returns the saved record.

- **Issues** use `kind: "item"` with a name, sharing scope, and filter configuration. The Server assigns a UUID. Members can read their own views and workspace-shared views.
- To update a saved view, send `{"filters":[...]}`. The Server replaces its filters and returns the same view with its saved name, visibility, and layout. Send `{"filters":[]}` to clear the conditions.
- Each nonempty array in `filters` is one group. An issue must match every condition in at least one group. A condition holds a `field` and `value`. `created_by` and `follower` store account IDs, `status` accepts `open` or `closed`, and `tag` stores a workspace tag ID. Omit `filters` or pass an empty array to show all accessible issues. Shared views use the saved account IDs and each viewer's item access.
- **Agents** use `kind: "agent"` with `config.filters` on `user_id` (creator account ID), `access` (`private`, `shared`, `namespace`), and `harness` (harness name). An empty array matches all accessible Agents. Harness filters only match configurations the viewer can read. [Agent service](../agentService/readme.en.md)
- **Nodes** use `kind: "node"`. Filter by `type`, `management` and `provider`.
- **Clients** use `kind: "device"`. Filter by `status` (`pending`, `online`, `offline`), `user_id` or `access` (`private`, `shared`, `namespace`). A device may leave the active view when its status changes. Its open details remain available while the viewer has access. [Device service](../clientService/readme.en.md)
- **Assets** use `kind: "asset"`. Filter by `kind` (`file`, `skill`, `database`, `repository`), `owner` or `access` (`private`, `shared`, `namespace`, `conversation`). Collected files use the conversation scope. Sharing a view grants no additional access. [Asset service](../assetService/readme.en.md)
- **Pages** use `kind: "page"`. Filter by creator ID (`owner`), `access` (`private`, `shared` or `namespace`) and `status` (`draft` or `published`). A published page stays in the published list when the author saves a newer draft. [Page service](../pageService/readme.en.md)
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

To load items using a saved view, send `Accept: application/vnd.agentuse.dto+json`. The `filters` query parameter of `GET /apis/agentuse.net/v1/namespaces/{namespace}/items` accepts the same condition array as a JSON string. Conversation execution status is for display only. On upgrade, the Server removes conversation membership and execution conditions from saved views and keeps the remaining filters. If no conditions remain, the view shows all accessible items.

Features that add saved views can register their own `kind` and configuration validation and use these same endpoints.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

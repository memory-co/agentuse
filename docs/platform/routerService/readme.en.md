## routerService · Routes and categories

Namespace administrators can rename Explore, Items, Agents, Nodes, Models, Assets and Pages under **Settings → Routes and categories**. Click an icon to search or browse the icon library. These choices apply to everyone in the namespace. Personal menu order still uses module IDs. **Previous paths** lists other addresses that still open the same module or category.

### Register a category

Items, Agents, Nodes, Assets and Pages support one level of categories. Explore and Models support module settings only.

The `node` module covers all nodes, including those without a Client. Category paths and `/{namespace}/node?category=qa` open the same node list. Set `spec.category` at creation or use `PUT /nodes/{name}/category` with `{"category":"qa"}`. Use an empty string to clear it.

Under **Subcategories**, select **Add category** for the desired module. Enter a name and a stable category key, then optionally choose an icon and a web path. Leave the path blank to use the category as a filter without adding a navigation entry.

To rename Items to Tickets, send this body to `PUT /api/v1/namespaces/default/routers`.

```json
{
  "routes": [
    {"module":"item","name":"Tickets","path":"ticket","icon":"inbox"},
    {"module":"item","category":"bug","name":"Bugs","path":"bugs","icon":"bug"},
    {"module":"item","category":"request","name":"Requests"}
  ]
}
```

| URL | List scope | Category on creation |
| --- | --- | --- |
| `/default/ticket` | All readable items | Uncategorized |
| `/default/bugs` | Bugs | `bug` |
| `/default/ticket?category=request` | Requests | `request` |

Requests has no dedicated path. Select it from the Tickets list. Giving it a path adds a shortcut to the desktop menu and the mobile More page. A category inherits the module icon unless you choose one. The owner or a namespace administrator can reassign a resource from its detail pane or select **Uncategorized** to remove the assignment. This does not publish a new content version.

### Links and storage

- [`v2_routers`](../../../server/internal/database/models/routers.go) uses `(namespace, module, category)` as its key. A module has an empty category. Modules without a record use built-in defaults. A category without a path stores NULL. Assigned paths are unique within the namespace.
- Category keys are permanent within each module. Keys and paths start with a lowercase letter and allow lowercase letters, digits and separating hyphens up to 32 characters. Display names can contain up to 40 characters.
- The web app resolves built-in and previous paths directly to the current path. Opening `/default/item/12345678` preserves the ID, query and fragment. Clearing a category path sends old links to the module with the category filter. System paths and paths belonging to another route are reserved.
- `v2_items`, `v2_agents`, `v2_nodes`, `v2_asset` and `v2_pages` store the category key. Creation and reassignment validate the registration in the write transaction. The list query applies the category alongside the existing access checks before pagination. Categories grant no permissions.
- [Saved views](../viewService/readme.en.md) belong to the module or a specific category. Clearing filters or combining groups with OR keeps the category scope. Renaming a route leaves resource IDs, saved views and SDK resource names intact.

### API

| Operation | Request |
| --- | --- |
| List routes | `GET /api/v1/namespaces/{namespace}/routers` or `status.routes` in the namespace list |
| Configure modules and categories | `PUT /api/v1/namespaces/{namespace}/routers` replaces only the submitted records in one transaction |
| Delete an empty category | `DELETE /api/v1/namespaces/{namespace}/routers/{module}/{category}` returns 409 if resources or saved views remain |
| List by category | `GET /apis/agentuse.net/v1/namespaces/{namespace}/items?category=bug` |
| Move or clear | `PUT /apis/agentuse.net/v1/namespaces/{namespace}/items/{item_id}/category` with `{"category":"bug"}` or `{"category":""}` |

Use the corresponding collection for `agents`, `nodes`, `assets` and `pages`. Set `category` on creation, including as a form field for asset uploads. For the typed JSON API, send `Accept: application/vnd.agentuse.dto+json`. In kubectl output, look for `spec.category`.

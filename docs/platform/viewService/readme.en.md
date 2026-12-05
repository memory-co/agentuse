## viewService · View service

A view describes how to filter and present the resources in a feature. **Created by me** is a filter preset for Issues. **List** and **Board** are different presentations of the same matching resources. Switching views leaves the Issues themselves untouched.

### Built-in presets and saved views

- Explore has fixed Inbox and Overview entry points. Devices, Agents, Models, and Assets each have their own built-in views.
- Issues supports both built-in and saved views. The frontend defines the built-in presets.
- Personal views are visible to their creator. Shared views expose the configuration within the workspace. The server still queries the Issues visible to each viewer. For example, **Created by me** applies to the person opening the view.

### Mobile and desktop navigation

**Settings → Navigation** provides two personal views. The mobile bottom bar starts with Explore and Agents pinned. Users can open or pin the other sections from More. The desktop sidebar displays all sections and allows users to reorder them.

The same account can retrieve the corresponding view on another device in the same workspace. Each view keeps its own order.

### Database tables

| Table source | Primary key | Stored fields |
| --- | --- | --- |
| [`issue_views`](../../../server/internal/database/models/issue_views.go) | `id` | `workspace_id`, `owner`, and `public` determine ownership and sharing. `name` labels the view. `scope`, `status`, and `execution` store its filters. `layout` selects list or board. |
| [`navigation_views`](../../../server/internal/database/models/navigation_views.go) | `(workspace_id, user_id, surface)` | `surface` identifies `mobile` or `desktop`. `items` is an ordered JSON array of pinned shortcuts on mobile and all shortcuts on desktop. |

Issue views store the configuration and query live data when opened. When a navigation view has no saved row, the Server returns the defaults for that surface.

### Navigation API

Read a view with `GET /api/workspaces/{workspace_id}/views/navigation/{surface}`. To save the mobile defaults, send `{"items":["explore","agents"]}` to the same path with `PUT`. Desktop requires the full order of all six sections. Mobile accepts an empty list, with every section still available from More.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

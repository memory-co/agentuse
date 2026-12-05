## viewService · View service

A view describes how to filter and present the resources in a feature. **Created by me** is a filter preset for Issues. **List** and **Board** are different presentations of the same matching resources. Switching views leaves the Issues themselves untouched.

### Built-in presets and saved views

- Explore has fixed Inbox and Overview entry points. Devices, Agents, Models, and Assets each have their own built-in views.
- Issues supports both built-in and saved views. The frontend defines the built-in presets. Saved configurations live in [`issue_views`](../../../server/internal/database/models/issue_views.go).
- Personal views are visible to their creator. Shared views expose the configuration within the workspace. The server still queries the Issues visible to each viewer. For example, **Created by me** applies to the person opening the view.

### What an Issue view stores

| Setting | Meaning |
| --- | --- |
| `id`, `name` | Identifier and display name |
| `workspace_id`, `owner`, `public` | Workspace, creator, and sharing scope |
| `scope` | All, created by me, or participating |
| `status`, `execution` | Issue state and an optional waiting-for-reply filter |
| `layout` | List or board |

The list reads live query results. Saving a view stores its criteria, so the same view continues to reflect changes to Issues and execution progress.

### Related docs

- [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation design](../conversationService/readme.en.md)

## itemService · Item service

An item records work to deliver, including its objective, acceptance criteria, and confirmed progress. A workspace can call these records Issues or Requirements and use the same body, status, relation, and conversation features.

### Workspace definition and URL

Workspace administrators set `item_code`, `item_name`, and `item_icon` in **Settings → Workspace → General**. Defaults are `issue`, 「问题」 displayed as Issue in English, and the checklist icon (`list-checks`). The icon appears in desktop and mobile item navigation. The picker can browse or search the full Lucide catalog shipped with this version. The name appears in navigation, the list, and the conversation view switch. The code is the actual URL segment. For `requirement`, the list is `/{namespace}/requirement` and a record is `/{namespace}/requirement/{issue_id}`. Updating the definition preserves item IDs and content.

Codes start with a lowercase letter and can contain lowercase letters, digits, and hyphens up to 32 characters. System route names are reserved. Old `/issues` web links resolve to the configured route. SDKs and kubectl can use the stable resource name `items`, for example `GET /apis/agentuse.net/v1/namespaces/default/items`.

### Conversations, relations, and deletion

An item and a conversation can start independently and be bound one-to-one within the same workspace and owner. A bound conversation must be idle or resolved before its item closes. Notes and in-flight results can still arrive, and reopening allows new dispatches. [Conversation service](../conversationService/readme.en.md)

The conversation picker calls `GET /items` with `unbound=true` and the conversation owner's ID in `created_by`. The optional `search` matches part of the title or eight-digit number, with an optional leading `#` for numbers. Only open items qualify until the conversation is idle or resolved. The server filters before pagination and rechecks both records when linking.

**Auto-create** sends a user message with `create_item: true` and one agent recipient to `POST /conversations/{id}/messages`. The active run that accepts this request can use `context item create --title 'Title' -- 'Body'`. The command always uses `item`, regardless of the workspace's `item_code`. The server creates the item, saves its first revision and binds the current conversation in one transaction. The conversation owner owns the item and the agent authors the body.

Items can be related in either direction, with one row per pair. Each item owns its state, body, and conversation. Access to both is required to link them. Unlinking hides the relation. Soft-deleting an item retains its versions, updates, and relations. Active lists and relation views show available records, and the existing conversation deletion rules continue to apply to bound conversations.

Item IDs are random eight-digit numbers. The primary key prevents collisions, and soft-deleted rows keep their IDs. On upgrade, former parent relationships become ordinary relations, and prior hard-deleted reservations become tombstones.

### Creator and followers

Creation records the initiating account in `issues.owner`. The API returns that account as `created_by`. The creator or a workspace administrator can add and remove followers. Anyone who can read the item may follow it, and each follower can choose their own level or unfollow. New follows receive activity from that point forward.

- `updates` alerts the follower when a comment is posted or a progress update is published or edited.
- `conversation` also alerts the follower when a new message is saved in the linked conversation, including agent replies. Alerts follow the inbox rules for the sender’s own activity.

Workspace members can read items, activity, linked conversations, and their children. They can also post comments. Editing the item body, managing tags, and binding a conversation follow the existing rules for item creators and workspace administrators. Followed activity appears in the inbox with a separate read cursor for each activity type. The activity and inbox entry are saved in the same transaction, and the browser receives a WebSocket notification after commit. Removing a workspace member clears their follows in that workspace.

### Activity and comments

Activity shows progress updates and comments in sequence. Anyone in the workspace can post a comment on any item. Plain comments are saved to the item only. On an open item with a linked conversation, members can mention an available agent. The server writes the comment and its conversation message in one transaction, then dispatches the message through the existing conversation flow. Clients can reuse the comment ID on retry.

The final agent answer appears under its originating comment and links to the original conversation message. Single mode uses the result of the run that accepted the comment. Collaborative mode follows delegated child rounds and the manager runs that receive their reports, then shows the final reviewed answer. Existing progress updates, citations, and sequences are preserved. [Comment creation](../../../server/internal/service/item/comments.go) · [Reply links](../../../server/internal/service/item/comment_replies.go)

### Tags

An item can have multiple tags. Item creators and workspace admins can reuse an existing tag or enter a name to create and apply one from the item properties. The workspace catalog trims surrounding whitespace and treats names as case-insensitive. Removing a tag from an item leaves it available to other items and saved views.

A list condition uses `field: "tag"` and a tag ID. The server applies both item access and the filter before pagination. Add multiple tag conditions to one group to require all of them, or place them in separate OR groups to match any. [View service](../viewService/readme.en.md)

### Database tables

| Table | Key fields | Responsibility |
| --- | --- | --- |
| [`workspaces`](../../../server/internal/database/models/workspaces.go) | `item_code`, `item_name`, `item_icon` | Workspace URL segment, display name, and navigation icon |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id`, `workspace_id`, `owner`, `conversation_id`, `deleted_at` | Identity, creator, conversation binding, status, and deletion marker |
| [`item_followers`](../../../server/internal/database/models/item_followers.go) | `(workspace_id, item_id, user_id)`, `level` | One row per follower with their notification level and read cursors |
| [`item_tags`](../../../server/internal/database/models/item_tags.go) | `id`, `(workspace_id, name_key)` | Workspace tag catalog and normalized names |
| [`item_tag_assignments`](../../../server/internal/database/models/item_tags.go) | `(workspace_id, item_id, tag_id)` | Many-to-many item assignments |
| [`item_relations`](../../../server/internal/database/models/item_relations.go) | `(workspace_id, item_id, related_item_id)` | Sorted ID pair identifying one bidirectional relation |
| [`issue_versions`](../../../server/internal/database/models/issue_versions.go) | `(issue_id, version)` | Body revisions with authors and source messages |
| [`issue_updates`](../../../server/internal/database/models/issue_updates.go) | `update_id`, `(issue_id, seq)`, `kind`, `conversation_message_id` | Ordered progress updates and comments, with a message reference for agent mentions |
| [`issue_update_messages`](../../../server/internal/database/models/issue_update_messages.go) | `(update_id, message_id)`, `position` | Source messages cited by updates and their ordering |

Select the version number in the right properties pane to browse earlier revisions and their authors. On narrow screens, expand the item properties first. Previewing a revision leaves the current body and any draft untouched. Body edits use the current version number. An active root collaborative Run can publish updates that cite saved conversation messages.

### API

Set `item_code` and `item_name` with `PUT /api/v1/namespaces/{namespace}/item-definition`. Include `item_icon` to change the icon.

Use the prefix `/apis/agentuse.net/v1/namespaces/{namespace}`. Replace `{item_code}` with the item code configured for this workspace.

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md).

| Task | Method and path |
| --- | --- |
| Create, list, or read | `POST /{item_code}`, `GET /{item_code}`, `GET /{item_code}/{issue_id}` |
| Read or change followers | `GET /{item_code}/{issue_id}/followers`, `PUT` or `DELETE /{item_code}/{issue_id}/followers/{user_id}` |
| List or mark followed activity as read | `GET /{item_code}/inbox`, `PUT /{item_code}/{issue_id}/inbox/read` with `kind` and `activity_seq` |
| List and apply tags | `GET /{item_code}/tags`, `PUT /{item_code}/{issue_id}/tags` with `name`, `DELETE /{item_code}/{issue_id}/tags/{tag_id}` |
| Read or change relations | `GET /{item_code}/{issue_id}/relations`, `PUT` or `DELETE /{item_code}/{issue_id}/relations/{related_id}` |
| Bind or find a conversation | `PUT /{item_code}/{issue_id}/conversation`, `GET /conversations/{id}/issue` |
| Post a comment | `POST /{item_code}/{issue_id}/comments` with `body` and optional `id` and `to_agent_ids` |
| Body, messages, and activity | `/body`, `/versions`, `/messages`, and `/updates` under `/{item_code}/{issue_id}` |
| Close, reopen, or soft-delete | `POST /{item_code}/{issue_id}/close`, `POST /{item_code}/{issue_id}/reopen`, `DELETE /{item_code}/{issue_id}` |

[Using items](../../server/issues/use/readme.en.md) · [Workspace service](../workspaceService/readme.en.md) · [API reference](../../server/api.md)

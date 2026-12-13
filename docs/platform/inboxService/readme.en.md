## inboxService · Inbox service

[The inbox service](../../../server/internal/service/inbox/service.go) keeps one entry per user and resource and tracks pending notifications. The calling service chooses the recipients, the resource to display and the source the user must visit. [Conversations](../conversationService/readme.en.md) use this model today.

### Storage

| [Model](../../../server/internal/database/models/inbox.go) | Primary key | Purpose |
| --- | --- | --- |
| `inbox` | `workspace_id, user_id, resource_type, resource_id` | One entry per recipient and resource, sorted by `last_activity_at`. The `unread_count` field counts pending rows. |
| `inbox_notification` | The same four columns plus `source_type, source_id, event_type` | One pending row per source and event type. It records `latest_seq` and is deleted on read. |

Both tables identify a recipient by user ID and share the first four key columns. The resource identifies the list entry. The source identifies what to acknowledge. Two members receive independent notifications for the same event.

### Example

A member follows parent conversation A with children B and C. The inbox only lists A.

| Action | Pending under A | `unread_count` |
| --- | --- | --- |
| Someone posts in A and B and C each finish a round | Message in A, results in B and C | 3 |
| Open A | Results in B and C | 2 |
| B finishes another round | Latest result in B and result in C | 2 |
| Visit the old round of B | Latest result in B and result in C | 2 |
| Open the latest result in B | Result in C | 1 |
| Open the latest result in C | None. A stays in the list. | 0 |

[The conversation integration](../../../server/internal/service/conversation/inbox.go) maps a parent message to `conversation / A / message` and a finished round in B to `conversation / B / completed` with its `end_message_seq`. This covers direct follow-ups in B. An automatic report to the manager shares the same notification.

### Read and write rules

- Call `Touch` on membership or a user's own post to set the activity time. New members receive future notifications.
- Call `Deliver` on the first business state transition. It deduplicates recipients, writes in batches and keeps the largest pending sequence. Producers must avoid replaying committed transitions since acknowledgements delete rows.
- `MarkRead` deletes a matching user, resource, source and event row only when `latest_seq` is at most the displayed sequence. A stale tab or retry cannot dismiss newer results.
- The caller's write transaction includes the business change, notification writes or deletions and an updated `COUNT(*)` for each affected entry. Reads preserve the activity order. Removing membership or a resource cleans up its entries and notifications. Deleting a child removes only its notifications.
- List entries by user and resource type from `inbox`. The conversation service fetches accessible parents for the page in bulk. Listing uses stored counts and skips child and notification lookups. Opening a parent fetches that user's unread child IDs on demand.

### Pending decisions

The [decision service](../decisionService/readme.en.md) groups requests under the root conversation. Both `source_type` and `event_type` are `decision`. The source ID is the native `request_id`. Each request counts once regardless of question count. The `decision_count` is included in `unread_count`. Ordinary `MarkRead` skips decisions. Deferred questions clear when the answer and continuation message commit together. Live approvals clear on native confirmation. Expiry or cancellation withdraws obsolete notifications.

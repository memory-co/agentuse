## channelService · Chat channel service

Namespace administrators can add a DingTalk or Feishu app in **Settings → Connections & execution → Chat channels**. Each active channel runs in its own child process, opens an outbound connection and imports group text messages that match the channel rules. Each matching group has a separate conversation in Explore.

**All namespace members can read imported messages.** Check the audience before enabling sync. Senders keep their platform identities. Mentions never start agent runs and replies in AgentUse stay local.

### Setup and verification

1. Create an internal app and add its bot to the target groups. Server needs outbound HTTPS and WebSocket access. No public callback endpoint is required.
   - **Feishu**. Enable the bot and subscribe to [Receive message](https://open.feishu.cn/document/server-docs/im-v1/message/events/receive) (`im.message.receive_v1`) over a long connection. Request the relevant group message permissions. Matching by group name requires access to group information. Resolving sender names requires directory access.
   - **DingTalk**. Enable [bot message delivery](https://opensource.dingtalk.com/developerpedia/docs/learn/bot/appbot/receive/) in Stream mode. Server subscribes to `/v1.0/im/bot/messages/get`. Group bots typically receive only messages that mention them.
2. Enter a channel name, platform, App ID (DingTalk AppKey) and App Secret. Specify which groups to include or exclude, check the scope, then select **Start syncing on creation** and save.
3. Once connected, send a text message the bot can receive in a matching group. The channel creator can open the conversation in the Explore inbox and verify the group name and the sender's External label.
4. If nothing arrives, check the connection status, bot membership, app publication scope, subscription, group name permissions and exclusions. The child reconnects automatically after disconnection.

Only new group text events delivered by the platform are supported. Private chats, attachments, edits, recalls and historical backfill are outside this scope. Server does not fetch missed messages after a pause.

### Process management

Select **Process** beside a channel to open its [node](../nodeService/readme.en.md). Start, stop or restart the process and inspect logs and operation history there. `status.nodeRef` names the node. `status.phase` tracks the process and `status.state` tracks the platform connection. A running process may still be connecting or retrying. If the credentials cannot be decrypted, retries pause until you update the credentials or restore the correct Server key and restart.

`spec.enabled` reflects the desired state of the node. Saving settings restarts an active process and leaves a stopped channel stopped. Lifecycle actions invalidate older settings forms. Deleting a channel stops and removes its process node.

Server sends credentials and rules over private pipes. The child filters group messages. Server checks their origin and rules again and acknowledges accepted messages after commit. The child needs no database connection.

### Rules

This example includes groups whose names start with “Engineering” and excludes names containing “Test”. It starts disabled. Replace the secret placeholder at creation.

```yaml
apiVersion: agentuse.net/v1
kind: Channel
metadata:
  namespace: default
  name: company-feishu
spec:
  platform: feishu
  config:
    appId: cli_example
  credentials:
    appSecret: "<app-secret>"
  enabled: false
  syncRules:
    - action: include
      field: chat_name
      operator: starts_with
      value: Engineering
    - action: exclude
      field: chat_name
      operator: contains
      value: Test
```

- Any matching `include` qualifies a group. Any matching `exclude` takes precedence. An empty list imports nothing. A nonempty list must contain an inclusion and can contain at most 100 rules.
- `chat_id` and `chat_name` support case-sensitive `eq`, `starts_with`, `ends_with` and `contains`. Use `chat_type eq group` to include all authorized groups, then add exclusions as needed.
- ID rules work without a group name. If the decision requires a name that cannot be resolved, Server reports the lookup failure in Settings and returns an error to the platform. Redelivery depends on the platform. Unknown sender names fall back to platform IDs.
- Each new message is evaluated against current rules. If a rename or rule change takes a group out of scope, its history remains. When it matches again, sync resumes in the same conversation. Manual conversation titles are preserved.

### Storage and access

| Storage | Responsibility |
| --- | --- |
| `v2_channels` | The only new table. Stores namespace, creator, platform, app ID, encrypted credentials, process `node_id` and `sync_rules`. Server allows one installation per platform and app ID. |
| `v2_conversations` | `channel_id`, `external_chat_id`, `external_chat_type` and `external_chat_name` identify the origin. Namespace, channel ID and group ID uniquely identify the top-level conversation. |
| `v2_messages` | `source=channel` and `author_role=external`. Stores `external_message_id`, `external_sender_id`, `external_sender_name` and the original `external_created_at` in Unix seconds. |

The creator must remain a namespace administrator. In one transaction the service checks the namespace, desired node state, version, rules and creator permissions. The [conversation service](../conversationService/readme.en.md) then creates or reuses the conversation, appends the message and delivers [inbox notifications](../inboxService/readme.en.md). Deduplication uses the external message ID within the conversation, so retries do not increment unread counts. If the platform supplies a parent message ID and the original is already present, `reply_to_message_id` links the two. Local `seq` determines timeline order.

### Management API

Namespace administrators can list and create channels at `/apis/agentuse.net/v1/namespaces/{namespace}/channels`. Append `/{name}` to read, update or delete a channel. `PUT` requires the latest `metadata.resourceVersion`. `DELETE` accepts an optional `preconditions.uid`. Name, platform and app ID are immutable.

`spec.credentials.appSecret` is write-only. Leave it blank on update to retain the existing value. Server encrypts credentials and excludes them from reads and exports. Disable a channel to pause and resume. Deletion removes the channel and credentials while keeping conversations. A new channel with the same name has a new ID and starts new conversations.

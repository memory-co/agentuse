## conversationService · Conversation service

**Conversation brings the experience of native harness sessions to the web.** In a terminal session with Codex, Claude Code, or Pi, you can describe an objective, watch the Agent work, answer when it needs input, and follow up with the existing context after it reports back. Opening a conversation in the browser should let you work the same way.

The harness on the execution device still manages its native session. Through each adapter, the Client brings supported progress events, questions, and results into a common web interface. A user's answer goes back to the harness that asked the question.

When several people or Agents contribute, or when you bind a conversation started in Explore to an Issue, everyone needs a record they can pick up and continue. **Conversation is that shared thread in the workspace.** Each Agent uses its own native session, while participants see the same messages and results whether they open the thread from Explore or from the Issue.

### 1. System topology

[![Conversation topology. Web, SDK and CLI access the server over HTTP. Clients initiate WebSocket connections from execution devices.](./topology.en.svg)](./topology.en.svg)

The server keeps conversations, messages, rounds, and reported execution records. It dispatches each Agent target using the pinned version, device, and harness. The Client selects a native session, submits the input, and reports `accepted`, execution events, and `result` over WebSocket. The Client's `session_id` and the shared `conversation_id` identify different objects.

#### External groups

The [chat channel service](../channelService/readme.en.md) matches incoming messages by group. Each group in a channel has one top-level conversation. Messages with `source=channel` and `author_role=external` appear on the timeline and count toward inbox notifications without creating rounds or agent runs.

#### Voice calls and task delivery

The browser uses the notification WebSocket. The server relays audio over the existing device WebSocket. Only the adapter on the device connects to the model via WebRTC. The browser checks availability on reconnect, relevant device changes and transitions to idle. Audio stays out of storage. A congested queue can drop audio frames but reserves room for a terminal event.

The server verifies conversation and device ownership and pins the source to a completed Run. Hanging up releases media. Native work can still report through the [voice protocol](../../../harnessctl/README.md#22-voice--设备侧实时语音可选).

1. The adapter records the call, input and Run IDs together in `accepted`. The Client replays `voice.task` from its durable cursor even after the browser disconnects.
2. The server verifies workspace, device, Client key fingerprint and native session. It commits the message, frozen dispatch and input mapping together. A retry returns the same dispatch. Conflicting replays fail.
3. The Client saves the association and reports through the ordinary Run pipeline. It advances the cursor after acknowledgement and never resubmits the native task. Processing `voice.drained` retires the temporary route. Deleting a conversation clears any remaining routes.

#### Voice and text in one timeline

The [Codex adapter](../../../harnessctl/harness/codex/lib/voice.py) journals each final user or assistant transcript from `transcript/done`. Audio and partial transcripts stay out of messages. When the server advertises `voice_history`, the [Client](../../../client/internal/service/run/server_connection.go) replays these records in journal order alongside task inputs. It waits for a commit acknowledgement before advancing past a transcript or the drain marker. Older clients only support live delivery.

[conversationService](../../../server/internal/service/conversation/voice.go) validates the workspace, device, Client key fingerprint and native session. The call pins the user and the source Run pins the agent version. The unique pair `(voice_call_id, voice_item_id)` uses the journal end offset for speech and the native input UUID for tasks. Identical speech at different offsets stays distinct.

Messages have source `text`, `voice` or `voice_task`. Speech has no dispatch targets and creates no Run. A native handoff has no shared transcript ID. Its input appears in Run details and does not generate an extra inbox notification. Both speakers appear in conversation sequence order, with the same workspace visibility and deletion rules as text. Draining the call clears temporary routing and retains message history.

### 2. Messages and rounds

A **Message** is something a participant says in the thread. The server saves it before dispatching to the Agents named in `messages.to_agent_ids`. Notes and messages addressed only to users stay in the conversation history. Authors, recipients, and reply references have separate fields. `reply_to_message_id` points to a message in the same conversation.

Once the harness accepts an input, runService records the execution. When there is a final reply, conversationService writes it back to the shared history. [Run lifecycle and database tables](../runService/readme.en.md)

A **Round** is a consecutive message range within one conversation. It can span several messages and Runs. The first Agent-targeted input opens it. Once all related dispatches and runs have settled, the server fixes the message range. Offline devices, unanswered native requests, and unconfirmed dispatches keep the round open.

### Runtime assignment

A single conversation uses a randomly selected executor from each Agent's pool, prioritizing online devices. A collaborative root uses the Agent's manager. The manager selects an executor for each child through `agentuse harness context conversation executors` and `agentuse harness context conversation create --executor N MESSAGE`. The `conversation_agent_bindings` table pins the Agent version and runtime throughout the conversation. Follow-ups stay on that runtime. Child results return to the pinned manager. [Agent Service](../agentService/readme.en.md)

### 3. Child conversations and notifications

[![The collaborative root delegates to two single children. A completed delegated round generates one notification. A round containing only direct user input stays in its child.](./nesting.en.svg)](./nesting.en.svg)

- **Two levels.** A root is created in `single` or `collaborative` mode. Only an authorized Agent in a collaborative root can create a `single` child. The server derives `parent_conversation_id` and `parent_agent_id` from the caller. Each child has one independent objective and can be reused for clarifications and rework on that objective.
- **One notification per delegated round.** If a round includes work from the creating Agent, the server writes a `child_conversation` notification to the parent when the round settles. A round with only direct user input stays in the child. A round that includes both inputs still reports once.
- **Review before resolving.** The coordinator reads the fixed child round, then resolves the child or sends a follow-up. The child result commits first and retries can deliver the parent notice without duplicating it. When the parent's bound Issue is closed, the notice is saved in the parent history without dispatching the Agent.

An Issue and a Conversation can start independently and be linked later. The conversation response includes the linked `item_id`. A closed Issue pauses new dispatches from its conversation. [Item service and binding API](../itemService/readme.en.md)

#### Coordination plans

Each manager in a collaborative root keeps a shared Markdown plan across runs. Before assigning or reviewing work, the manager reads its plan with `agentuse harness context conversation plan get`. It records objectives, child IDs, assignments, brief selection criteria, acceptance checks, results and next steps. Omit credentials and private reasoning.

[The service](../../../server/internal/service/conversation/plans.go) identifies the binding from the active manager run. Only that manager can replace its plan with `agentuse harness context conversation plan set --file plan.md`. The workspace-relative file must contain at most 64 KiB of UTF-8 text. Plans start empty. An empty file clears the plan. Only the latest version is stored.

Workspace members can read nonempty plans in the root conversation’s resources panel. Changes refresh the panel without adding chat messages or unread notifications. The server tracks actual assignments and reports separately, so editing the plan leaves delegation and item comment replies unchanged.

### Conversation members and inbox

Workspace members can read messages, files and run events in all conversations and their children, even without a linked item or conversation membership. The creator owns the top-level conversation and can add or remove members from the same workspace. Conversation members can send messages and upload files. Child conversations inherit the root membership. `to_user_ids` selects the recipients of an individual message. The owner and workspace administrators can manage conversation state and execution. Linking an item lets workspace members mention agents through item comments.

The [inbox service](../inboxService/readme.en.md) keeps one entry per member and top-level conversation. Members receive notifications from the time they join. Their own posts move the entry up. Posts from other members and final Agent replies create unread notifications. Each child generates an independent result notification when a round ends, including direct follow-ups. Automatic reports to the parent do not count twice.

Opening a parent acknowledges only displayed parent messages. Opening a child acknowledges results through the displayed round's end sequence. The parent keeps its unread dot while any source is pending. After commit, WebSocket events prompt clients to refresh. Removing a member clears their entry and pending notifications while preserving workspace read access.

### 4. Database tables

Each table name links to its Go model. The [initial schema](../../../server/internal/database/0001_baseline.go) includes conversation members and inboxes.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`conversations`](../../../server/internal/database/models/conversations.go) | `id`, `namespace`. A child has `parent_conversation_id` and `parent_agent_id` | Title, ownership, mode, and current state |
| [`conversation_member`](../../../server/internal/database/models/conversation_member.go) | `(namespace, conversation_id, user_id)` | Root conversation ownership, membership, and join time |
| [`inbox`](../../../server/internal/database/models/inbox.go) | `namespace, user_id, resource_type, resource_id` | The inbox service maintains per-member parent entries, activity timestamps and unread counts |
| [`inbox_notification`](../../../server/internal/database/models/inbox.go) | Inbox key plus `source_type, source_id, event_type` | Pending sources and their latest sequence, deleted on read |
| [`conversation_voice_calls`](../../../server/internal/database/models/conversation_voice_calls.go) | `id`, `conversation_id`, `source_run_id` | Temporary authorization and input-to-message mapping. Contains no audio or captions |
| [`conversation_agent_bindings`](../../../server/internal/database/models/conversation_agent_bindings.go) | `(conversation_id, agent_id)` | Pinned version and runtime, plus a separately editable `coordination_plan` for each root manager |
| [`conversation_run_delegations`](../../../server/internal/database/models/conversation_run_delegations.go) | `(parent_run_id, child_conversation_id, child_round_seq)` | Links the assigning run to a child round. The server fills in `report_message_id` on delivery so [item comments](../../../server/internal/service/item/comment_replies.go) can follow the review and publish the reply |
| [`messages`](../../../server/internal/database/models/messages.go) | `id`. `(conversation_id, seq)` is unique | Body, author, recipients, pinned `agent_targets`, replies, and attachment snapshots |
| [`conversation_rounds`](../../../server/internal/database/models/conversation_rounds.go) | `(conversation_id, seq)`, `start_message_seq`, `end_message_seq` | Fixed message range and at most one active round per conversation |

The parent notice is a row in `messages`. The unique key `(conversation_id, author_conversation_id, author_round_seq)` allows one notice per child round. Pinned dispatch targets live in `messages.agent_targets`, and accepted relationships live in `run_inputs`.

Message attachments pin a file revision. The [file service](../fileService/readme.en.md) owns the file records, path versions, and storage.

### 5. APIs

Prefix the resource paths below with `/apis/agentuse.net/v1/namespaces/{namespace}`. For request and response fields and authorization, see the server's [interactive API reference](../../server/api.md).

For the business API in this table, send `Accept: application/vnd.agentuse.dto+json`. For kubectl resource names and fields, see the [cloud-native control plane](../cloudNativeControlPlane/readme.en.md).

| Scenario | Method and path |
| --- | --- |
| Create or list conversations | `POST /conversations`, `GET /conversations`. Use `?parent_conversation_id={id}` to list children, or set the parent ID and `executor` index when creating a child |
| Read or replace the active manager’s plan with `{"markdown":"…"}` | `GET /conversations/{id}/plan`, `PUT /conversations/{id}/plan` |
| List nonempty plans for workspace readers | `GET /conversations/{id}/plans` |
| List executors and their run statistics for the coordinator | `GET /conversations/{id}/executors` |
| Read a conversation or round | `GET /conversations/{id}`, optionally with `?view=summary` or `?round={seq}` |
| Members | `GET /conversations/{id}/members`. The owner can use `GET /conversations/{id}/member-candidates` and `PUT` or `DELETE /conversations/{id}/members/{user_id}` |
| Inbox | `GET /conversations/inbox` returns parents with `unread_count`. `GET /conversations/{id}/unread-children` lists child IDs with unread results for the current member |
| Mark read | Submit the displayed `message_seq` to `PUT /conversations/{id}/read` using the ID of the parent or child that was opened |
| Send a message | `POST /conversations/{id}/messages` with explicit recipients and selected attachment IDs |
| Fill in shared history for a native session | `GET /conversations/{id}/messages/{message_id}/agents/{agent_id}/context?session_id={session_id}`, called by the Client before submitting the input |
| Rename, resolve, reopen, or delete | `PATCH /conversations/{id}`, `POST /conversations/{id}/resolve` or `/reopen`, and `DELETE /conversations/{id}`. Deleting a tree with children requires `recursive=true` |
| Read or write conversation files | `GET / POST /conversations/{id}/attachments`, `GET / PUT / DELETE /conversations/{id}/files/{path...}` |

The coordinator uses `agentuse harness context conversation executors`, `create --executor N MESSAGE`, `read CHILD_ID --round N`, `send`, and `resolve CHILD_ID --round N` against the same conversation API. Client dispatch and reporting use `/api/client/ws`. Browsers receive workspace change hints through `/apis/agentuse.net/v1/namespaces/{namespace}/browser/ws`.

### Related docs

- [How to use Explore](../../server/explorer/use/readme.en.md) · [Explore data structure](../../server/explorer/schema/readme.en.md) · [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation API, SDK, and fields](../../server/conversations.md) · [Conversation files](../../server/conversation-files.md)
- [Device and harness design](../clientService/readme.en.md)
- [Historical design · Shared conversation](../../../designs/v3/server-conversation.md) · [Historical design · Nested collaboration](../../../designs/v3/server-conversation-nest.md)

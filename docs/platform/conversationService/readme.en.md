## conversationService · Conversation service

**Conversation brings the experience of native harness sessions to the web.** In a terminal session with Codex, Claude Code, or Pi, you can describe an objective, watch the Agent work, answer when it needs input, and follow up with the existing context after it reports back. Opening a conversation in the browser should let you work the same way.

The harness on the execution device still manages its native session. Through each adapter, the Client brings supported progress events, questions, and results into a common web interface. A user's answer goes back to the harness that asked the question.

When several people or Agents contribute, or when you bind a conversation started in Explore to an Issue, everyone needs a record they can pick up and continue. **Conversation is that shared thread in the workspace.** Each Agent uses its own native session, while participants see the same messages and results whether they open the thread from Explore or from the Issue.

### 1. System topology

[![Conversation topology. Web, SDK and CLI access the server over HTTP. Clients initiate WebSocket connections from execution devices.](./topology.en.svg)](./topology.en.svg)

The server keeps conversations, messages, rounds, and reported execution records. It dispatches each Agent target using the pinned version, device, and harness. The Client selects a native session, submits the input, and reports `accepted`, execution events, and `result` over WebSocket. The Client's `session_id` and the shared `conversation_id` identify different objects.

### 2. Messages and rounds

A **Message** is something a participant says in the thread. The server saves it before dispatching to the Agents named in `messages.to_agent_ids`. Notes and messages addressed only to users stay in the conversation history. Authors, recipients, and reply references have separate fields. `reply_to_message_id` points to a message in the same conversation.

Once the harness accepts an input, runService records the execution. When there is a final reply, conversationService writes it back to the shared history. [Run lifecycle and database tables](../runService/readme.en.md)

A **Round** is a consecutive message range within one conversation. It can span several messages and Runs. The first Agent-targeted input opens it. Once all related dispatches and runs have settled, the server fixes the message range. Offline devices, unanswered native requests, and unconfirmed dispatches keep the round open.

### 3. Child conversations and notifications

[![The collaborative root delegates to two single children. A completed delegated round generates one notification. A round containing only direct user input stays in its child.](./nesting.en.svg)](./nesting.en.svg)

- **Two levels.** A root is created in `single` or `collaborative` mode. Only an authorized Agent in a collaborative root can create a `single` child. The server derives `parent_conversation_id` and `parent_agent_id` from the caller. Each child has one independent objective and can be reused for clarifications and rework on that objective.
- **One notification per delegated round.** If a round includes work from the creating Agent, the server writes a `child_conversation` notification to the parent when the round settles. A round with only direct user input stays in the child. A round that includes both inputs still reports once.
- **Review before resolving.** The coordinator reads the fixed child round, then resolves the child or sends a follow-up. The child result commits first and retries can deliver the parent notice without duplicating it. When the parent's bound Issue is closed, the notice is saved in the parent history without dispatching the Agent.

Issues and Conversations can exist independently. Binding requires the same workspace and owner and creates an exclusive one-to-one relationship. The Issue's open or closed state governs dispatch in the bound conversation. Message dispatch and Runs have their own execution states. Child Issues and execution child conversations form separate hierarchies.

The binding is stored in the nullable, unique [`issues.conversation_id`](../../../server/internal/database/models/issues.go). When reading a Conversation, the Server [looks up the linked Issue](../../../server/internal/database/queries.go) and returns its `issue_id`.

### 4. Database tables

The table describes the v4 baseline `0001_v4_required_user_email`. Each table name links to its Go model. See the [migrations](../../../server/internal/database/migrations.go) for schema changes.

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`conversations`](../../../server/internal/database/models/conversations.go) | `id`, `workspace_id`. A child has `parent_conversation_id` and `parent_agent_id` | Title, ownership, mode, and current state |
| [`messages`](../../../server/internal/database/models/messages.go) | `id`. `(conversation_id, seq)` is unique | Body, author, recipients, pinned `agent_targets`, replies, and attachment snapshots |
| [`conversation_rounds`](../../../server/internal/database/models/conversation_rounds.go) | `(conversation_id, seq)`, `start_message_seq`, `end_message_seq` | Fixed message range and at most one active round per conversation |
| [`attachments`](../../../server/internal/database/models/attachments.go) | `id`, `conversation_id`, `relative_path` | Conversation file metadata. The file store holds the bytes |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id` and nullable, unique `conversation_id` | Optional one-to-one binding and Issue state |

The parent notice is a row in `messages`. The unique key `(conversation_id, author_conversation_id, author_round_seq)` allows one notice per child round. Pinned dispatch targets live in `messages.agent_targets`, and accepted relationships live in `run_inputs`.

### 5. APIs

Prefix the resource paths below with `/api/workspaces/{workspace_id}`. For request and response fields and authorization, see the server's [interactive API reference](../../server/api.md).

| Scenario | Method and path |
| --- | --- |
| Create or list conversations | `POST /conversations`, `GET /conversations`. Use `?parent_conversation_id={id}` to list children, or set the parent ID in the create request |
| Read a conversation or round | `GET /conversations/{id}`, optionally with `?view=summary` or `?round={seq}` |
| Send a message | `POST /conversations/{id}/messages` with explicit recipients and selected attachment IDs |
| Fill in shared history for a native session | `GET /conversations/{id}/messages/{message_id}/agents/{agent_id}/context?session_id={session_id}`, called by the Client before submitting the input |
| Rename, resolve, reopen, or delete | `PATCH /conversations/{id}`, `POST /conversations/{id}/resolve` or `/reopen`, and `DELETE /conversations/{id}`. Deleting a tree with children requires `recursive=true` |
| Read or write conversation files | `GET / POST /conversations/{id}/attachments`, `GET / PUT /conversations/{id}/files/{path...}` |
| Bind an Issue | `PUT /issues/{issue_id}/conversation`, `GET /conversations/{id}/issue` |

The coordinator uses `context conversation create`, `read CHILD_ID --round N`, `send`, and `resolve CHILD_ID --round N` against the same conversation API. Client dispatch and reporting use `/api/client/ws`. Browsers receive workspace change hints through `/browser/ws`.

### Related docs

- [How to use Explore](../../server/explorer/use/readme.en.md) · [Explore data structure](../../server/explorer/schema/readme.en.md) · [How to use Issues](../../server/issues/use/readme.en.md)
- [Conversation API, SDK, and fields](../../server/conversations.md) · [Conversation files](../../server/conversation-files.md)
- [Device and harness design](../deviceService/readme.en.md)
- [Historical design · Shared conversation](../../../designs/v3/server-conversation.md) · [Historical design · Nested collaboration](../../../designs/v3/server-conversation-nest.md)

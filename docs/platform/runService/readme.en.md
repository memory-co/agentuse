## runService · Execution service

When someone sends an Agent a message, the input may wait for dispatch or join work already in progress. **A Run records execution that a harness has accepted.** The web interface uses it to show progress, questions that need answers, and the final result. The conversation service owns the shared thread and its rounds. [conversationService](../conversationService/readme.en.md)

### 1. From dispatch to reply

[![M1 goes into coder run R1 and reviewer run R2. Coder also accepts the follow-up M2 into R1. run_inputs connects each message to its actual runs.](./execution.en.svg)](./execution.en.svg)

1. **Dispatch.** The message pins each target's Agent version, device, and harness. The server selects deliverable inputs using the target device and its reported capacity. The message records the dispatch before the harness accepts the input.
2. **Acceptance.** The Client reports the actual `run_id` and `input_id` with `accepted`. The server writes `runs` and `run_inputs`. In the diagram, M1 enters R1 and R2 through different Agents, and R1 also accepts M2. The adapter's acceptance determines which Run gets the follow-up.
3. **Interaction and completion.** The Client reports execution events under its native `session_id`. Users can answer native requests or request cancellation. The Client's `result` establishes the terminal state. When the run produces a reply, runService saves the result and conversationService writes the reply in one transaction. `runs.result_message_id` points to the reply, whose `reply_to_message_id` points to the first input.

A result with `deferred_questions` ends the run and keeps its conversation waiting. Answering starts a new run in the original session. Approvals use the original process. See the [decision service](../decisionService/readme.en.md).

Events are deduplicated by `event_seq` within a device and native session. Reconnection reuses input identities and recovers from saved receipts. A conversation round can include several Runs. [Device connections and capacity](../deviceService/readme.en.md) · [Local command and event protocol](../harnessctl/readme.en.md)

### 2. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`runs`](../../../server/internal/database/models/runs.go) | `id` is the Run ID. Links include `conversation_id`, `first_message_id`, and optional `result_message_id` | Native session, execution identity, state, and result |
| [`run_inputs`](../../../server/internal/database/models/run_inputs.go) | `(run_id, input_id)`, with `message_id` pointing to the source message | Accepted-input relationship between Message and Run |
| [`run_file_outputs`](../../../server/internal/database/models/run_file_outputs.go) | `file_use_id`, associated with `workspace_id` and `run_id` | Pins each output file version to the Run that produced it |
| [`run_events`](../../../server/internal/database/models/run_events.go) | `id` and unique `(device_id, session_id, event_seq)` | Active, pending-archive and session-only events with raw payloads |
| [`decisions`](../../../server/internal/database/models/decisions.go) | `request_id`, linked by `run_id` | Approvals, questions and answers managed by the [decision service](../decisionService/readme.en.md) |
| [`run_controls`](../../../server/internal/database/models/run_controls.go) | `seq`, linked by `run_id` | Answers, cancellation, and other controls sent to the Client |

The Client publishes output into the conversation file tree. The Server records the Run and fixed file version in the same transaction. Run output listings and reply attachments use this link. Later writes to the same path get their own version IDs. [File service](../fileService/readme.en.md)

#### Run event archives

After a `completed`, `failed` or `cancelled` result commits, the Server wakes the [archive worker](../../../server/internal/service/run/archive.go). It also scans at startup and once a minute to backfill historical runs and retry interrupted or failed work. Session logs without a run stay in `run_events`.

1. Order events by their original IDs and compress independent blocks of 128 events. [fileService](../fileService/readme.en.md) stores one `events.zip` per run in the internal `run_events/<run_id>` scope. JSON longer than 4,096 characters has a separate entry and a preview in the block.
2. Read back the upload, verify SHA-256 and check byte-range support. A single transaction publishes the file reference, sets `runs.event_archive_id` and the source sequence bounds, and deletes the corresponding `run_events` rows. Failed checks or mismatched row counts leave the original events available for retry.
3. Reads preserve authorization, event IDs and cursors. The [archive directory](../../../server/internal/service/run/archive_format.go) tracks ID ranges, source sequence ranges and the presence of process events per block. Pagination and process filtering use byte ranges to fetch relevant blocks. Downloads return the exact original JSON. Reconnects can still verify replayed events by device, session and sequence.

Run summaries, final results, inputs and requests remain in the database. Deleting a conversation removes archive references so file collection can reclaim unused objects. Back up and restore the database and file storage together.

### 3. APIs

With a Run resource name, use `GET /apis/agentuse.net/v1/namespaces/{namespace}/runs/{name}` for the summary. Append `/log` or `/events` for plain text output or events via GET. Append `/cancel` or `/requests/{id}/reply` to cancel or answer via POST.

The following paths share the prefix `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/runs/{run_id}`. See the [Server API](../../server/api.md) for fields, access rules, and errors.

| Scenario | Method and suffix |
| --- | --- |
| Read a Run, its inputs, and requests | `GET`, with `?view=metadata` to read metadata separately |
| Page through execution events | `GET /events?cursor={cursor}&limit={limit}` |
| Read the complete JSON for one event | `GET /events/{event_id}` |
| Request cancellation | `POST /cancel` |
| Answer a native request | `POST /requests/{request_id}/reply` |

The conversation page starts with a Run summary. Opening Run details fetches metadata, event pages use cursors, and individual raw payloads load on demand. The Client reports execution and receives controls over `/api/client/ws`. [Client execution context](../../client/context.md) · [Historical execution service design](../../../designs/v3/server-run.md)

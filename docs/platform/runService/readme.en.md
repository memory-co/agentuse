## runService · Execution service

When someone sends an Agent a message, the input may wait for dispatch or join work already in progress. **A Run records execution that a harness has accepted.** The web interface uses it to show progress, questions that need answers, and the final result. The conversation service owns the shared thread and its rounds. [conversationService](../conversationService/readme.en.md)

### 1. From dispatch to reply

[![M1 goes into coder run R1 and reviewer run R2. Coder also accepts the follow-up M2 into R1. run_inputs connects each message to its actual runs.](./execution.en.svg)](./execution.en.svg)

1. **Dispatch.** The message pins each target's Agent version, device, and harness. The server selects deliverable inputs using the target device and its reported capacity. The message records the dispatch before the harness accepts the input.
2. **Acceptance.** The Client reports the actual `run_id` and `input_id` with `accepted`. The server writes `runs` and `run_inputs`. In the diagram, M1 enters R1 and R2 through different Agents, and R1 also accepts M2. The adapter's acceptance determines which Run gets the follow-up.
3. **Interaction and completion.** The Client reports execution events under its native `session_id`. Users can answer native requests or request cancellation. The Client's `result` establishes the terminal state. When the run produces a reply, runService saves the result and conversationService writes the reply in one transaction. `runs.result_message_id` points to the reply, whose `reply_to_message_id` points to the first input.

Events are deduplicated by `event_seq` within a device and native session. Reconnection reuses input identities and recovers from saved receipts. A conversation round can include several Runs. [Device connections and capacity](../deviceService/readme.en.md) · [Local command and event protocol](../harnessctl/readme.en.md)

### 2. Database tables

| Table | Keys and relationships | Responsibility |
| --- | --- | --- |
| [`runs`](../../../server/internal/database/models/runs.go) | `id` is the Run ID. Links include `conversation_id`, `first_message_id`, and optional `result_message_id` | Native session, execution identity, state, and result |
| [`run_inputs`](../../../server/internal/database/models/run_inputs.go) | `(run_id, input_id)`, with `message_id` pointing to the source message | Accepted-input relationship between Message and Run |
| [`run_file_outputs`](../../../server/internal/database/models/run_file_outputs.go) | `file_use_id`, associated with `workspace_id` and `run_id` | Pins each output file version to the Run that produced it |
| [`run_events`](../../../server/internal/database/models/run_events.go) | `id` and unique `(device_id, session_id, event_seq)` | Reported public events and raw payloads |
| [`run_requests`](../../../server/internal/database/models/run_requests.go) | `request_id`, linked by `run_id` | Native approvals, questions, and user answers |
| [`run_controls`](../../../server/internal/database/models/run_controls.go) | `seq`, linked by `run_id` | Answers, cancellation, and other controls sent to the Client |

The Client publishes output into the conversation file tree. The Server records the Run and fixed file version in the same transaction. Run output listings and reply attachments use this link. Later writes to the same path get their own version IDs. [File service](../fileService/readme.en.md)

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

## decisionService · Decision service

[decisionService](../../../server/internal/service/decision/service.go) records approvals and questions emitted by [harnessctl](../../../harnessctl/README.md). The [Client prompt](../../../client/internal/service/run/context.go) directs agents to use native structured interactions. Plain text never creates a decision. There is no separate creation command.

### One decision per native request

The [Claude Code adapter](../../../harnessctl/harness/claudecode/lib/claudecode.py) preserves all questions from an AskUserQuestion call in one `questions` array. One `request_id` produces one card and one notification per recipient. A run can have multiple independent requests.

For a `question` request with single-choice `language` and multiple-choice `tests`, submit the complete set together. Keys must exactly match question IDs. Each answer must contain nonempty text. A single-choice question takes one value. Multiple-choice questions allow several values. Users can also supply custom text.

```json
{"answer":{"language":"Go","tests":["unit","integration"]}}
```

A `permission` request takes `{"answer":"allow"}` or `{"answer":"deny"}`. Either response completes the decision once the adapter confirms it.

### Questions that continue in another run

1. Server sends `defer_questions=true`. Client sets `HARNESSCTL_DEFER_QUESTIONS=1` for the adapter. A resumable adapter interrupts the turn and includes structured question batches in `result.deferred_questions`. The completed run releases its slot and an idle worker exits.
2. Server saves the result, [decisions](../../../server/internal/service/decision/continuations.go) and notifications atomically. The conversation stays in `waiting`. The round remains open, without an empty reply or an early child report. Deferred questions have no deadline and survive restarts and event archival.
3. One transaction saves the answers, queues a message to the original agent, records `resume_message_id`, marks the decision `replied` and removes its notifications. Concurrent submissions produce one message. Cancelling withdraws all outstanding batches from that run.
4. Client sends the questions and answers as new input to the original session. Claude Code restores history with `--resume`. A new run gets fresh credentials. Its `accepted` event supplies `resume_run_id`. Comment replies and child reports follow the continuation.

[Migration 0004](../../../server/internal/database/migrations.go) adds `deferred` and the two continuation IDs. Update both Server and Client. Preserve the device session and CLI history. If cleanup removes the original session, the message records a delivery failure and the answers remain in the conversation.

### Live approvals and replies

Tool approvals always stay with the original process. Standalone harnessctl, older pinned adapters, and turns with outstanding live approvals use this path. Client keeps the 30-minute limit for live replies.

| Event | State | Inbox |
| --- | --- | --- |
| First `request.pending` | `pending` | Notify each active member of the root conversation |
| Owner or admin submits an answer | `submitting` | Remains unread |
| Disconnection, uncertain receipt, or transport acknowledgment | Unchanged | Remains unread |
| Client explicitly rejects delivery | `pending`, retry allowed | Retain the same notification |
| Native `request.replied` | `replied` | Clear this decision for every recipient |
| Explicit expiration or a run ending with open requests | `expired`, or `cancelled` for requests still open at cancellation | Withdraw obsolete notifications and retain history |

[runService](../runService/readme.en.md) verifies the source device, conversation and run. Decision creation and notification delivery share a transaction. Claiming an open decision and inserting its answer into `run_controls` also share a transaction, so only one concurrent answer wins. The Client uses `harnessctl reply`. The run waits until all requests close.

### Storage and API

[decisions](../../../server/internal/database/models/decisions.go) uses `request_id` as its primary key. It records the workspace, root and originating conversations, agent, run, device, session, payload, answer, responding user and confirmation time. Records survive event archival and are removed with the originating conversation. [Migration 0003](../../../server/internal/database/0003_decisions.go) upgrades `run_requests` from the `0001_resource_inbox` baseline and restores outstanding notifications. Missing historical user identities remain empty.

[inboxService](../inboxService/readme.en.md) groups notifications under `conversation / root_id`, with source `decision / request_id` and event type `decision`. Ordinary read actions skip them. Members can view pending questions. The owner and administrators can answer them directly from the parent.

Paths are relative to `/apis/agentuse.net/v1/namespaces/{namespace}` using AgentUse DTOs.

| Action | API |
| --- | --- |
| Inbox | `GET /conversations/inbox` includes `decision_count` within `unread_count` |
| Pending requests for this conversation and its direct children | `GET /conversations/{id}?view=summary` returns `pending_decisions` when present |
| Decision history | `GET /conversations/{id}/runs/{run_id}?view=metadata` returns `questions` |
| Reply | `POST /conversations/{id}/runs/{run_id}/requests/{request_id}/reply` using the originating conversation ID. HTTP 202 means queued |
| Cancel wait | `POST /conversations/{id}/runs/{run_id}/cancel` withdraws outstanding questions without changing a completed result |

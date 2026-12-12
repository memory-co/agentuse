## decisionService · Decision service

[decisionService](../../../server/internal/service/decision/service.go) records approvals and questions emitted by [harnessctl](../../../harnessctl/README.md). The [Client prompt](../../../client/internal/service/run/context.go) directs agents to use native structured interactions. Plain text never creates a decision. There is no separate creation command.

### One decision per native request

The [Claude Code adapter](../../../harnessctl/harness/claudecode/lib/claudecode.py) preserves all questions from an AskUserQuestion call in one `questions` array. One `request_id` produces one card and one notification per recipient. A run can have multiple independent requests.

For a `question` request with single-choice `language` and multiple-choice `tests`, submit the complete set together. Keys must exactly match question IDs. Each answer must contain nonempty text. A single-choice question takes one value. Multiple-choice questions allow several values. Users can also supply custom text.

```json
{"answer":{"language":"Go","tests":["unit","integration"]}}
```

A `permission` request takes `{"answer":"allow"}` or `{"answer":"deny"}`. Either response completes the decision once the adapter confirms it.

### Lifecycle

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

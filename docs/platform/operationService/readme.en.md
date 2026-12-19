# operationService · Operation service

[简体中文](readme.md)

Each action has one persistent row identifying its caller, resource and outcome within a namespace. The [Server](../../../server/internal/service/services.go) wires this internal service into domain transactions. Resource deletion preserves history by original UID.

[Provider service](../providerService/readme.en.md) uses the `provider` resource type for creation, updates, verification, inventory refresh (`refresh`) and deletion. Audit requests contain the grant name, cloud and account only. Selected imports and refreshes use `node` with the actions `import` and `sync`.

## Attribution

[Begin](../../../server/internal/service/operation/service.go) uses the authenticated user and revalidates execution credentials inside the transaction. It derives roles from the calling Run's conversation. Expired, unaccepted and mismatched credentials fail closed. Server jobs use `BeginSystem`. Request bodies cannot supply attribution.

| Caller | ActorType | ActorID | RunID | CoordinatorConversationID | ExecutorConversationID |
| --- | --- | --- | --- | --- | --- |
| Human | user | User ID | — | — | — |
| Single mode | agent | Agent ID | R1 | — | S |
| Coordinator acting directly | agent | Agent ID | R2 | P | — |
| Delegated executor | agent | Agent ID | R3 | P | C |
| Scheduled cleanup | system | ttl-controller | — | — | — |

When child C opens a preview and parent P closes it, the rows are `open(P,C)` and `close(P,empty)`. Filtering on coordinator P finds both. Resource provenance stays separate from caller identity.

## Storage

The [operations model](../../../server/internal/database/models/operations.go) has 17 fields.

| Columns | Purpose |
| --- | --- |
| `id, namespace, resource_type, resource_id, action` | Stable target UID, such as a `node` or `ingress`. Index by namespace, type, UID and creation time |
| `actor_type, actor_id, run_id, coordinator_conversation_id, executor_conversation_id` | Attribution with separate indexes for each conversation role |
| `status, request, result, error` | Redacted JSON and a public error summary. Exclude credentials, tickets, cookies and raw environment variables |
| `created_at, updated_at, finished_at` | Unix seconds, with null completion time until terminal |

[Node service](../nodeService/readme.en.md) and [ingress service](../ingressService/readme.en.md) own authorization, validation, dispatch, leases and cleanup. For example, an ingress request can pin a node, port and old activation revision in its snapshot. Mutable operation rows provide attribution without tamper resistance.

## Lifecycle

1. After authorization, `Begin` derives a stable ID from namespace and idempotency key. Replays return the existing operation. Changing the target, action, actor, Run or request yields `ErrConflict`.
2. `Start` changes `pending` to `running` exactly once. Only the successful claimant may dispatch external work after commit.
3. `Finish` records `succeeded` or `failed` with the result or error. Terminal rows cannot be overwritten. Reconcile uncertain external outcomes first.
4. `History` returns up to 100 recent rows by namespace, type and resource UID. Owners must authorize access and select public fields before publication.

V2 retains operation IDs, attribution and conversation roles. Unknown actors stay `unknown`. [Migration guide](../../server/database.md#结构版本)

## Synchronous preview operations

[ingressService](../../../server/internal/service/ingress/port_events.go) calls `Record` or `RecordSystem` in the mutation transaction. Each accepted action gets a distinct UUIDv7 operation ID and completes immediately. The history API returns this ID as a string. The target is `resource_type=node_port` and `resource_id=v2_node_ports.id`. The snapshot keeps `node_id`, the public preview ID (`port_id`), port, name, TTL, deadline and source conversations. Closing from coordinator P retains child C in the snapshot while the acting conversation is P. History survives removal of both the route and the target.

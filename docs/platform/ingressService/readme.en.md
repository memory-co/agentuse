# ingressService · Ingress service

[简体中文](readme.md)

> In the [unified design](../agentuse/readme.en.md), `agentuse server ingress` manages access policy, `agentuse client proxy` forwards authorized traffic, and `agentuse harness context port` requests or closes a preview as a Run. A relay cannot grant independent access or extend expiry.

> **Implementation status**　The [node service](../nodeService/readme.en.md) owns port targets. The ingress service manages [AgentUse proxy previews](../agentuse-proxy/readme.en.md). The general ingress API, direct routes and cloud drivers below are planned.

**Users choose the access paths for each node port.** Each Ingress targets one named port on one node in the same workspace. A port can have zero or more Ingress resources. Creating a node runs the application. Creating an Ingress offers the selected route. Users can choose direct node access, AgentUse proxy, both, or neither.

[![Direct access and the AgentUse proxy reach the same web port. A second node can use the same container port independently.](./routes.svg)](./routes.svg)

## 1. Two routes to one application

Choose **Nodes → pr-17 → Ports → web → Add ingress**. The UI shows supported types, reachability, authentication, lifetime and reasons for unavailable options. The user explicitly chooses the type. Direct access also requires an allowed interface and port. Each row shows the actual address, state, expiry, access settings and history.

These independently applicable manifests both reference `pr-17/web` from the [node example](../nodeService/readme.en.md). Use `kubectl get ingresses.agentuse.net -n default` to disambiguate the `agentuse.net/v1` API group from Kubernetes `networking.k8s.io`.

```yaml
apiVersion: agentuse.net/v1
kind: Ingress
metadata:
  namespace: default
  name: pr-17-preview
spec:
  nodeRef: pr-17
  portRef: web
  type: agentuse-proxy
  ttlMinutes: 60
---
apiVersion: agentuse.net/v1
kind: Ingress
metadata:
  namespace: default
  name: pr-17-public
spec:
  nodeRef: pr-17
  portRef: web
  type: node-public
  hostPort: 18080
  ttlMinutes: 30
```

Assume a public IP is configured on the host and the firewall allows access. Both routes work for 30 minutes. After that the listener on `18080` and its connections close while the proxy continues. At 60 minutes the preview closes too. The node keeps running until stopped or expired. A reused public address may point to another application, so direct applications must authenticate their clients.

## 2. Drivers

| `spec.type` | Target | Access path and identity |
| --- | --- | --- |
| `agentuse-proxy` | A host or cloud workload reachable by the Server | Platform login and Ingress grants. Default `/proxy/<preview_id>/` or a dedicated preview domain |
| `node-public` | Host node with a public interface or configured public mapping | Direct traffic with network policy and application authentication. Configure addressing, NAT and firewalls separately |
| `node-private` | Host node with an eligible private interface | Listen on a specified LAN or VPN interface and restrict source networks |
| `cloud-native` | Cloud service with a managed URL and revocable policy | Provider IAM, network policy and application authentication. Cloud Run is the first candidate |
| `load-balancer` | Future extension | Authorized listeners and rules. Account for certificates, cost and cleanup |

Initially support HTTP applications with WebSocket upgrades where available. Require an explicit type. Check capabilities, protocol, authorization and lifetime. Explain failures without silently changing the route. Reject configurations that cannot meet networking, TLS or time limits.

### Target and listener

`nodeRef` identifies the workload node and `portRef` its named application port. Bind to immutable node UID, port ID and runtime revision. In the example `pr-17` owns `web`, while its Docker host `worker-01` supplies the loopback mapping. The driver resolves the authorized Client connection on that host and records the listener node UID and device registration ID separately. The workload needs no embedded Client. On a host running its own application the two node UIDs may coincide.

**Lifecycle owner.** On creation resolve `nodeRef` in the current namespace. The Server projects the Node’s `apiVersion`, `kind`, `name` and `metadata.uid` into read-only `metadata.ownerReferences` as the sole direct owner. Both `pr-17-preview` and `pr-17-public` list only `pr-17`, excluding the listener host `worker-01`. Clients can omit this server-maintained edge. Reject conflicting references. `nodeRef + portRef` selects the traffic target. Stopping the node or closing the ingress revokes the route and retains configuration. Deleting the target registration revokes the route and collects the ingress while preserving audit history. Deleting the ingress leaves the node intact.

Docker and Podman ingress targets a named group port. The `web` container declares `web:80/TCP`. The `health` sidecar only listens on `127.0.0.1:8081` within the group. Ingress accepts no `containerRef` or undeclared internal endpoint. Members share an IP and port space. The declaring member name supports diagnostics and auditing only. Use separate nodes when workloads require isolation.

Nested deployments require a listener with a verified path to the declared endpoint. Never walk up the tree looking for a public address. Reject publication if the path or permission is missing. Resetting a connection revokes only its bindings. Recreating a node with the same name never transfers existing routes. A provider-managed route can operate without a Client.

### AgentUse proxy

Reuse [agentuse-proxy](../agentuse-proxy/readme.en.md) preview URL modes, origin checks, one-use launch tickets, short-lived cookies and per-request permission checks. Strip platform credentials before forwarding. Allocate a new preview ID for every opening. Isolate connection pools by Ingress UID, activation revision and runtime revision.

- On hosts reuse `/data`, TLS and yamux. A connection shares a managed tunnel among proxy routes. The Client verifies group sandbox identity and revision before hot-reloading the loopback allowlist. Only registered route IDs and revisions can be dialed. Reject caller-selected destinations.
- For cloud workloads use validated private endpoints or IAM-protected services. ECI and Fargate require VPC routing and restricted security groups. Cloud Run requires a token scoped to the verified service audience. Fail closed if the upstream is unreachable.

### Direct host access

The Client receives configuration over `/api/client/ws`. An independent local listener forwards traffic to the Docker or Podman group loopback mapping. Traffic bypasses both the Server and `/data`. For example, `203.0.113.10:18080 → 127.0.0.1:49152 → pr-17:80`. Adding or removing a listener never changes group port publication or rebuilds the group.

- Only allow interfaces and port ranges approved by the registrant. Omit `bindAddress` only when one eligible address exists. Never default to all interfaces. An observed egress IP does not prove inbound reachability. With NAT, verify the advertised address and mapping independently of the local binding. Never reconfigure routers, firewalls or cloud security groups automatically.
- Specify `hostPort` or let the host allocate one. The Client coordinates registrations across workspaces on the same machine. Check network namespace, transport, address and port, including wildcard and dual-stack overlap. The OS bind is authoritative. Hold the socket before acknowledging success. Report `PortInUse` for an occupied fixed port without silently picking another port or identifying its owner.
- Report `Listening` separately from `Reachable`. Reachability stays unknown without a probe from the relevant network. Public access must clearly disclose the lack of platform login and require appropriate authentication and TLS at the application or upstream gateway. Changing workspace grants alone cannot block an external caller who knows the address.

### Cloud-native access

Use the profile identity to create a route or grant invocation access. Persist provider rule and grant IDs. On closure remove only grants owned by this Ingress. Preserve permissions needed by the runtime or other routes. Reject combinations that cannot be revoked independently or lifetimes the driver cannot enforce. Cloud Run can serve both proxy and provider-authorized traffic through one application port. Its base URL can survive revocation of the access granted by this route.

## 3. Lifecycle and recovery

1. **Create.** Resolve `nodeRef` and `portRef` transactionally to workspace, node UID, port ID and runtime revision. Check readiness, type and authorization. Persist the Ingress, operation with its idempotency key and audit snapshot. Workers reconcile by UID and activation revision. Initial creation requests opening. Report the actual address on success. Identical applies never reopen or renew.
2. **Use.** The target and type are immutable. Create a parallel route to validate and switch. Report `phase`, `conditions`, `observedGeneration`, `runtimeRevision`, `address`, `expiresAt` and redacted errors. Phases include `Pending`, `Active`, `Closing`, `Closed`, `Expired`, `Failed` and `Unknown`. Clean up partial allocations on failure.
3. **Expire.** Default to 60 minutes from acceptance, capped by node expiry. Only authorized humans may set `ttlMinutes: 0` to remove the additional deadline. Node renewal never extends routes automatically. AI must request a finite policy-bounded lifetime. Retain closed or expired configurations. Explicit `open` rechecks authorization and invalidates previous tickets.
4. **Revoke.** On closure, deletion, loss of target permission or node termination, block new traffic, revoke tickets and routes, and close the affected listener and streams. Keep unconfirmed cleanup in `Closing` or `Unknown` and retry. Finish deletion after driver confirmation. Leave other routes intact.
5. **Recover.** Bind a short control lease to the runtime revision on the host. Renew via existing heartbeats without extending business TTL. On disconnection close listeners and streams by the earlier deadline. Revoke immediately on group termination, sandbox loss or mapping change to avoid loopback reuse. Reconcile database deadlines and actual resources on Server restart. Direct and cloud revocation can lag during outages. Display pending confirmation.
6. **Member recovery.** On app or native sidecar restart or loss of confirmed group readiness, local drivers suspend forwarding, drop existing streams and report `Pending`. Successful regular init completion never revokes a route. Resume only after readiness, reachability, authorization, lease and deadline checks. The node UID, port ID, revision, sandbox and mapping must be unchanged and the route still requested open. TTL keeps running throughout. Replacing the group requires explicit reopening.

## 4. Permissions and conversations

Follow [resource permissions](../permissionService/readme.en.md). Creation requires node edit rights and target authorization for the selected route. The host administrator must allow public publication explicitly. Ingress management starts private. Viewers see redacted status, users can visit proxy previews and editors can open, close and renew. Owners or workspace administrators control sharing and deletion. Recheck target grants on each opening and renewal. Direct and cloud-native traffic uses the authentication supported by its actual data path.

Proposed [Client context commands](../../client/context.md) include `context ingress create pr-17-preview --node pr-17 --port web --type agentuse-proxy --ttl-minutes 60`, `context ingress list` and `context ingress close pr-17-preview`. AI uses explicit Run grants. Host node access alone never grants public publication. A coordinator can inspect and close routes created by direct children it delegated, without inheriting rights to retarget, renew, expand visibility or delete nodes.

The [operation service](../operationService/readme.en.md) distinguishes `user`, `agent` and `system`. When C opens and P closes a route, opening records coordinator P and executor C. Closing records only P. Preserve source C, listener, target node and port in ingress and request details. Direct traffic bypasses Server logging.

## 5. Storage and API

| Table | Contents |
| --- | --- |
| [`v2_ingresses`](../../../server/internal/database/models/ingresses.go) | Workspace, UID, unique active name, owner, node UID, port ID, type, driver settings, desired state, activation revision, TTL, deadline and source conversation |
| [`v2_operations`](../../../server/internal/database/models/operations.go) | History by `resource_type=node_port` and port ID. Exclude keys, cookies and tickets |

`v2_ingresses.binding` stores the current sandbox, mapping, published address and cloud references. Separate columns hold the listener node, device, runtime revision, preview ID and lease. Keep `request.cleanupTarget` on the cleanup operation until revocation is confirmed before reopening. See [node storage](../nodeService/readme.en.md).

Reuse `resource_metadata` and the permission service. Send observable connection counts and provisioning latency to the [metrics service](../metricService/readme.en.md). Prefix all proposed routes with `/apis/agentuse.net/v1/namespaces/{namespace}`. The UI, kubectl and Runs share validation. Support ordinary apply without Watch.

| Action | API |
| --- | --- |
| Available types and constraints | `GET /ingressclasses?nodeRef={node}` |
| List, create and filter | `GET/POST /ingresses`, `GET /ingresses?nodeRef={node}` |
| Inspect, configure and delete | `GET/PUT/PATCH/DELETE /ingresses/{name}` |
| Status, audit and sharing | `GET /ingresses/{name}/status`, `GET /ingresses/{name}/events`, `GET/PUT /ingresses/{name}/access` |
| Open, renew or close | `POST /ingresses/{name}/{open,renew,close}` |
| Issue a proxy preview ticket | `POST /ingresses/{name}/preview` for `agentuse-proxy` only |

Async actions return `202` and an operation ID. Deduplicate with `Idempotency-Key`. Return `409` for synchronous binding or version conflicts, `403` for denied access and `422` for unsupported settings. Report asynchronous driver failures in status.

## 6. Migration and acceptance

First [report the process or container](../nodeService/readme.en.md) with `agentuse harness context node report`. Use the returned `node_id` as `NODE_ID`. The preview belongs to the child while the parent Client handles forwarding.

The current [proxy implementation](../../../server/internal/service/ingress/service.go) keeps `/devices/{id}/ports`, `/deviceports` and `agentuse harness context port open PORT --node NODE_ID`. The public preview ID is the ingress ID. The [Go query](../../../server/internal/service/nodequery/queries.go) joins `v2_ingresses` to `v2_node_ports` by namespace, node ID and port ID. Only `agentuse-proxy` routes with `preview_id = id` and a TCP target qualify. The ingress supplies the desired state and expiry, and the port supplies the number. Each preview requires a node. Its default lifetime is 60 minutes. A human can request zero for no deadline. An agent may request 1–1440 minutes. Expiry disables a human route and removes an agent route.

The general ingress API and additional drivers above are planned. The offline v1 import maps previews through verified Client bindings and moves event snapshots to operations. Remove unbound previews before import.

Test same-device container port reuse, fixed port contention across workspaces, proxy and direct coexistence, independent closure, offline expiry, Server restart, recreation with the same node name, delegation audit and failed cloud cleanup. Confirm old bindings cannot forward to replacement containers.

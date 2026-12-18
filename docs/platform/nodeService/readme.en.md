# nodeService · Node service

[简体中文](readme.md)

> **Proposal.** [Migration 0011](../../../server/internal/database/0011_nodes_ingresses.go) creates the schema. Node APIs, topology maintenance and runtime orchestration are pending. [Device authentication service](../deviceService/readme.en.md) retains Client authentication and execution.

**Each distinct runtime environment has one Node identity.** When cloud inventory finds an Alibaba Cloud ECS VM and AgentUse Client subsequently registers on that VM, the platform adds a component and connection to the existing node. Each independent Docker or Podman group on the VM is one child node. Its members share identity, networking and lifecycle. A node can run AgentUse Server, Client, both or neither.

[![Cloud inventory and Client registration resolve to one VM. Child nodes nest under their actual hosts. Ingress references a named node port.](./architecture.svg)](./architecture.svg)

## 1. Nodes, components and connections

An AgentUse Node represents either a host or a workload. Roots and leaves use the same resource model. Creating children depends on available runtimes, resources and authorization.

| `type` | Example `provider` | One node represents |
| --- | --- | --- |
| `physical` | `local` | A physical server or personal computer |
| `vm` | `aliyun`, `aws`, `gcp`, `kvm` | An ECS, EC2, Compute Engine or local virtual machine |
| `container` | `docker`, `podman`, `aliyun`, `aws` | One local group with one or more containers, an ECI group or a Fargate task. Initially one application container per cloud group or task |
| `service` | `gcp` | A Cloud Run service. Its identity remains stable as replicas scale or change |

- **Node** holds identity, ownership, spec, state and capabilities. Type describes resource shape. Provider and external resource kind select the driver. Cloud inventory can discover a node without a Client.
- **Component** records each installation of AgentUse Server or Client and the process state. A node can have several installations of either kind. Ordinary processes share their node. Components in a group belong to its node and carry a `containerName` to identify the member. The host records the hosting relationship.
- **Connection** represents a Client enrollment with a specific Server and workspace. Connections have separate credentials, revocation state and WebSockets. The local Client manages one shared pool of execution capacity.
- **Port** declares an application port. Each port can have zero or more [Ingress resources](../ingressService/readme.en.md) using proxy, public, private or supported cloud access.

## 2. Discovery and identity reconciliation

Cloud inventory reports the account, region, resource kind and external ID of an ECS VM. Its detail page can issue a one-use Client enrollment command. Once enrollment and target binding are verified, a single row shows cloud power state, Client connections, harnesses and resource usage.

1. **Stable identity.** Assign an immutable UID within a Server. Use provider, account or project, scope (region or zone), resource kind and canonical external ID as the unique cloud key. Multiple profiles observing that key share a UID. Local identities include the host UID, runtime identity and external resource ID. Discover Podman groups by Pod ID and managed Docker groups by verified node UID, revision and sandbox ID. A member ID identifies one container attempt. Import standalone containers without group evidence as single-member nodes. Exclude addresses, ports, image names and reusable names.
2. **Either arrival order.** If inventory arrives first, bind enrollment to that node. If the Client arrives first, register its local node and key identity and associate verified cloud identity later. SN, fingerprint and hostname offer candidate matches only. Require verified evidence or administrator confirmation. Never merge on self-reported cloud IDs. Handle concurrent discovery with uniqueness constraints and transactional rereads.
3. **Conflicts.** When two existing UIDs claim the same target, suspend automatic adoption. Show evidence for administrator review. Reassign references transactionally, retain historical mappings and audit, recheck grants and revoke affected routes. Never union permissions automatically.
4. **Workspace isolation.** Map a single underlying UID to per-workspace names and grants through `node_workspaces`. Expose only the authorized projection, components and connections. Matching across workspaces never grants access or reveals other workspace memberships. Separate Servers maintain independent inventories.
5. **Independent status.** Cloud APIs report power, region and provisioned size. Clients report samples, components and execution capabilities. Timestamp each source separately. A running VM may have an offline Client. Sync failure or expired credentials mark observations stale without implying deletion.

## 3. Hosting and provenance

`parent_node_id` records one actual host at most. `created_by_node_id`, `created_by_run_id`, `conversation_id` and `parent_conversation_id` record creation provenance separately. Cloud resources without an observable host can be roots. Leave unknown provenance empty.

```text
worker-01  (Aliyun ECS · Client)
├── devbox  (Docker · Server + Client)
│   └── test-db  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

A laptop that provisions `worker-01` through a cloud API is its creator. If `devbox` starts a container through the host Docker socket, the new container belongs under `worker-01`. Only an independent nested runtime adds a level. Host socket passthrough and privileged workloads are disabled by default. Nested virtualization requires separate configuration and authorization.

There is no fixed depth. Lock affected nodes and traverse parents on writes to reject self-parenting and cycles. Page immediate children and hide inaccessible ancestors. Check host capacity and workspace quota at each level. Avoid double counting nested usage in aggregate metrics. Hosting never confers control. Block destructive actions when children outside the cascade or other workspaces depend on a node. On external host shutdown mark unreachable children unknown and suspend ingress.

### Hierarchy queries and deletion policy

`nodes.parent_node_id` is authoritative for placement. The rebuildable `node_closure` table stores one path per `(ancestor_id, descendant_id)` primary key. Depth is zero for self, one for a direct child and two for a grandchild. There is no fixed maximum depth. The branch `worker-01 → devbox → test-db` produces six rows.

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| devbox | devbox | 0 |
| test-db | test-db | 0 |
| worker-01 | devbox | 1 |
| devbox | test-db | 1 |
| worker-01 | test-db | 2 |

Names stand in for internal IDs. `node_closure_down` indexes ancestor, depth and descendant. `node_closure_up` indexes descendant, depth and ancestor. Resolve an authorized starting point in the workspace and fetch descendants in one query. Apply the caller's read permissions before pagination. Paths confer no rights.

```sql
SELECT w.id, w.name, n.phase, c.depth
FROM node_closure c
JOIN nodes n ON n.id = c.descendant_id
JOIN node_workspaces w ON w.node_id = n.id
WHERE c.ancestor_id = ? AND w.workspace_id = ? AND c.depth > 0
ORDER BY c.depth, c.descendant_id;
```

- **Writes.** The proposed nodeService locks affected nodes and writes the parent pointer, self row and paths from all ancestors of the parent at depth plus one in one transaction. Reject moves under self or a descendant. Keep paths inside the moved subtree and replace paths crossing its boundary. Add the distance to the new parent, one edge and the distance within the subtree. Remove affected paths on deletion. Storage is the sum of one plus each node's ancestor count, quadratic for a chain.
- **Deletion.** `spec.management` governs control of the runtime. Each child's `spec.deletionPolicy` defaults to `restrict`, blocking host destruction while that child exists. Only an authorized managed child can opt into `cascade`. Preflight grants, shared dependencies and policies at each level. Revoke routes and release leaves first. Keep records and retries for unconfirmed work. Removing a workspace projection leaves the physical cloud resource intact.
- **Derived owners.** Return `metadata.ownerReferences` as read-only output without a generic ownership table. A cascading child references only its immediate host Node in the management workspace. Roots and restricted children return an empty list. An Ingress references its target Node within the namespace. Use `node_workspaces.id` for `uid` together with `apiVersion`, `kind`, `name`, `controller: false` and `blockOwnerDeletion: true`. Hide inaccessible parents. Reject cascade without a parent projection in the management workspace and reject owner edits via apply. Arbitrary multiple owners are out of scope.
- **Identity boundary.** `deviceService` owns Client enrollment, certificates, live connections and harnesses. `node_connections.device_id` binds an existing registration to at most one Client installation. An installation can have several workspace registrations. Discovered nodes may have none. Credential reset preserves the node. Removing a registration detaches it and revokes dependent routes without deleting cloud resources or other registrations.

## 4. Component status and execution

`status.components` reports installation, process state, version, source and observation time separately for Server and Client. Installation and process state use `True / False / Unknown`. Only trusted local probes or verified component reports establish presence or absence. Cloud inventory alone, stale observations and insufficient privileges yield unknown. `connected` belongs to a connection and can vary by workspace.

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
spec:
  type: vm
  provider: aliyun
  management: observed
status:
  phase: Running
  components:
    - {id: server-1, kind: server, installed: "True", running: "True", version: v0.4.1, source: localProbe, observedAt: "2026-12-16T10:00:00Z"}
    - {id: client-1, kind: client, installed: "True", running: "True", version: v0.4.1, source: heartbeat, observedAt: "2026-12-16T10:00:00Z"}
  connections:
    - {componentRef: client-1, deviceID: dev-example, connected: true}
  capabilities:
    docker: true
    podman: true
    kvm: true
    harnesses: [codex, claudecode]
```

This is an example query response. The Server supplies `status`. Apply cannot assert capabilities. Node details show the hosting tree, provenance, components, connections, harnesses, metrics, ports and ingress. Managers and executors select **Node + Harness**. Resolve an authorized connection in the current workspace and verify installation, grants and capacity before dispatch. Choose by installation ID for duplicate names. Pin the node UID, connection ID and installation ID to the Run. Workload availability, Client connectivity, harness availability and ingress reachability are independent.

## 5. Creating and managing child nodes

Under **Nodes → New**, enroll a host, import cloud resources or create a workload from an image. Starting from a host preselects `parentRef` and filters available runtimes by capabilities and permission. This child runs on Docker on `worker-01` and is the target of the [ingress example](../ingressService/readme.en.md).

```text
worker-01
└── pr-17  (Node)
    ├── initContainers
    │   ├── prepare   → site/index.html
    │   └── health    → localhost:8081  (Sidecar)
    ├── containers
    │   ├── web       → :80/TCP        ← Ingress
    │   └── reporter  → site/status.txt
    └── volumes
        └── site      (emptyDir)
```

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: pr-17
spec:
  type: container
  provider: docker
  management: managed
  parentRef: worker-01
  deletionPolicy: restrict
  desiredState: Running
  ttlMinutes: 120
  restartPolicy: Always
  terminationGracePeriodSeconds: 30
  volumes:
    - name: site
      emptyDir: {}
  initContainers:
    - name: prepare
      image: docker.io/library/busybox:1.37
      command: ["sh", "-ec", "echo ready > /site/index.html"]
      volumeMounts:
        - {name: site, mountPath: /site}
    - name: health
      restartPolicy: Always
      image: docker.io/library/busybox:1.37
      command: ["sh", "-ec", "echo started > /tmp/index.html && exec httpd -f -p 127.0.0.1:8081 -h /tmp"]
      startupProbe:
        exec: {command: ["wget", "-qO-", "http://127.0.0.1:8081/"]}
        periodSeconds: 2
  containers:
    - name: web
      image: docker.io/library/nginx:1.27-alpine
      ports:
        - {name: web, containerPort: 80, protocol: TCP}
      volumeMounts:
        - {name: site, mountPath: /usr/share/nginx/html, readOnly: true}
      readinessProbe:
        httpGet: {path: /, port: web}
        periodSeconds: 5
      resources:
        requests: {cpu: 100m, memory: 64Mi}
        limits: {cpu: 500m, memory: 256Mi}
    - name: reporter
      image: docker.io/library/busybox:1.37
      command:
        - sh
        - -ec
        - |
          while true; do
            wget -qO- http://127.0.0.1:8081/ > /site/status.tmp &&
              mv /site/status.tmp /site/status.txt
            sleep 10
          done
      volumeMounts:
        - {name: site, mountPath: /site}
```

Use `kubectl get nodes.agentuse.net -n default` to select the API group explicitly. AgentUse Nodes are namespaced, while core Kubernetes Nodes have cluster scope. Support ordinary apply for managed specs without Watch. Cloud workloads use `cloudProfileRef` and a matching provider and type, with no fictitious parent. Moving to another target requires a new node.

- `observed` covers discovered or enrolled resources. Cloud lifecycle access is read-only by default. Client execution remains subject to its own grants. Unlinking a workspace or revoking an enrollment leaves the machine intact. Adoption requires explicit verification of cloud rights, identity, impact and authorization. Ordinary apply cannot elevate management rights.
- `managed` covers provisioned or explicitly adopted resources. Drivers expose supported lifecycle operations. A proposed 120-minute default from start acceptance applies only to newly provisioned temporary containers or managed services. Existing hosts, imported VMs and enrollments have no automatic destruction deadline. AI-created temporary workloads need a policy-bounded lifetime. Stopping preserves the spec. Cloud machine destruction requires explicit authorization.

### Docker and Podman container groups

**One group occupies one Node.** Creating `pr-17` adds one child under `worker-01`. The Containers tab shows init containers, native sidecars and apps with their images, states, restart counts and logs. In this example `prepare` writes the home page and `health` serves HTTP within the group. Every ten seconds `reporter` reads it over `localhost` and updates the volume mounted read-only by `web`. Both apps can start concurrently. The single ingress target `pr-17/web` serves `/` and `/status.txt`. To deploy a new group on an authorized Podman host with the same capabilities, change only `provider` to `podman`.

The host Client implements core Kubernetes [Pod lifecycle](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/), [init container](https://kubernetes.io/docs/concepts/workloads/pods/init-containers/) and [native sidecar](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/) semantics without a Kubernetes cluster. The object remains an `agentuse.net/v1` Node. AgentUse manages `parentRef`, authorization, deadlines and ingress.

| Field | Contract |
| --- | --- |
| `spec.containers[]` | At least one app. Use this array even for one container. Names are unique across both arrays. Each member declares its own `image`, `command`, `args`, `env`, `workingDir`, `resources`, `volumeMounts` and `securityContext`. Local groups reject top-level `image`, `resources` and `ports` |
| `spec.initContainers[]` | Start in order. Regular init containers must exit successfully and cannot declare probes, lifecycle hooks or ports. Only `restartPolicy: Always` marks a native sidecar. Sidecars support probes, ports and mounts |
| `spec.volumes[]` | Initially support `emptyDir`. Names must be unique and mounts must reference declared volumes. Support `readOnly` per mount. Preserve data across member restarts within the same revision. Clean up on group destruction. Root filesystems and PID namespaces are separate by default |
| `containers[].ports[]` and sidecar ports | Share one network namespace, IP and `localhost`. Project named ports into `node_ports`. Names and `(protocol, containerPort)` pairs must each be unique within the group. Default to `TCP`. Different groups on the same host can reuse port numbers. Initially expose only HTTP over TCP through ingress. Leave undeclared listeners internal and reject member-level `hostPort` |
| `spec.restartPolicy` | Default `Always`. `OnFailure` retries failures only. `Never` disables retries. Native sidecars restart independently while the group is active. Retries cannot extend the node TTL |

Resolve startup commands against each image. `command` overrides the entrypoint and `args` supplies arguments. Specify a shell explicitly for scripts. Start with empty volumes and disable automatic copying from image directories. Members share a trust boundary. Use separate nodes for user isolation. Ephemeral debug containers, persistent volumes and Kubernetes scheduling are outside the initial scope.

#### Startup, restart and termination

1. **Prepare.** Validate runtime capabilities, images, mounts, ports, resources and security policy before creating anything. Return `422` with the field path for unsupported options. For CPU and memory separately, sum app requests plus all sidecars for steady state. For each init step, sum the current member plus already started sidecars. Reserve the peak across stages plus runtime overhead. Apply workspace defaults for missing values. Enforce per-member `limits` and reject placements where enforcement is unavailable.
2. **Initialize.** Create the shared network and volumes. Start `initContainers` in order. Retry failed regular init containers with backoff according to the group policy. Under `Never` fail the group immediately. Advance when a sidecar starts, waiting for its `startupProbe` if configured. Its `readinessProbe` contributes to group readiness. Start apps concurrently after all init gates pass. Apps have no guaranteed startup order.
3. **Run.** Support `exec`, `httpGet` and `tcpSocket` probes. Startup gates liveness and readiness checks. At the startup or liveness failure threshold, terminate the affected member and apply its restart policy. Readiness failures only suspend traffic. Set `Ready=True` when all apps and native sidecars are ready. Use capped exponential backoff. Preserve the network, volumes and completed init steps across member restarts. Track outcomes by node UID, runtime revision, member name and attempt. Inspect actual state before resuming after reconnect. Init steps must tolerate replay.
4. **Finish.** Once all apps have exited with no retries pending, derive `Succeeded` or `Failed` from their results. Sidecars do not block completion. On stop, replacement or expiry, isolate ingress and disable restarts first. Terminate apps, then native sidecars in reverse declaration order. Share one `terminationGracePeriodSeconds` budget (default 30 seconds), force remaining processes to exit on timeout and release networking and volumes. Accept no traffic after expiry. Sandbox loss or group replacement starts a new revision with fresh initialization.

#### Runtime mapping

| Driver | Runtime objects and ownership |
| --- | --- |
| [Docker Engine](https://docs.docker.com/engine/network/#container-networks) | The Client creates an infrastructure container to own networking and loopback mappings. Members join via `NetworkMode=container:<sandbox-id>` and mount shared volumes separately. Publish ports only on the infrastructure container and remove it last |
| [Podman](https://docs.podman.io/en/latest/markdown/podman-pod-create.1.html) | The Client creates a native Pod with shared networking, an infra container and pod-level loopback mappings. Create, start and observe members individually so a blanket Pod start cannot bypass init gates. Remove the Pod last |

The Client owns probes, init sequencing, restart policy and cleanup on both drivers. Disable runtime auto-restart to avoid competing controllers. Exclude infrastructure containers from the workload list. Verify networking, user mappings, volume permissions and cgroup support in rootless mode. Never escalate silently. Initial cloud drivers keep their single-app limits. Reject a group the driver cannot represent instead of running only its first member.

### Image and target selection

Accept OCI references with a tag or `@sha256:…`. Resolve and validate the image for the target platform and record the requested reference, platform and actual digest. The Client pulls and pins each member image through Docker or Podman on the host. Managed cloud services pull through their configured identity. Image layers never pass through the Server. Pin mutable tags on first deployment and reuse the digest on retries and restarts. Resolve a new digest only on explicit refresh or image change.

| Target | Launch and stop | Internal endpoints and limits |
| --- | --- | --- |
| Host node / Docker or Podman | The Client orchestrates a group as above and removes it in dependency order | Allocate a dedicated ephemeral `127.0.0.1` port per publishable group port. Verify actual mappings |
| Alibaba Cloud ECI | Create one elastic container group and delete it on stop. Wait for release | Record the private group IP. Multiple declared ports, no public IP |
| AWS ECS Fargate | Register a managed task definition and start one standalone task. Stop the task and retire unused managed definition revisions | Use the task ENI private IP under `awsvpc`. Deny external ingress by default. Multiple ports supported |
| GCP Cloud Run Service | Create an IAM-protected service with scaling limits. Delete on stop and recreate from the stored spec on restart | One HTTP application port. Listen on `0.0.0.0:$PORT`. Record the service URL and deny anonymous invocation by default. Scaling to zero still counts as available |

Cloud Run may replace the underlying container. Choose another target for multiple HTTP ports or a continuously running process. The initial container design supports stateless workloads. Replacements discard the writable layer. Only targets that support background tasks accept zero ports.

The [settings service](../settingService/readme.en.md) manages profiles scoped to a workspace, provider, account or project, region, network, registry policy, credential references, quotas and authorized users. Configure a vSwitch and security group for ECI, a cluster, subnets, security groups and task execution role for AWS, and project, region, ingress and invocation identity for GCP. Prefer short-lived identities. Separate provisioning, image pull, application runtime and invocation privileges. Store references only in specs, YAML, events and logs. Never pass management credentials to the workload.

Check host opt-in, runtime version, architecture, registry access, size, port capabilities, networking and quotas before provisioning. Reject unavailable image sources or unsupported capabilities. No automatic cross-registry copying, target changes or public fallback. Disallow privileged containers, host networking, Docker or Podman socket mounts, arbitrary host directories and Client credentials.

## 6. Control and recovery

1. Authenticate the user or Run ticket. Check workspace, target authorization and quota. Commit the desired spec, resource version, pending operation and audit entry together before making external calls. Return `Pending` and let the UI query status.
2. A worker leases the node. Cloud operations use provider APIs. Client operations use `/api/client/ws` with operation ID, node UID, runtime revision and spec digest. The Client reports phases and actual bindings on changes and reconnects. No additional polling connection is required.
3. Adapters report capabilities, ensure presence, inspect state and ensure release. Generate external identities from workspace, node UID and revision. Use provider idempotency tokens and recover by external ID, deterministic name or labels. Inspect an uncertain creation result before retrying.
4. Report `phase`, `observedGeneration`, `runtimeRevision`, `conditions` and port readiness in `status`. Key `initContainerStatuses[]` and `containerStatuses[]` by member name and report image digest, runtime ID, `state`, `lastState`, `ready`, `started`, `restartCount`, exit code and reason. Runtime state, application readiness and external reachability have separate checks. A disconnected host or cloud timeout sets `Unknown` and blocks new bindings. Reconcile and reject stale reports on reconnect.
5. Image, argument, resource or port declaration changes may require replacement. Revoke access paths before releasing the old runtime and starting the next one. Brief downtime is possible. Recover local members according to group policy. Stop retrying once the group is terminal. Starting it again requires explicit action.

### Contract with the ingress service

- **Resolve.** Port names and `(node_id, protocol, container_port)` are unique within a node. Resolve the workspace, node name and port name to node UID, port ID, runtime revision, protocol and readiness. Only trusted drivers read the internal address. Reject caller-supplied upstream IPs. Recreating a name issues new IDs.
- **Bind.** Check the target is outside stop, replace and delete transitions and persist the association in one transaction. Verify the revision before and after the driver operation. Stale results can clean up old resources only. The runtime owns internal endpoints. The ingress service owns published addresses and listeners.
- **Revoke.** Block new bindings and persist revocation requests before group stop, expiry, restart, replacement or deletion. Wait for route isolation before planned replacement. On unexpected group exit or forced stop, prioritize workload shutdown, prevent endpoint reuse by old routes and track unconfirmed cleanup. Reopening requires explicit authorization after restart.
- **Separate deadlines.** Ingress cannot outlive a temporary node. Closing one route leaves its workload running and potentially billable. Server restart, reconnect and duplicate submissions never renew deadlines. Resetting one connection revokes its credentials and dependent routes while preserving the node and other connections.

Managed destruction enters `Deleting` until runtime and ingress cleanup are confirmed. Retain external IDs and quota on failure. Retry with backoff and alert operators. Emergency revocation closes the control channel and flags offline containers for verification. The Client enforces local deadlines. Cloud unavailability does not confirm billing has stopped.

## 7. Storage and API

| Table | Responsibility |
| --- | --- |
| [`nodes`](../../../server/internal/database/models/nodes.go) | Server-wide UID, type, provider, management mode, host, creator, managing workspace, desired state and generation |
| [`node_closure`](../../../server/internal/database/models/nodes.go) | Ancestor, descendant and relative depth for subtree and reverse traversal |
| [`node_workspaces`](../../../server/internal/database/models/nodes.go) | Workspace-local name, role and grant references. Unique name per workspace and unique `(workspace_id, node_id)` |
| [`node_providers`](../../../server/internal/database/models/nodes.go), [`node_identities`](../../../server/internal/database/models/nodes.go) | Separate provider configuration and credential references from verified identities. An external identity binds to one node with potentially several sources |
| [`node_runtimes`](../../../server/internal/database/models/node_runtimes.go) | Node UID, runtime revision, external ID such as Pod or sandbox ID, actual bindings, observation and release times |
| [`node_containers`](../../../server/internal/database/models/node_runtimes.go) | Unique by node UID, revision, member name and attempt. Record role, init order, digest, runtime ID, state, result and log reference |
| [`node_components`](../../../server/internal/database/models/node_connections.go) | Node UID, optional member name, installation ID, kind, version, installation and process states, source and observation time |
| [`node_connections`](../../../server/internal/database/models/node_connections.go) | Map a device ID to its Client installation. Reuse [`devices`](../../../server/internal/database/models/devices.go), [`device_certificates`](../../../server/internal/database/models/device_certificates.go) and [`device_harnesses`](../../../server/internal/database/models/device_harnesses.go) for enrollment, credentials and harnesses |
| [`node_ports`](../../../server/internal/database/models/node_runtimes.go) | Stable port ID, node UID, declaring member, name, transport protocol and application port. The ingress service manages external listeners, addresses, permissions and expiry |
| [`node_operations`](../../../server/internal/database/models/node_operations.go), [`node_events`](../../../server/internal/database/models/node_operations.go) | Durable idempotency keys, leases, retries, actors, acting and target nodes, Run, parent and child conversations, actions and outcomes |

Reuse `resource_metadata` with `node_workspaces.id` as the immutable projection UID. Use [resource permissions](../permissionService/readme.en.md). Separate viewing, harness use, child creation, lifecycle and publication grants. Only the managing workspace can authorize destruction of a shared node. Send CPU, memory, disk, load and startup latency to the [metrics service](../metricService/readme.en.md). Count each sample once across connections. Archive logs through the [file service](../fileService/readme.en.md).

Use the [control plane](../cloudNativeControlPlane/readme.en.md) prefix `/apis/agentuse.net/v1/namespaces/{namespace}`.

| Action | Proposed API |
| --- | --- |
| Cloud discovery | `GET /nodeproviders`, `POST /nodeproviders/{name}/sync` |
| Manage nodes | `GET/POST /nodes`, `GET/PUT/PATCH/DELETE /nodes/{name}`. Deleting an observed node only unlinks it |
| Immediate children, components and connections | `GET /nodes?parentRef={name}`, `GET /nodes/{name}/components`, `GET/POST /nodes/{name}/connections` |
| Descendants, exact depth or depth limit | `GET /nodes?ancestorRef={name}` with optional `depth=2` or `maxDepth=3` (mutually exclusive positive integers). Excludes self |
| Ancestors | `GET /nodes/{name}/ancestors`, root to immediate host with inaccessible nodes filtered out |
| Reset a connection | `POST /nodes/{name}/connections/{connection}/reset` |
| Status, history, logs, harnesses and ports | `GET /nodes/{name}/{status,events,logs,harnesses,ports}` |
| Members and individual logs | `GET /nodes/{name}/containers` and `GET /nodes/{name}/logs?container=web&previous=true`. Require a name for multiple members. `previous` reads the preceding attempt of that member |
| Managed lifecycle | `POST /nodes/{name}/{start,stop,restart,renew}`. Async actions return `202` with an operation ID and support `Idempotency-Key` |
| Sharing and ingress | `GET/PUT /nodes/{name}/access`, `GET /ingresses?nodeRef={name}` |

## 8. Migration and acceptance

Verify node identity before linking existing enrollments. Keep the original harness records. Preserve historical device IDs, credential generations, conversations, Runs and agent versions. Reconcile duplicates after verification. Historical execution records keep their original identities with mappings to current nodes. Enrollment grants no implicit Docker, Podman or cloud management rights. Reauthorize old ports under the [ingress migration plan](../ingressService/readme.en.md).

Test both discovery orders and concurrency, VMs sharing an SN, workspace isolation, independent resets, concurrent Server and Client, nesting and cycle prevention, host outages, cloud cleanup failure and stale route invalidation after name reuse.

On both Docker and Podman test failed init gating, sidecar startup and reverse shutdown, shared storage and loopback, port collisions within a group, port reuse across groups, single-member recovery, reconnect deduplication, per-member logs, group expiry cleanup and rejection of unsupported fields.

Test self rows, traversal, subtree moves and rollback, closure rebuilds, workspace filtering, restricted deletion and explicit cascading.

# nodeService · Node service

[简体中文](readme.md)

**A Node is a runtime environment managed as one unit in a workspace.** A host, a cloud VM, a reported process or a group of containers sharing a network and lifecycle can each be one node. Capabilities, resources and permissions determine whether it can host other nodes.

The [node service](../../../server/internal/service/node/service.go) manages placement, access, device links and [asynchronous actions](../../../server/internal/service/node/lifecycle.go). The [client service](../clientService/readme.en.md) handles public key verification and harnesses. The [ingress service](../ingressService/readme.en.md) manages proxy previews. The [operation service](../operationService/readme.en.md) records actor, Run, coordinator and executor conversation IDs against the resource UID.

Open `/{namespace}/node` for a single list and detail pane. A node has at most one Client. Its details include enrollment, metrics, harnesses and ports. Removing the Client keeps the node and its category.

### The Server’s own node (target design)

Under [unified deployment](../agentuse/readme.en.md), **every Server sees itself in Nodes on startup**, even on first boot with no upstream or channels. The Node represents the environment running AgentUse. Server and Client describe its roles.

1. After the business database, instance identity and default namespace are ready, use the [Client serial rules](../clientService/readme.en.md). A native install represents a `machine`. A container represents that `container` even when it can access the host Docker engine. Persist its serial on a dedicated volume.
2. Atomically find or create the row in `default` by `(namespace, id = SN)`. Insert the closure self-edge on creation. Verify existing identity and binding before refreshing roles, version, heartbeat, metrics and capabilities. Preserve name, category, parentage and grants. Report conflicts and reject takeover. Restarts, enabling Client and adding Profiles never duplicate this row.
3. Local dispatch uses in-process calls with the same authorization, capacity limits and audit trail. It needs no pending registration, loopback connection or synthetic Client key. An upstream records this machine in its own namespace. Other local namespaces require explicit administrator enrollment and keep their own nodes and processes. Parent links cannot cross namespaces.
4. Check Harness, capacity and grants for task dispatch. Check Infra, engine access and grants for child containers. Ordinary node operations cannot delete, stop or reset the node hosting the current Server. Use instance lifecycle commands for restarts and upgrades.

Resolve the local node for each namespace before restoring [chat channels](../channelService/readme.en.md). Each channel remains a separate `process` child. Verify ownership before moving children and closure paths from legacy `server-*` placeholders. Never merge by display name alone.

### Server-managed channel processes (current implementation)

Creating the first [chat channel](../channelService/readme.en.md) registers a local Server host in that namespace. Each channel has a dedicated `process` child node. Namespace administrators control its lifecycle in Nodes, and change configuration or delete the channel in Settings. System nodes disallow Client enrollment, arbitrary commands, relocation and sharing.

The [supervisor](../../../server/internal/service/node/process.go) runs `agentuse-server channel run --id <UID>` according to the desired state. It reaps each old process before replacement, backs off after crashes, and restores active channels on Server startup. Children handle connection retries. The node reports PID, CPU, resident memory, start time and restart count. In-memory logs retain the last 100 lifecycle and connection state changes. Operation history persists separately.

### One host, two registrations

One Client reports to two Servers. The host selects both files with `profiles: [work, lab]` in `~/.agentuse/setting.yaml`. Each registration binds to a node within its own namespace.

| Local profile | Server / namespace | Client registration | Bound Node |
| --- | --- | --- | --- |
| `profiles/work.yaml` | `work.example.com / default` | `dev_a` | `worker-01` |
| `profiles/lab.yaml` | `lab.example.com / research` | `dev_b` | `runner-02` |

Both profiles can share a serial such as `machine-ab123` and use different node names. Each Server issues its own key. The wire field `deviceID` maps to `nodes.client_id` for dispatch. Renaming a profile leaves the serial unchanged.

Both connections share host execution capacity. Only enroll Servers trusted to execute tasks on this host. See [Client service](../clientService/readme.en.md) for paths, keys and registration.

### Start with one host

1. Upgrade Server and Client. Start Client with `AGENTUSE_NODE_RUNTIMES=docker`, `podman` or `docker,podman` under a user with engine access. Default is disabled. Only enable this on hosts that trust the Server and node administrators to run images. Prefer an isolated rootless engine.
2. Select **New node → Connect manually** on the Nodes page. Enroll a new machine directly. For an existing node, choose **Register client** in details. To reuse a pending registration, select it there or send `{"deviceID":"dev_…"}` to `POST /nodes/worker-01/connections`. Set `AGENTUSE_NODE_SN` to the node UID on the target and enroll.
3. To create a managed child, save the example in section 5 as `pr-17.yaml` and run `kubectl apply -n default -f pr-17.yaml`. Check `kubectl get nodes.agentuse.net -n default`. The panel supports history, start, stop and renewal. Container ports bind only to dynamic loopback ports on the host.
4. Managed workloads default to 120 minutes. `POST /nodes/pr-17/renew` with `{"ttlMinutes":30}` resets the deadline from acceptance. Zero is permanent. Agents require a finite lifetime. Expiry stops the workload and retains the spec. Server queues offline cleanup. Client timers work while the process stays alive. Reconnect after process exit to confirm cleanup.

Managed lifecycle actions deny execution tickets by default. Set `AGENTUSE_NODE_AGENT_ACTIONS=1` only if you trust running agents to create temporary workloads on their own linked execution device. Tickets can POST a managed child or start, stop, restart and renew a workload created by the executing conversation or its coordinator on that device. They cannot manage grants, profiles, device links or delete nodes.

### Provider access

Switch between **Connect manually** and **Use a provider** in the same New node dialog without losing input. Manual enrollment registers a Client. Administrators can import or provision through a cloud platform or [Server’s local Docker engine](../providerService/readme.en.md).

Use `provider=local`, `region=local` and a `providerRef` without a parent for one Server Docker container. Imports use `docker-<full container ID>`, matching Client reports. A managed node keeps its assigned ID across container replacements.

Register a [provider](../providerService/readme.en.md) in Settings → Workspace → Providers and click Refresh resources. In Nodes → New node → Use a provider → Import existing, select machines or containers from the saved snapshot. Import makes no cloud requests. Snapshots never expire. Refresh before reimporting to obtain current state. Removing an observed node leaves the cloud resource intact.

Import alone registers inventory. Optionally generate one Client installation command per newly imported node. Run the command on the matching resource. Scheduling requires successful enrollment. A provider with management enabled also offers **Create resource** for cloud containers. Provisioning may incur charges.

Cloud and local provider workloads use [infractl](../infractl/readme.en.md) on Server. The grant and adapter must both allow container provisioning. Starts and restarts apply a new runtime revision. Renewal changes Server expiry only. Parent-based Docker and Podman workloads keep their existing Client path. The unified design shares Infra across both paths and preserves multi-container and init container semantics.

### Registering a running service from a Run

Use native commands to launch the service on the execution host. Report it when it needs a preview or tracking. Skip one-off builds and tests. The UI has no local Docker creation form. Managed groups can still be declared through the API.

```sh
context node report --type process --pid "$PID"
# Docker / Podman
context node report --type container --provider docker --container-id "$CONTAINER_ID"
```

Choose one report command, then use the returned `node_id` with `context port open 7788 --node "$NODE_ID" --ttl 60`. The [report handler](../../../server/internal/service/node/reported.go) at `POST /apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}/nodes/report` resolves the parent from the current Run. Only the execution host owner may register. The same agent and conversation can repeat the report. The coordinator can list and close a direct child's previews.

| Type | Node ID | Client check |
| --- | --- | --- |
| `process` | `<parentSN>-pid-<PID>` | Use the listening PID under the Client account. Only the program name, working directory and start time are collected alongside the PID. |
| `container` | `<engine>-<full container ID>` | Enable the engine with `AGENTUSE_NODE_RUNTIMES`. Publish TCP to loopback and use the host port. |

The Client checks listener ownership at preview creation and on each new proxy connection. Start time guards against PID reuse and stays out of the ID. Every 15 seconds Server initiates a check of reported children through their parent's Client. Confirmed exit or a changed start time retires the node and its previews, preserving the operation history. An offline Client alone cannot trigger removal. A restarted service requires a fresh report after retirement. Reported nodes are observed, have no Client of their own and cannot receive tasks. Closing a preview leaves the service running.

### Implementation scope

The [Client](../../../client/internal/service/run/node_group.go) uses `registry.k8s.io/pause:3.10` for shared networking on Docker and Podman. It supports ordered init, sidecars, shared volumes, CPU and memory limits, probes at startup and engine restart policies. Requests are recorded only. Status projects the last operation and device heartbeat. Logs cover current local containers. Automatic identity merging, continuous health checks, resource reservations, previous and cloud logs, ingress integration and adoption below remain design goals. Existing device port previews retain their current routes.

## 1. From one ECS host to two routes

| Action | Result |
| --- | --- |
| Import ECS VM `worker-01` from Alibaba Cloud | Create one `machine` node. Cloud power state is available before Client installation |
| Enroll a Client on the VM | Link its verified Client registration to `worker-01`. The node count stays the same. Track power and connectivity separately |
| Start `pr-17` on the host | Add one Docker child node containing two apps, one regular init container and one long-running sidecar |
| Publish `pr-17/web` | Create two Ingresses, a 60-minute proxy preview and a 30-minute public listener on `18080`. Each expires independently. The node can run until its own 120-minute deadline |

[![Cloud inventory and Client registration resolve to one VM. Child nodes nest under their actual hosts. Ingress references a named node port.](./architecture.svg)](./architecture.svg)

The second branch illustrates nesting. The `build-vm` virtual machine on `worker-01` can host its own Podman node, `runner`.

### Service boundaries

| Service | Responsibility | Link |
| --- | --- | --- |
| nodeService | Identity, placement, specification, state and ports | `nodes.id` identifies the node. `parent_node_id` identifies its immediate host |
| clientService | Verify proofs and handle registration and heartbeats | nodeService records the verified binding on the node and enrollment consumes the pending row |
| [ingressService](../ingressService/readme.en.md) | Authorization, addresses and lifetimes for proxy, direct and cloud routes | `node_id + port_id` selects the target. Declared ports require explicit publication |

## 2. Storage and identity

| Table | Responsibility |
| --- | --- |
| [`v2_nodes`](../../../server/internal/database/models/nodes.go) | One row per `(namespace, id)`. The ID is the canonical serial. Names are unique within a namespace. |
| `v2_node_closure` | Namespaced ancestor paths including self at depth zero. |
| [`v2_node_pendings`](../../../server/internal/database/models/clients.go) | Temporary fingerprints, routing IDs, owner, namespace, name, category, optional target and expiry. |
| `v2_node_harnesses` | Availability, version and models per registration and harness. |
| [`v2_node_ports`](../../../server/internal/database/models/node_ports.go) | One TCP or UDP target per `(namespace, node_id, protocol, port)`. |
| [`v2_ingresses`](../../../server/internal/database/models/ingresses.go) | Routes, enablement, leases and conversation bindings. |
| [`v2_operations`](../../../server/internal/database/models/operations.go) | Actions and the responsible user, agent or system component. |

The [Go service queries](../../../server/internal/service/nodequery/queries.go) read these tables directly. The [client inventory](../clientService/readme.en.md) includes pending requests, while [port previews](../ingressService/readme.en.md) resolve each proxy route to its target. Neither query needs a SQL view.

`status.ports` is projected from declared targets. A local HTTP preview reuses a TCP target or creates a temporary one. Temporary targets stay private to the preview API. Removing the last route releases only temporary targets.

### Node field reference

`owner`, `category` and `created_by` record ownership, grouping and origin (`human` or `ai`). Operations record actors and conversations. `parent_node_id` references the direct host. `type` is `machine`, `container` or `process`. `provider` and `provider_id` describe placement.

`controllable` and `schedulable` are independent. `client_id` routes work and `client_public_key_hash` verifies the active key. `client_status`, `client_version` and `client_last_seen_at` track connectivity. `capabilities` holds the latest Client capability list. Hostname, network addresses and metrics hold the latest observations.

`spec` holds desired state, container definitions and lease policy. [`status`](../../../server/internal/database/models/node_status.go) holds revisions, cloud identity, pending operations and reports. `phase` tracks lifecycle and `expires_at` tracks resource expiry.

### One row per action

Node actions target `node` and its UID. Preview actions target `node_port` and the target port ID. Snapshots include the node serial, ingress ID, port number and source conversation. An open by C and close by P are separate rows, both associated with coordinator P. See [operation service](../operationService/readme.en.md).

## 3. Discovery and Client enrollment

| `type` | Example `provider` | One node represents |
| --- | --- | --- |
| `machine` | `manual`, `aliyun`, `aws`, `gcp`, `kvm` | A physical host or a virtual machine, including ECS, EC2 and Compute Engine |
| `container` | `local`, `docker`, `podman`, `aliyun`, `aws`, `gcp` | A local container group, ECI group, Fargate task or Cloud Run workload |
| `process` | `local` | An existing process on its parent, reported by a Run |

A Client need not detect virtualization. The provider determines how to manage a workload. Client groups can have multiple containers and init containers. Provider workloads currently have one application container per node.

Cloud serials derive from provider, account, scope and resource ID. Manual machines and managed containers receive serials at creation. Docker and Podman inject `AGENTUSE_NODE_SN`. See [Client enrollment](../clientService/readme.en.md) for local serial selection.

An existing serial cannot be claimed implicitly. Select an unbound target in advance. Enrollment checks namespace, owner, type, serial and deletion state. The transaction binds the verified key and consumes the pending record. A retry with the same key and serial recovers the committed registration.

### Determining execution readiness

`controllable` denotes lifecycle control through a driver. `schedulable` indicates an enrolled Client. Immediate execution also needs a live connection, an available and authorized harness and spare capacity. Pending connections cannot receive work.

A node returned by the API can look like this.

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
  uid: machine-ab123
spec:
  type: machine
  provider: local
  management: observed
status:
  sn: machine-ab123
  phase: Running
  controllable: false
  schedulable: true
  connections:
    - {deviceID: dev_example, pending: false, connected: true}
  capabilities:
    docker: true
    podman: true
  harnesses:
    - {deviceID: dev_example, name: codex, available: true}
```

## 4. Traversal and deletion

`parent_node_id` records the direct host. See operations for creation provenance and conversations.

```text
worker-01  (Aliyun ECS · Client)
├── pr-17  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

A laptop that provisions `worker-01` through a cloud API is its creator. If another process creates a container through the host Docker socket, the new container belongs under `worker-01`. Only an independent nested runtime adds a level. Host socket passthrough and privileged workloads are disabled by default. Nested virtualization requires separate configuration and authorization.

Hosts and children must share a workspace. Lock affected nodes and reject cycles. Check capacity and quota at each level and avoid double counting usage. Mark unreachable children unknown and suspend routes when a host shuts down.

### Listing descendants with one query

The primary key of `v2_node_closure` is `(namespace, ancestor_id, descendant_id)`. The example omits the shared namespace.

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| build-vm | build-vm | 0 |
| runner | runner | 0 |
| worker-01 | build-vm | 1 |
| build-vm | runner | 1 |
| worker-01 | runner | 2 |

`v2_tree_down` and `v2_tree_up` index descendant and ancestor queries.

```sql
SELECT n.id, n.name, n.phase, c.depth
FROM v2_node_closure c
JOIN v2_nodes n ON n.namespace = c.namespace AND n.id = c.descendant_id
WHERE c.ancestor_id = ? AND c.namespace = ? AND c.depth > 0
ORDER BY c.depth, c.descendant_id;
```

Use `nodes.parent_node_id` for immediate children. Replacing `c.depth > 0` with `c.depth = 2` above returns only `runner`.

### Path maintenance and ownership

- **Writes.** The proposed nodeService locks affected nodes and writes the parent pointer, self row and paths from all ancestors of the parent at depth plus one in one transaction. Reject moves under self or a descendant. Keep paths inside the moved subtree and replace paths crossing its boundary. Add the distance to the new parent, one edge and the distance within the subtree. Remove affected paths on deletion. Storage is the sum of one plus each node's ancestor count, quadratic for a chain.
- **Deletion.** `spec.management` governs control of the runtime. Each child's `spec.deletionPolicy` defaults to `restrict`, blocking host destruction while that child exists. Only an authorized managed child can opt into `cascade`. Preflight grants, shared dependencies and policies at each level. Revoke routes and release leaves first. Keep records and retries for unconfirmed work. Removing an observed node leaves the physical cloud resource intact.
- **Derived owners.** Read-only `metadata.ownerReferences` lists the immediate host for a `cascade` child, no owners for `restrict` or root nodes, and the target Node for an Ingress. Include `apiVersion`, `kind`, `name`, `uid` (`nodes.id`), `controller: false` and `blockOwnerDeletion: true`. Reject conflicting references on apply.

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

- `observed` covers discovered or enrolled resources. Cloud lifecycle access is read-only by default. Client execution remains subject to its own grants. Unlinking a workspace or revoking an enrollment leaves the machine intact. Adoption requires explicit verification of cloud rights, identity, impact and authorization. Ordinary apply cannot elevate management rights.
- `managed` covers provisioned or explicitly adopted resources. Drivers expose supported lifecycle operations. A proposed 120-minute default from start acceptance applies only to newly provisioned temporary containers or managed services. Existing hosts, imported VMs and enrollments have no automatic destruction deadline. AI-created temporary workloads need a policy-bounded lifetime. Stopping preserves the spec. Cloud machine destruction requires explicit authorization.

### Full example · pr-17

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

Use `kubectl get nodes.agentuse.net -n default` to select the API group explicitly. AgentUse Nodes are namespaced, while core Kubernetes Nodes have cluster scope. Support ordinary apply for managed specs without Watch. Cloud workloads use `providerRef` and `region` and a matching provider and type, with no fictitious parent. Moving to another target requires a new node.

### Docker and Podman container groups

**One group occupies one Node.** Creating `pr-17` adds one child under `worker-01`. The Containers tab shows init containers, native sidecars and apps with their images, states, restart counts and logs. In this example `prepare` writes the home page and `health` serves HTTP within the group. Every ten seconds `reporter` reads it over `localhost` and updates the volume mounted read-only by `web`. Both apps can start concurrently. The single ingress target `pr-17/web` serves `/` and `/status.txt`. To deploy a new group on an authorized Podman host with the same capabilities, change only `provider` to `podman`.

The host Client implements core Kubernetes [Pod lifecycle](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/), [init container](https://kubernetes.io/docs/concepts/workloads/pods/init-containers/) and [native sidecar](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/) semantics without a Kubernetes cluster. The object remains an `agentuse.net/v1` Node. AgentUse manages `parentRef`, authorization, deadlines and ingress.

| Field | Contract |
| --- | --- |
| `spec.containers[]` | At least one app. Use this array even for one container. Names are unique across both arrays. Each member declares its own `image`, `command`, `args`, `env`, `workingDir`, `resources`, `volumeMounts` and `securityContext`. Local groups reject top-level `image`, `resources` and `ports` |
| `spec.initContainers[]` | Start in order. Regular init containers must exit successfully and cannot declare probes, lifecycle hooks or ports. Only `restartPolicy: Always` marks a native sidecar. Sidecars support probes, ports and mounts |
| `spec.volumes[]` | Initially support `emptyDir`. Names must be unique and mounts must reference declared volumes. Support `readOnly` per mount. Preserve data across member restarts within the same revision. Clean up on group destruction. Root filesystems and PID namespaces are separate by default |
| `containers[].ports[]` and sidecar ports | Share one network namespace, IP and `localhost`. Project named ports into `v2_node_ports`. Names and `(protocol, containerPort)` pairs must each be unique within the group. Default to `TCP`. Different groups on the same host can reuse port numbers. Initially expose only HTTP over TCP through ingress. Leave undeclared listeners internal and reject member-level `hostPort` |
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

Separate provisioning, image pull, runtime and invocation privileges. Never pass management credentials to a workload.

`nodes.provider` identifies the driver. `spec.providerRef` names the authorization in the same namespace. `provider_id` pins its UID. Docker and Podman need no grant.

Check host opt-in, runtime version, architecture, registry access, size, port capabilities, networking and quotas before provisioning. Reject unavailable image sources or unsupported capabilities. No automatic cross-registry copying, target changes or public fallback. Disallow privileged containers, host networking, Docker or Podman socket mounts, arbitrary host directories and Client credentials.

## 6. Control and recovery

1. Authenticate the user or Run ticket. Check workspace, target authorization and quota. Commit the desired spec, resource version, pending operation with its actor snapshot together before making external calls. Return `Pending` and let the UI query status.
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

## 7. Node API

Use the [control plane](../cloudNativeControlPlane/readme.en.md) prefix `/apis/agentuse.net/v1/namespaces/{namespace}`.

| Action | Proposed API |
| --- | --- |
| Cloud discovery and import | `GET /providers` · `GET /providers/{name}/inventory` · `POST /providers/{name}/discover` · `POST /providers/{name}/import` |
| Manage nodes | `GET/POST /nodes`, `GET/PUT/PATCH/DELETE /nodes/{name}`. Deleting an observed node only unlinks it |
| Immediate children, components and connections | `GET /nodes?parentRef={name}`, `GET /nodes/{name}/components`, `GET/POST /nodes/{name}/connections` |
| Descendants, exact depth or depth limit | `GET /nodes?ancestorRef={name}` with optional `depth=2` or `maxDepth=3` (mutually exclusive positive integers). Excludes self |
| Ancestors | `GET /nodes/{name}/ancestors`, root to immediate host with inaccessible nodes filtered out |
| Reset a connection | `POST /nodes/{name}/connections/{connection}/reset` · `DELETE /nodes/{name}/connections/{connection}` |
| Status, history, logs, harnesses and ports | `GET /nodes/{name}/{status,events,logs,harnesses,ports}` |
| Members and individual logs | `GET /nodes/{name}/containers` and `GET /nodes/{name}/logs?container=web`. Require a name for multiple members. Current local logs are limited to 500 lines and 128 KiB |
| Managed lifecycle | `POST /nodes/{name}/{start,stop,restart,renew}`. Async actions return `202` with an operation ID and support `Idempotency-Key` |
| Sharing and ingress | `GET/PUT /nodes/{name}/access`, `GET /ingresses?nodeRef={name}` (planned) |

## 8. Migration and acceptance

Start with an empty database. Preview v2 tables are not upgraded in place. Verify namespace isolation, retries, expiration, reset, unauthorized binding and rollback.

On both Docker and Podman test failed init gating, sidecar startup and reverse shutdown, shared storage and loopback, port collisions within a group, port reuse across groups, single-member recovery, reconnect deduplication, per-member logs, group expiry cleanup and rejection of unsupported fields.

Test self rows, traversal, subtree moves and rollback, closure rebuilds, workspace filtering, restricted deletion and explicit cascading.

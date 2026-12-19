# nodeService · Node service

[简体中文](readme.md)

**A Node is a runtime environment managed as one unit in a workspace.** A host, a cloud VM or a group of containers sharing a network and lifecycle can each be one node. Capabilities, resources and permissions determine whether it can host other nodes.

The [node service](../../../server/internal/service/node/service.go) manages placement, access, device links and [asynchronous actions](../../../server/internal/service/node/lifecycle.go). The [client service](../clientService/readme.en.md) handles public key verification, harnesses and existing port previews. The [operation service](../operationService/readme.en.md) records actor, Run, coordinator and executor conversation IDs against the resource UID.

Open `/{namespace}/node` to browse nodes and save views. Select a node to inspect linked Clients. `/{namespace}/node/clients` manages registrations, credentials, harnesses and ports. The registration API uses `devices` and stores rows in `v2_clients`.

### One host, two registrations

One Client reports to two Servers. The host selects both files with `profiles: [work, lab]` in `~/.agentuse/setting.yaml`. Each registration binds to a node within its own namespace.

| Local profile | Server / namespace | Client registration | Bound Node |
| --- | --- | --- | --- |
| `profiles/work.yaml` | `work.example.com / default` | `dev_a` | `worker-01` |
| `profiles/lab.yaml` | `lab.example.com / research` | `dev_b` | `runner-02` |

Each Server manages its own registrations and nodes. Pass the matching `client-id` as `deviceID` when binding. The link lives in `v2_clients.node_id`. If cloud discovery already imported the host, bind that node directly. The local filename can change without affecting the binding. Switching to `profiles: [work]` and restarting disconnects lab while preserving its registration and node.

Both connections share host execution capacity. Only enroll Servers trusted to execute tasks on this host. See [Client service](../clientService/readme.en.md) for paths, keys and registration. The Server uses the separate `node.cloudProfiles` setting for cloud provider APIs.

### Start with one host

1. Upgrade Server and Client. Start Client with `AGENTUSE_NODE_RUNTIMES=docker`, `podman` or `docker,podman` under a user with engine access. Default is disabled. Only enable this on hosts that trust the Server and node administrators to run images. Prefer an isolated rootless engine.
2. In Nodes, create `worker-01` in observed mode. Link your enrolled Client. For cloud VMs sync first and link the imported record to avoid a duplicate. The API is `POST /nodes/worker-01/connections` with `{"deviceID":"dev_…"}` using the original enrollment ID.
3. Create a child and review its image and ports, or save the example in section 5 as `pr-17.yaml` and run `kubectl apply -n default -f pr-17.yaml`. Check `kubectl get nodes.agentuse.net -n default`. The panel supports history, start, stop and renewal. Container ports bind only to dynamic loopback ports on the host.
4. Managed workloads default to 120 minutes. `POST /nodes/pr-17/renew` with `{"ttlMinutes":30}` resets the deadline from acceptance. Zero is permanent. Agents require a finite lifetime. Expiry stops the workload and retains the spec. Server queues offline cleanup. Client timers work while the process stays alive. Reconnect after process exit to confirm cleanup.

Server denies execution tickets by default. Set `AGENTUSE_NODE_AGENT_ACTIONS=1` only if you trust running agents to create temporary workloads on their own linked execution device. Tickets can POST a managed child or start, stop, restart and renew a workload created by the executing conversation or its coordinator on that device. They cannot manage grants, profiles, device links or delete nodes.

### Cloud profiles

Set `AGENTUSE_NODE_CLOUD_DRIVER` on Server to the absolute path of [provider.py](../../../deploy/node/provider.py). Preserve executable permissions. Install Python 3 and the required `aliyun`, `aws` or `gcloud` CLI, and preconfigure the CLI identity for the Server user. `node.cloudProfiles` holds a JSON array and falls back to `AGENTUSE_NODE_CLOUD_PROFILES` when absent. Use a user ID for `owner` and replace the sample values.

```json
[{"name":"dev","namespace":"default","owner":"user-id","provider":"aws","account":"123456789012","region":"us-east-1","credentialRef":"dev-profile","options":{"cluster":"dev","subnet":"subnet-xxx","securityGroup":"sg-xxx","executionRole":"arn:aws:iam::123456789012:role/ecsTaskExecutionRole"}}]
```

`POST /cloudprofiles/dev/sync` imports VMs by account, scope and external ID. Missing rows are retained. For managed cloud workloads use `cloudProfileRef` and omit `parentRef`. All three cloud providers use `type: container`. Alibaba requires `options.vSwitch` and `securityGroup`. For GCP use the project ID as account, the gcloud account as credential reference, `options.serviceAccount` and one TCP port. Cloud workloads support one application with a name, image and ports. Deployments can incur costs. Keep profiles stable until cleanup is confirmed.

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
| [clientService](../clientService/readme.en.md) | Client enrollment, keys, heartbeats and harnesses | `v2_clients.node_id` is nullable. A node may have multiple independent registrations. Reset affects one registration |
| [ingressService](../ingressService/readme.en.md) | Authorization, addresses and lifetimes for proxy, direct and cloud routes | `node_id + port_id` selects the target. Declared ports require explicit publication |

## 2. Four tables and their responsibilities

| Table | Responsibility |
| --- | --- |
| [`nodes`](../../../server/internal/database/models/nodes.go) | Workspace, name, owner, parent, provider, external identity, specification, runtime, components, containers and ports |
| [`node_closure`](../../../server/internal/database/models/nodes.go) | Ancestor, descendant and relative depth for subtree and reverse traversal |
| [`ingresses`](../../../server/internal/database/models/ingresses.go) | One row per route, pinned to node and port IDs, including current listener, lease and expiry |
| [`operations`](../operationService/readme.en.md) | The operation service records action, actor, conversations and outcome by resource type and UID |

Indexes support subtree queries, expiry scans and tracing operations by conversation. Components, containers and ports are JSON fields read and written with the node. The existing device, settings, permission, file and metrics services remain shared.

### Node field reference

| Fields | Purpose |
| --- | --- |
| `namespace`, `name`, `owner` | One namespace per node, unique names within it. `nodes.id` is the immutable `metadata.uid` |
| `type`, `provider`, `cloud_profile_ref` | Resource kind, driver and optional settings reference. Omit the profile for local Docker and Podman |
| `external_identity`, `identity_hash` | One verified primary identity, deduplicated per workspace. Keep the hash NULL until verification |
| `spec`, `generation` | Desired configuration and version, including images, init containers, apps and volumes |
| [`status`](../../../server/internal/database/models/node_status.go) | JSON stores the runtime revision, execution host ID, pending operation, retry time and runtime report. A new start or group restart increments `status.runtimeRevision`. Renewals, retries and stops reuse it |
| `ttl_minutes`, `expires_at` | Managed containers default to 120 minutes. Server calculates the deadline in Unix seconds when it queues a start or renewal. It uses the indexed deadline to find nodes to stop. An unlimited or inactive lease has a null deadline |
| `components`, `containers` | Server and Client installations, and current and previous container states respectively. Archive logs through the [file service](../fileService/readme.en.md) |
| [`ports`](../../../server/internal/database/models/node_ports.go) | Named ports derived from the spec with stable IDs and readiness. Lock or check the node version, validate IDs, names and protocol/port pairs together and reject removal of referenced ports |

For example, starting a group at 10:00 with a 120-minute lease gives revision 1 a deadline of 12:00. Renewing for 120 minutes at 11:00 moves the deadline to 13:00 and keeps revision 1. Restarting the group advances it to revision 2. The Client rejects late commands from revision 1. For Docker and Podman, the Client also schedules local cleanup at the same deadline.

Both v2 migration `0003_node_status` and v1 import merge the previous Node columns `runtime` and `runtime_revision` into `status`. The API still returns `status.runtimeRevision`. Ingress keeps its separate target revision snapshot.

Use `nodes.id` for `resource_metadata`. [Resource permissions](../permissionService/readme.en.md) distinguish viewing, execution, child creation, lifecycle and publication. Send each sample once across connections to the [metrics service](../metricService/readme.en.md).

### One row per action

Node actions target `node` and its UID. Ingress actions target `ingress` and its UID with node, port and revision in the request snapshot. An open by C and close by P are separate rows, both associated with coordinator P. See [operation service](../operationService/readme.en.md).

## 3. Discovery and Client enrollment

| `type` | Example `provider` | One node represents |
| --- | --- | --- |
| `machine` | `manual`, `aliyun`, `aws`, `gcp`, `kvm` | A physical host or a virtual machine, including ECS, EC2 and Compute Engine |
| `container` | `docker`, `podman`, `aliyun`, `aws`, `gcp` | A local container group, ECI group, Fargate task or Cloud Run workload |

`type` accepts only these two values. A Client need not detect virtualization. The provider determines how to manage a workload. Local groups can have multiple containers and init containers. Cloud workloads currently have one application container per node.

The device owner can check the [device serial number](../clientService/readme.en.md) when linking a Client. A linked node reports the latest valid serial in `status.sn` to its managers. A container serial (`container:<device UID>`) identifies one registration, independent of its host and node. A machine serial can be missing or shared by several VMs. It never authorizes a connection or triggers an automatic merge. Cloud discovery can run before a Client is installed, so its identity hash excludes the serial.

Resolve verified external identity within the workspace. Cloud APIs report power, region and shape. The Client reports local metrics, components and execution capabilities. Timestamp sources separately. A sync failure marks observations stale.

| Scenario | Resolution |
| --- | --- |
| Cloud first | Generate a one-time enrollment command from the VM detail. Verify credentials and target before linking |
| Client first | Register locally. Add external identity after cloud verification or administrator confirmation. SN, fingerprint and hostname are hints only |
| Concurrent cloud imports | Look up and reuse the node by `(namespace, identity_hash)` in the transaction. A unique constraint prevents duplicate inserts |
| Two existing nodes claim the same identity | Suspend adoption, require review and reassign links. Preserve old UIDs in history. Recheck routes and grants |
| Same host in multiple workspaces | Keep Nodes and Client registrations separate per namespace. The local Client allocates physical capacity across them |

Assign an immutable UID within a Server. Use provider, account or project, scope (region or zone), resource kind and canonical external ID as the unique cloud key. Multiple profiles observing that key share a UID. Local identities include the host UID, runtime identity and external resource ID. Discover Podman groups by Pod ID and managed Docker groups by verified node UID, revision and sandbox ID. A member ID identifies one container attempt. Import standalone containers without group evidence as single-member nodes. Exclude addresses, ports, image names and reusable names.

### Determining execution readiness

`nodes.components` records each installation of AgentUse Server or Client and the process state. A node can have several installations of either kind. Ordinary processes share their node. Components in a group belong to its node and carry a `containerName` to identify the member. The host records the hosting relationship.

`status.components` reports installation, process state, version, source and observation time separately for Server and Client. Installation and process state use `True / False / Unknown`. Only trusted local probes or verified component reports establish presence or absence. Cloud inventory alone, stale observations and insufficient privileges yield unknown. `connected` belongs to a connection and can vary by workspace.

```yaml
apiVersion: agentuse.net/v1
kind: Node
metadata:
  namespace: default
  name: worker-01
spec:
  type: machine
  provider: aliyun
  management: observed
status:
  phase: Running
  components:
    - {id: server-1, kind: server, installed: "True", running: "True", version: v0.4.1, source: localProbe, observedAt: "2026-12-16T10:00:00Z"}
    - {id: client-1, kind: client, installed: "True", running: "True", version: v0.4.1, source: heartbeat, observedAt: "2026-12-16T10:00:00Z"}
  connections:
    - {deviceID: dev-example, connected: true}
  capabilities:
    docker: true
    podman: true
    kvm: true
    harnesses: [codex, claudecode]
```

This is an example query response. The Server supplies `status`. Apply cannot assert capabilities. Node details show the hosting tree, provenance, components, connections, harnesses, metrics, ports and ingress. Managers and executors select **Node + Harness**. Resolve an authorized connection in the current workspace and verify installation, grants and capacity before dispatch. Choose by installation ID for duplicate names. Pin the node UID, connection ID and installation ID to the Run. Workload availability, Client connectivity, harness availability and ingress reachability are independent.

## 4. Traversal and deletion

`parent_node_id` records one actual host at most. `created_by_node_id`, `created_by_run_id`, `conversation_id` and `parent_conversation_id` record creation provenance separately. Cloud resources without an observable host can be roots. Leave unknown provenance empty.

```text
worker-01  (Aliyun ECS · Client)
├── pr-17  (Docker)
└── build-vm  (KVM · Client)
    └── runner  (Podman)
```

A laptop that provisions `worker-01` through a cloud API is its creator. If another process creates a container through the host Docker socket, the new container belongs under `worker-01`. Only an independent nested runtime adds a level. Host socket passthrough and privileged workloads are disabled by default. Nested virtualization requires separate configuration and authorization.

Hosts and children must share a workspace. Lock affected nodes and reject cycles. Check capacity and quota at each level and avoid double counting usage. Mark unreachable children unknown and suspend routes when a host shuts down.

### Listing descendants with one query

`nodes.parent_node_id` is authoritative for placement. The rebuildable `node_closure` table stores one path per `(ancestor_id, descendant_id)` primary key. Depth is zero for self, one for a direct child and two for a grandchild. There is no fixed maximum depth. The branch `worker-01 → build-vm → runner` produces six rows.

| ancestor_id | descendant_id | depth |
| --- | --- | --- |
| worker-01 | worker-01 | 0 |
| build-vm | build-vm | 0 |
| runner | runner | 0 |
| worker-01 | build-vm | 1 |
| build-vm | runner | 1 |
| worker-01 | runner | 2 |

Names stand in for internal IDs. `node_closure_down` indexes ancestor, depth and descendant. `node_closure_up` indexes descendant, depth and ancestor. Resolve an authorized starting point in the workspace and fetch descendants in one query. Apply the caller's read permissions before pagination. Paths confer no rights.

```sql
SELECT n.id, n.name, n.phase, c.depth
FROM node_closure c
JOIN nodes n ON n.id = c.descendant_id
WHERE c.ancestor_id = ? AND n.namespace = ? AND c.depth > 0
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

Use `kubectl get nodes.agentuse.net -n default` to select the API group explicitly. AgentUse Nodes are namespaced, while core Kubernetes Nodes have cluster scope. Support ordinary apply for managed specs without Watch. Cloud workloads use `cloudProfileRef` and a matching provider and type, with no fictitious parent. Moving to another target requires a new node.

### Docker and Podman container groups

**One group occupies one Node.** Creating `pr-17` adds one child under `worker-01`. The Containers tab shows init containers, native sidecars and apps with their images, states, restart counts and logs. In this example `prepare` writes the home page and `health` serves HTTP within the group. Every ten seconds `reporter` reads it over `localhost` and updates the volume mounted read-only by `web`. Both apps can start concurrently. The single ingress target `pr-17/web` serves `/` and `/status.txt`. To deploy a new group on an authorized Podman host with the same capabilities, change only `provider` to `podman`.

The host Client implements core Kubernetes [Pod lifecycle](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/), [init container](https://kubernetes.io/docs/concepts/workloads/pods/init-containers/) and [native sidecar](https://kubernetes.io/docs/concepts/workloads/pods/sidecar-containers/) semantics without a Kubernetes cluster. The object remains an `agentuse.net/v1` Node. AgentUse manages `parentRef`, authorization, deadlines and ingress.

| Field | Contract |
| --- | --- |
| `spec.containers[]` | At least one app. Use this array even for one container. Names are unique across both arrays. Each member declares its own `image`, `command`, `args`, `env`, `workingDir`, `resources`, `volumeMounts` and `securityContext`. Local groups reject top-level `image`, `resources` and `ports` |
| `spec.initContainers[]` | Start in order. Regular init containers must exit successfully and cannot declare probes, lifecycle hooks or ports. Only `restartPolicy: Always` marks a native sidecar. Sidecars support probes, ports and mounts |
| `spec.volumes[]` | Initially support `emptyDir`. Names must be unique and mounts must reference declared volumes. Support `readOnly` per mount. Preserve data across member restarts within the same revision. Clean up on group destruction. Root filesystems and PID namespaces are separate by default |
| `containers[].ports[]` and sidecar ports | Share one network namespace, IP and `localhost`. Project named ports into `nodes.ports`. Names and `(protocol, containerPort)` pairs must each be unique within the group. Default to `TCP`. Different groups on the same host can reuse port numbers. Initially expose only HTTP over TCP through ingress. Leave undeclared listeners internal and reject member-level `hostPort` |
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

`nodes.provider` identifies the driver. Cloud nodes can reference a `node.cloudProfiles` entry in `settingService` via `spec.cloudProfileRef`. Store only `cloud_profile_ref` on the node. Local Docker and Podman require no profile.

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
| Cloud discovery | `GET /cloudprofiles`, `POST /cloudprofiles/{name}/sync` |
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

V2 preserves nodes, hierarchy and ingress in separate tables. First bring v1 to `0013_operations`. [Migration guide](../../server/database.md#结构版本)

Verify node identity before linking existing enrollments. Keep the original harness records. Preserve historical device IDs, credential generations, conversations, Runs and agent versions. Reconcile duplicates after verification. Historical execution records keep their original identities with mappings to current nodes. Enrollment grants no implicit Docker, Podman or cloud management rights. Reauthorize old ports under the [ingress migration plan](../ingressService/readme.en.md).

Test both discovery orders and concurrency, VMs sharing an SN, workspace isolation, independent resets, concurrent Server and Client, nesting and cycle prevention, host outages, cloud cleanup failure and stale route invalidation after name reuse.

On both Docker and Podman test failed init gating, sidecar startup and reverse shutdown, shared storage and loopback, port collisions within a group, port reuse across groups, single-member recovery, reconnect deduplication, per-member logs, group expiry cleanup and rejection of unsupported fields.

Test self rows, traversal, subtree moves and rollback, closure rebuilds, workspace filtering, restricted deletion and explicit cascading.

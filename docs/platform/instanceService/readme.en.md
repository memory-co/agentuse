# instanceService · Instance service

[简体中文](readme.md)

> **Proposal.** The Instance resource, commands, APIs and tables below are planned. For current behavior see the [device service](../deviceService/readme.en.md) and [device port proxy](../agentuse-proxy/readme.en.md).

**Choose a Docker image and a target to create an independently managed instance.** The target can be Docker on a registered device, Alibaba Cloud, AWS or GCP. Every preview port belongs to exactly one instance. The device detail page links to its instances and no longer accepts standalone host ports.

Two branches on device A can both listen on container port `8080`. Users see `pr-17/web` and `pr-18/web` with separate links, grants and expiration times. Stopping `pr-17` leaves `pr-18` connected. Neither the user nor the agent needs to allocate a host port.

[![The Server directs a workload to a device or cloud provider and routes authorized previews by instance port.](./architecture.svg)](./architecture.svg)

## 1. Resource boundaries

| Object | Responsibility | Lifetime |
| --- | --- | --- |
| `target` | A device or an authorized cloud profile | One target can host many instances |
| `Instance` | Workspace, owner, image, arguments, limits, target and desired state | One logical workload with one application container in the first release |
| `InstanceRuntime` | An actual container, task or cloud service and its external IDs | Each replacement gets a new revision. Retain the previous record until cleanup is confirmed |
| `InstancePort` | Name, container port, protocol, grants and preview expiry | Zero or more per instance, subject to target capabilities |

A [Run](../runService/readme.en.md) can create, inspect or operate an instance. Users can continue previewing it after the Run ends. Instance quotas and expiry are independent of Run concurrency slots. Cloud instances require no Device registration.

## 2. Launching an instance

Under **Instances → New**, select a target, image, CPU, memory, lifetime and optional HTTP ports. Starting from a device preselects that device. The detail page shows image pull, startup, readiness or failure. Its Ports section supports opening, visiting, renewing, closing, sharing and auditing previews.

The UI and kubectl share the [namespaced API](../cloudNativeControlPlane/readme.en.md). This example declares an nginx instance with one entry named `web`.

```yaml
apiVersion: agentuse.net/v1
kind: Instance
metadata:
  namespace: default
  name: pr-17
spec:
  target:
    deviceRef: dev-0123456789abcdef
  image: docker.io/library/nginx:1.27-alpine
  resources:
    cpuMilli: 500
    memoryMiB: 1024
  desiredState: Running
  ttlMinutes: 120
  ports:
    - name: web
      containerPort: 80
      protocol: HTTP
```

For cloud deployment, replace the entire `target` at creation with `{cloudProfileRef: team-fargate}` and select a supported image and resource size. Specify exactly one target. Moving to another target requires a new instance so that grants, data and billing stay within the chosen account.

**A declaration describes where the application listens.** Once ready, click **Open preview** or send `{"ttlMinutes":60}` to `POST /instances/pr-17/ports/web/open`. The response contains a port ID, preview entry and expiration time. Applying identical YAML again does not create another workload, renew a lease or reopen a closed preview.

## 3. Image and target selection

Accept OCI references with a tag or `@sha256:…`. Resolve and validate the image for the target platform and record the requested reference, platform and actual digest. The Client uses Docker Engine on a device. Managed cloud services pull through their configured identity. Image layers never pass through the Server. Pin mutable tags on first deployment and reuse the digest on retries and restarts. Resolve a new digest only on explicit refresh or image change.

| Target | Launch and stop | Preview upstream and constraints |
| --- | --- | --- |
| Device / Docker | The Client creates a labeled container through local Docker Engine and removes it on stop | Docker allocates an ephemeral `127.0.0.1` host port per declaration. The Client inspects actual mappings. Multiple ports supported |
| Alibaba Cloud ECI | Create one elastic container group and delete it on stop. Wait for release | Reach the private group IP over a connected VPC. Multiple declared ports, no public IP |
| AWS ECS Fargate | Register a managed task definition and start one standalone task. Stop the task and retire unused managed definition revisions | Use the task ENI private IP under `awsvpc`. Restrict security group ingress to the preview gateway. Multiple ports supported |
| GCP Cloud Run Service | Create an IAM-protected service with scaling limits. Delete on stop and recreate from the stored spec on restart | One HTTP ingress port. Listen on `0.0.0.0:$PORT`. Call the service HTTPS URL with a dedicated identity. Scaling to zero still counts as available |

Cloud Run may replace the underlying container. Choose another target for multiple HTTP ports or a continuously running process. The initial design supports stateless workloads. Replacements discard the writable layer. Only targets that support background tasks accept zero ports.

The [settings service](../settingService/readme.en.md) manages profiles scoped to a workspace, provider, account or project, region, network, registry policy, credential references, quotas and authorized users. Configure a vSwitch and security group for ECI, a cluster, subnets, security groups and task execution role for AWS, and project, region, ingress and invocation identity for GCP. Prefer short-lived identities. Separate provisioning, image pull, application runtime and invocation privileges. Store references only in specs, YAML, events and logs. Never pass management credentials to the workload.

Check device opt-in, runtime version, architecture, registry access, size, port capabilities, networking and quotas before provisioning. Reject unavailable image sources or unsupported capabilities. No automatic cross-registry copying, target changes or public fallback. Disallow privileged containers, host networking, Docker socket mounts, arbitrary host directories and device credentials.

## 4. Control and recovery

1. Authenticate the user or Run ticket. Check workspace, target authorization and quota. Commit the desired spec, resource version, pending operation and audit entry together before making external calls. Return `Pending` and let the UI query status.
2. A worker leases the instance. Cloud operations use provider APIs. Device operations use `/api/client/ws` with operation ID, instance UID, runtime revision and spec digest. The Client reports phases and actual bindings on changes and reconnects. No additional polling connection is required.
3. Adapters report capabilities, ensure presence, inspect state and ensure release. Generate external identities from workspace, instance UID and revision. Use provider idempotency tokens and recover by external ID, deterministic name or labels. Inspect an uncertain creation result before retrying.
4. `status` exposes `phase`, `observedGeneration`, `runtimeRevision`, `resolvedImage`, `conditions` and per-port status. Distinguish startup, application readiness and preview reachability. Device disconnects and cloud timeouts move status to `Unknown` and suspend forwarding. Reconcile persisted intent with actual resources on reconnect and Server restart. Reject stale reports.
5. Changes to image, arguments, limits or declared ports trigger replacement. Revoke previews, drain old streams and release the previous runtime before starting the next one. Brief downtime is expected. Display metadata, grants and preview lifetime changes leave the container running. Record unexpected exits and require explicit restart to prevent runaway costs.

| Action | Preview effect | Resource effect |
| --- | --- | --- |
| Close or expire a port | Revoke its tickets, sessions and streams | Instance keeps running and may incur charges |
| Stop or expire the instance | Close all ports | Set desired state to `Stopped`, release resources and keep spec and history |
| Start again | Explicitly reopen previews | New runtime revision and authorized lifetime |
| Delete | Deny all traffic immediately | Keep `Deleting` until release is confirmed. Retain audit history |

Proposed default instance lifetime is **120 minutes** from acceptance of a start. Cleanup deadlines also cover failed starts. Previews retain the **60 minute** default from opening and end at the earlier deadline. Only authorized humans may specify `0` for an unlimited lifetime. An unlimited preview still ends with its instance. Reconnects, reads, duplicate requests and Server restarts never renew a lease. AI creation and renewal require bounded lifetimes within profile limits.

Failed cleanup retains external IDs, cleanup responsibility and quota accounting. Retry with backoff and alert operators. Resolve affected instances before device reset or deletion. Emergency revocation terminates connections immediately and flags offline containers for verification. The Client enforces local deadlines too. Lost cloud credentials or connectivity can leave resources billable. Report stopped only after confirmed release.

## 5. Preview routing

**The business key is `(workspace_id, instance_id, name)`.** Each `(protocol, container_port)` is unique within an instance. Host ports, private IPs and service URLs belong to runtime records and confer no access. Recreating a port with the same name issues a new ID. Each opening issues a new preview ID so prior links and tickets cannot reach a new target.

| Instance | Declaration | Runtime endpoint example | Browser entry example |
| --- | --- | --- | --- |
| `pr-17` | `web → 8080` | Device A `127.0.0.1:49152` | `/proxy/p17/` |
| `pr-18` | `web → 8080` | Device A `127.0.0.1:49153` | `/proxy/p18/` |
| `report` | `web → 8080` | Fargate task `10.0.3.8:8080` | `/proxy/p19/` |

- **Device.** Reuse the [proxy](../agentuse-proxy/readme.en.md) tunnel over `/data`, independent TLS and yamux. Each device shares one managed tunnel. Route by port ID and runtime revision in place of `port-<host port>`. Hot reload the allowlist from inspected bindings and verify ownership before dialing. Revoke on container exit, expiry, closure or loss of authorization. Reject older Clients lacking instance support.
- **Cloud.** The preview gateway verifies provider-returned endpoints. ECI and Fargate require private routing from the Server. Cloud Run requires permitted ingress and an audience-bound identity token. Deny anonymous access. Allow application ingress only through the gateway. Fail closed if the private route is unavailable.
- **Browser.** Keep `/proxy/<preview_id>/` by default or a dedicated preview domain. Reuse one-use tickets, short-lived cookies, origin validation and ongoing access checks. Support HTTP with WebSocket upgrades where the provider and preview mode permit. Reject caller-supplied upstream addresses. Strip platform credentials, send invocation credentials only to the verified service and isolate connection pools by port ID, runtime revision and preview ID.

## 6. Identity, access and audit

Use [resource permissions](../permissionService/readme.en.md) to check target use, instance management and per-port preview access separately. Harness access does not authorize Docker. Viewing an instance does not grant application access.

| Object | viewer | user | editor |
| --- | --- | --- | --- |
| Instance | Redacted spec and status | Permitted runtime logs | Change spec, start, stop and manage ports. Recheck target grants and quota on launch |
| Instance port | Port status | Visit the application, including permitted writes | Open, close and renew |

Instances and ports start private. Owners and workspace administrators control sharing and deletion. Sharing one preview grants no access to other ports, environment variables, logs or cloud profiles. Device registrants grant Docker use. Administrators grant profile access. AI may use only explicitly delegated targets and budgets.

Follow [parent and child conversation](../conversationService/readme.en.md) rules. A proposed command is `context instance port open pr-17 web --ttl-minutes 30`. Require an instance and declared port. Resolve user, agent, executing device, target conversation and parent from the Run ticket. Coordinators can list and close previews opened by direct children they delegated. This conveys no right to change images, renew or delete instances. Keep the target child C and parent P alongside the acting conversation P and actual Run.

Audit `user`, `ai` and `system` separately. Record creation, start, replacement, stop, expiry, deletion, access changes, port opening, preview issuance, renewal and closure. Correlate acceptance and external outcomes by operation ID. Omit secrets, tickets, cookies and request bodies.

## 7. Storage and API

| Proposed table | Fields and constraints |
| --- | --- |
| `instances` | UID, workspace, active unique name within workspace, owner, target reference, image and digest, desired spec, generation, status, expiry and originating Run and conversation |
| `instance_runtimes` | Instance UID and unique revision, driver, profile version, external IDs, actual mappings, state, last observation and release time |
| `instance_ports` | Port ID, required instance UID, matching workspace, name, container port, protocol, enabled flag, preview ID, lifetime, expiry and creation context |
| `instance_operations` | Operation ID, instance UID, generation, idempotency key, state, lease deadline, next retry and error summary for recovery |
| `instance_events` | Immutable instance and optional port snapshots, operation ID, action, actor type, user, agent, Run, execution device, target, acting and target conversations with parent, result and time |

Use `resource_metadata` for names, labels and concurrency versions. Reuse resource grants. Send CPU, memory, startup duration and preview connections to the [metrics service](../metricService/readme.en.md) by workspace, provider and instance UID. Archive logs through the [file service](../fileService/readme.en.md).

All routes below use `/apis/agentuse.net/v1/namespaces/{namespace}`. `{name}` identifies the instance and `{port}` identifies a named port within it. Support ordinary kubectl apply without Watch.

| Action | Proposed API |
| --- | --- |
| Authorized targets and capabilities | `GET /instancetargets` |
| List, create, read, replace, patch and delete | `GET /instances`, `POST /instances`, `GET/PUT/PATCH/DELETE /instances/{name}` |
| Status, audit and logs | `GET /instances/{name}/status`, `GET /instances/{name}/events`, `GET /instances/{name}/logs` |
| Lifecycle | `POST /instances/{name}/{start,stop,restart,renew}` |
| Inspect ports | `GET /instances/{name}/ports`. Modify declarations through `spec.ports` |
| Preview actions | `POST /instances/{name}/ports/{port}/{open,renew,close,preview}` |
| Access | `GET/PUT /instances/{name}/access`, `GET/PUT /instances/{name}/ports/{port}/access` |

Start and stop update `desiredState`. Repeated starts never extend an active lifetime. Asynchronous actions return `202` and an operation ID and support `Idempotency-Key`. Return `409` for naming or version conflicts, `422` for unsupported target capabilities and `403` for access denial. UI and Run clients use the same validation.

## 8. Retiring standalone ports

Existing [device ports](../../../server/internal/database/models/device_ports.go) identify a device and host port only. Inferring container ownership from a number could expose an unrelated application.

1. Inventory affected devices, owners, ports and expiry times. Owners create instances and verify replacements. Existing host processes remain unmanaged and running.
2. Freeze legacy writes and revoke old previews, tickets, streams and registrations. Keep `device_port_events` read-only. Issue new links and grants explicitly.
3. Retire `/devices/{id}/ports`, `/deviceports` and unscoped `context port open`. Conversation lists aggregate only authorized instance ports. Require an instance for management. Manual `--forward` cannot register independent previews on the Server.
4. Deliver device Docker and preview routing first, followed by ECI, Fargate and Cloud Run. Enable profiles by capability. Test same-device port reuse, independent expiry, delegation audit, device outages, Server restarts, ambiguous creation and failed cleanup. Verify one runtime per request and that old links can never reach replacement containers.

# instanceService · Instance service

[简体中文](readme.md)

> **Proposal.** See the [device service](../deviceService/readme.en.md) and [device proxy](../agentuse-proxy/readme.en.md) for current behavior.

**The instance service runs a Docker image on a selected target and declares the ports the application listens on.** The independent [ingress service](../ingressService/readme.en.md) lets users choose how, where, to whom and for how long to offer access. One port may have zero or more Ingress resources.

[![The instance service runs an application on a device or cloud target. The ingress service attaches user-selected routes to named ports.](./architecture.svg)](./architecture.svg)

## 1. Resource boundaries

| Object | Owner | Responsibility |
| --- | --- | --- |
| `target` | Device or cloud profile referenced by the instance service | Defines capabilities, region, limits and use grants. Can host many instances |
| `Instance` | Instance service | Workspace, owner, image, arguments, limits, target and desired state. One application container initially |
| `InstanceRuntime` | Instance service | One provisioned container, task or service and its internal endpoints. Replacement creates a new revision |
| `InstancePort` | Individual instance | Unique name, container port and protocol declared in the instance spec |
| `Ingress` | Ingress service | References one named port in the same workspace. Owns route type, published address, grants, expiry and audit |

For example, `pr-17/web` and `pr-18/web` can both listen on container port `80` on the same device. Docker assigns internal endpoints `127.0.0.1:49152` and `127.0.0.1:49153`. A user can attach a proxy preview and public device port `18080` to the former and keep the latter unexposed. Reusing a container port is safe. Reserving the same host listener twice is a conflict.

A [Run](../runService/readme.en.md) can create and operate an instance. The instance survives the Run until its own deadline without occupying a Run slot. Cloud instances require no Device registration.

## 2. Launching an instance

Under **Instances → New**, select a target, image, resources, lifetime and optional ports. Starting from device details preselects that device. Instance details show runtime status, declared ports and associated routes. **Add ingress** preselects the instance and port. The user chooses how to publish it.

The UI and kubectl share the [namespaced API](../cloudNativeControlPlane/readme.en.md). This nginx example declares one HTTP port named `web`.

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

Applying this manifest creates only the instance. Once `web` is ready, reference it in the [ingress example](../ingressService/readme.en.md). Identical applies never replace or renew the workload or provision ingress. Adding, modifying or deleting ingress leaves `spec.ports` and the container unchanged.

## 3. Image and target selection

Accept OCI references with a tag or `@sha256:…`. Resolve and validate the image for the target platform and record the requested reference, platform and actual digest. The Client uses Docker Engine on a device. Managed cloud services pull through their configured identity. Image layers never pass through the Server. Pin mutable tags on first deployment and reuse the digest on retries and restarts. Resolve a new digest only on explicit refresh or image change.

| Target | Launch and stop | Internal endpoints and limits |
| --- | --- | --- |
| Device / Docker | The Client creates a labeled container through local Docker Engine and removes it on stop | Docker allocates an ephemeral `127.0.0.1` host port per declaration. The Client inspects actual mappings. Multiple ports supported |
| Alibaba Cloud ECI | Create one elastic container group and delete it on stop. Wait for release | Record the private group IP. Multiple declared ports, no public IP |
| AWS ECS Fargate | Register a managed task definition and start one standalone task. Stop the task and retire unused managed definition revisions | Use the task ENI private IP under `awsvpc`. Deny external ingress by default. Multiple ports supported |
| GCP Cloud Run Service | Create an IAM-protected service with scaling limits. Delete on stop and recreate from the stored spec on restart | One HTTP ingress port. Listen on `0.0.0.0:$PORT`. Record the service URL and deny anonymous invocation by default. Scaling to zero still counts as available |

Cloud Run may replace the underlying container. Choose another target for multiple HTTP ports or a continuously running process. The initial design supports stateless workloads. Replacements discard the writable layer. Only targets that support background tasks accept zero ports.

The [settings service](../settingService/readme.en.md) manages profiles scoped to a workspace, provider, account or project, region, network, registry policy, credential references, quotas and authorized users. Configure a vSwitch and security group for ECI, a cluster, subnets, security groups and task execution role for AWS, and project, region, ingress and invocation identity for GCP. Prefer short-lived identities. Separate provisioning, image pull, application runtime and invocation privileges. Store references only in specs, YAML, events and logs. Never pass management credentials to the workload.

Check device opt-in, runtime version, architecture, registry access, size, port capabilities, networking and quotas before provisioning. Reject unavailable image sources or unsupported capabilities. No automatic cross-registry copying, target changes or public fallback. Disallow privileged containers, host networking, Docker socket mounts, arbitrary host directories and device credentials.

## 4. Control and recovery

1. Authenticate the user or Run ticket. Check workspace, target authorization and quota. Commit the desired spec, resource version, pending operation and audit entry together before making external calls. Return `Pending` and let the UI query status.
2. A worker leases the instance. Cloud operations use provider APIs. Device operations use `/api/client/ws` with operation ID, instance UID, runtime revision and spec digest. The Client reports phases and actual bindings on changes and reconnects. No additional polling connection is required.
3. Adapters report capabilities, ensure presence, inspect state and ensure release. Generate external identities from workspace, instance UID and revision. Use provider idempotency tokens and recover by external ID, deterministic name or labels. Inspect an uncertain creation result before retrying.
4. Report `phase`, `observedGeneration`, `runtimeRevision`, `resolvedImage`, `conditions` and port readiness in `status`. Runtime state, application readiness and external reachability have separate checks. A disconnected device or cloud timeout sets `Unknown` and blocks new bindings. Reconcile and reject stale reports on reconnect.
5. Image, argument, resource or port declaration changes may require replacement. Revoke access paths before releasing the old runtime and starting the next one. Brief downtime is possible. Record unexpected exits, notify the ingress service and require explicit restart to avoid runaway costs.

## 5. Contract with the ingress service

- **Resolve.** Port names and `(instance_id, protocol, container_port)` are unique within an instance. Resolve the workspace, instance name and port name to instance UID, port ID, runtime revision, protocol and readiness. Only trusted drivers read the internal address. Reject caller-supplied upstream IPs. Recreating a name issues new IDs.
- **Bind.** Check the target is outside stop, replace and delete transitions and persist the association in one transaction. Verify the revision before and after the driver operation. Stale results can clean up old resources only. The runtime owns internal endpoints. The ingress service owns published addresses and listeners.
- **Revoke.** Block new bindings and persist revocation requests before stopping, expiring, restarting, replacing or deleting. Wait for route isolation before planned replacement. On an unexpected exit or forced stop, prioritize workload shutdown, prevent endpoint reuse by old routes and track unconfirmed cleanup. Reopening requires explicit authorization after restart.
- **Independent lifetimes.** The proposed instance default is 120 minutes from start acceptance. Expiry closes all routes and releases runtime resources while preserving the stopped spec. Closing or expiring one ingress leaves the workload running and potentially billable. Only authorized humans may specify `0` for an unlimited instance lifetime. AI requests have a policy ceiling. Server restarts, reconnects and duplicate requests never renew leases.

Deletion enters `Deleting` until runtime and route cleanup are confirmed. Retain external IDs and applicable quota on failure. Retry with backoff and alert operators. Resolve affected instances before device reset or deletion. Emergency revocation terminates the channel and flags offline containers for verification. The Client enforces deadlines locally. Cloud unavailability never constitutes proof of release.

## 6. Authorization, storage and API

Follow [resource permissions](../permissionService/readme.en.md). Device registrants grant Docker usage separately from harness access. Administrators grant cloud profile use. Instances start private. Viewers see redacted specs and state. Users can read permitted logs. Editors can start, stop and change specs and ports. Recheck target permissions and quota on launch. Owners and workspace administrators manage sharing and deletion. Ingress creation also checks route type and target policy.

| Proposed table | Fields and constraints |
| --- | --- |
| `instances` | UID, workspace, active unique name within workspace, owner, target reference, image and digest, desired spec, generation, status, expiry and originating Run and conversation |
| `instance_runtimes` | Instance UID and unique revision, driver, profile version, external IDs, actual mappings, state, last observation and release time |
| `instance_ports` | Port ID, workspace, required instance UID, name, container port and protocol. Runtime-specific endpoints live in `instance_runtimes` |
| `instance_operations` | Operation ID, instance UID, generation, idempotency key, state, lease deadline, next retry and error summary for recovery |
| `instance_events` | Immutable instance and optional port snapshots, operation ID, action, actor type, user, agent, Run, execution device, target, acting and target conversations with parent, result and time |

Reuse `resource_metadata`, the [metrics service](../metricService/readme.en.md) for CPU, memory and startup duration and the [file service](../fileService/readme.en.md) for archived logs. The ingress service owns route configuration, grants and events.

All proposed routes below use `/apis/agentuse.net/v1/namespaces/{namespace}`. Support regular kubectl apply without Watch.

| Action | Proposed API |
| --- | --- |
| Authorized targets and capabilities | `GET /instancetargets` |
| List, create, read, replace, patch and delete | `GET /instances`, `POST /instances`, `GET/PUT/PATCH/DELETE /instances/{name}` |
| Status, audit and logs | `GET /instances/{name}/status`, `GET /instances/{name}/events`, `GET /instances/{name}/logs` |
| Lifecycle | `POST /instances/{name}/{start,stop,restart,renew}` |
| Inspect ports | `GET /instances/{name}/ports`. Modify declarations through `spec.ports` |
| Instance access | `GET/PUT /instances/{name}/access` |
| Associated routes | `GET /ingresses?instanceRef={name}` via the ingress service |

Start and stop update `desiredState`. Asynchronous actions return `202` and an operation ID and support `Idempotency-Key`. Return `409` for naming or version conflicts, `422` for unsupported capabilities and `403` for denied access. See the [ingress service](../ingressService/readme.en.md) for migration, route selection and acceptance tests.

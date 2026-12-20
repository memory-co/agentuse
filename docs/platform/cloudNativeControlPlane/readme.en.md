# Cloud-native control plane

> [Provider](../providerService/readme.en.md) is namespace-scoped. Use GET, POST, PUT and DELETE plus the `verify`, `inventory`, `discover` and `import` subresources. Credentials are write-only. Apply is disabled for this resource. Use `kubectl get provideradapters -n default` for the read-only [adapter catalog](../infractl/readme.en.md).

> [Node](../nodeService/readme.en.md) is a namespaced resource. Use `kubectl get nodes.agentuse.net -n default` to distinguish it from Kubernetes core Nodes. Placement uses `spec.parentRef`. Cascade ownership is projected as a read-only, UID-pinned `metadata.ownerReferences` entry. [Ingress](../ingressService/readme.en.md) remains a separate design.

Point kubectl directly at AgentUse Server. The browser and CLI operate on the same records. This works without a Kubernetes cluster, CRDs, etcd or a separate gateway.

## Connect

Save the following as `~/.kube/agentuse`. Replace the sample HTTPS address and token with your server URL and an AgentUse user API token. For a private HTTPS CA, add `certificate-authority` under `cluster` with the path to the CA file. Keep this file private. Device keys cannot authenticate users.

```yaml
apiVersion: v1
kind: Config
clusters:
  - name: agentuse
    cluster:
      server: https://agentuse.example.com
users:
  - name: operator
    user:
      token: REPLACE_WITH_AGENTUSE_USER_TOKEN
contexts:
  - name: agentuse
    context:
      cluster: agentuse
      user: operator
      namespace: default
current-context: agentuse
```

```sh
chmod 600 ~/.kube/agentuse
export KUBECONFIG="$HOME/.kube/agentuse"
kubectl api-resources
kubectl get namespaces
kubectl get devices -A
kubectl get devices -o custom-columns=NAME:.metadata.name,UID:.metadata.uid,SN:.status.sn,HOST:.status.hostname
kubectl get agents,items,runs -n default
```

Each workspace maps to a Namespace with the same identifier. An instance administrator can run `kubectl create namespace blue-team`. The server evaluates membership and permissions in each namespace for `-A`. Ordinary users of a shared agent cannot read private instructions, runtime settings or the last-applied configuration. Keep secrets out of labels, which are visible to readers.

## Apply an agent

Save this as `assistant.yaml`. Replace both example device references with a name from `kubectl get devices` and choose a detected harness that the agent owner can use.

```yaml
apiVersion: agentuse.net/v1
kind: Agent
metadata:
  name: assistant
  namespace: default
  labels:
    team: product
spec:
  displayName: Product assistant
  access: []
  manager:
    device: dev-0123456789abcdef
    harness: claude
  executors:
    - device: dev-0123456789abcdef
      harness: claude
  instructions: Summarize the discussion and list open questions.
```

```sh
kubectl apply -f assistant.yaml
kubectl get agents -l team=product
kubectl get agent assistant -o yaml
```

Applying the same configuration preserves the version. Changing instructions publishes a new version. Existing conversations retain their pinned version. Grant named users or all namespace members a role with `spec.access`. See [resource permissions](../permissionService/readme.en.md). See [agent service](../agentService/readme.en.md) for manager and executor selection.

## Resources and subresources

| Resource | Operations |
| --- | --- |
| Namespace | List, get, create, apply, update labels, item definition and [menu aliases](../workspaceService/readme.en.md#menu-aliases). Names are immutable. Deletion is disabled |
| Agent | List, get, create, apply, delete. Reference devices by name and assets by `assets: [{name, version}]` |
| Device | List, get, create, apply, delete. Configure display name and inventory sharing. The owner can set `private` or `namespace` for each reported harness in `spec.harnesses`. The Client reports status and machine SN. The Server assigns container SNs |
| Item | List, get, create, apply, archive. Set title, body and optionally conversation on creation. Use the binding subresource afterward |
| Asset | List, get, delete and update `spec.access`. Use the application operations for files and revisions |
| Conversation | List, get and delete. Use the application operations for messages |
| Page | List, get, create, apply and delete. A change to `spec.access` alone preserves both draft and published versions |
| DevicePort | List and get ports. Device owners can update `spec.access` on existing ports |
| Run, Harness, Model | List and get run summaries, reported harnesses and observed model usage |

Registered device names map `dev_…` to `dev-…`. Credentials and internal references keep their original IDs. Declarative device and item names resolve to the underlying records. Use the names returned by the server for opaque IDs. Identify registrations by `metadata.uid`. Machine serial numbers can be missing or duplicated. Containers use `container:<registration UID>`. See [device service](../clientService/readme.en.md).

The following paths are relative to `/apis/agentuse.net/v1/namespaces/{namespace}`. Explicit actions are independent of apply.

| Request | Purpose |
| --- | --- |
| `GET`, `PUT /{resource}/{name}/access` | Read or replace all grants on an agent, device, asset, page or device port. See [resource permissions](../permissionService/readme.en.md) for subjects and roles |
| `GET /devices/{name}/status` | Read device status |
| `POST /devices/{name}/reset` | Revoke credentials, clear ports and return a new registration command once. Use for initial provisioning after YAML creation or intentional rotation |
| `POST /devices/{name}/upgrade` | Request a Client upgrade |
| `GET /devices/{name}/harnesses`, `GET /devices/{name}/ports` | List harnesses or ports |
| `GET /agents/{name}/versions`, `GET /agents/{name}/runs` | Inspect configuration history or recent runs |
| `GET /runs/{name}/log`, `GET /runs/{name}/events` | Fetch output or events |
| `POST /runs/{name}/cancel`, `POST /runs/{name}/requests/{id}/reply` | Cancel or answer an interactive request |

```sh
kubectl get --raw /apis/agentuse.net/v1/namespaces/default/devices/dev-0123456789abcdef/status
```

## Request lifecycle

1. [Discovery](../../../server/internal/controller/kube/discovery.go) serves `/version`, `/api`, `/apis`, resource lists and `/openapi/v2`. The core namespace path is `/api/v1/namespaces`. Reverse proxies must forward these paths and Authorization.
2. [Routing](../../../server/internal/controller/cloud.go) binds the namespace and reuses existing authorization. Browser and SDK operations use the same URLs. The default response is a resource or Table. Paginated views, conversation snapshots and forms returning registration credentials use `Accept: application/vnd.agentuse.dto+json`. All sharing operations use `access`. Workspace item URLs retain the configured item code. Discovery uses `items`.
3. [Reads](../../../server/internal/controller/cloud_read.go) project metadata, spec and status from existing business tables. Workspace foreign keys and membership are retained. Device reads omit registration keys.
4. Client-side Apply computes a three-way patch using the previous annotation, live object and new manifest. [Writes](../../../server/internal/controller/cloud_write.go) validate identity, version and fields. Domain changes and [resource metadata](../../../server/internal/database/models/resource_metadata.go) commit together. Refetch and reconcile after a 409 conflict.
5. JSON Merge Patch, JSON Patch and client-side Apply are supported. Watch, Server-Side Apply, server dry-run and Kubernetes controllers are outside the supported subset. Browser updates use the existing notification channel.

Run the [HTTPS integration test](../../../server/internal/controller/cloud_test.go) with `go test -count=1 ./server/internal/controller -run TestKubectlControlPlane -v` and kubectl on PATH.

`Page` supports get, list, create, update, patch, delete and apply. Render with `/pages/render` or `/pages/{name}/render`. See [pageService](../pageService/readme.en.md).

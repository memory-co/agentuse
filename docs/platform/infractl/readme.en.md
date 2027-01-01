# infractl infrastructure adapters

[简体中文](readme.md)

**Current implementation runs on Server only.** A new namespace starts with zero grants even when the Server supports AWS, Alibaba Cloud and Google Cloud. Two AWS grants share the same embedded adapter and have separate credentials, policies and snapshots.

## From a grant to a node

1. Settings reads `GET /apis/agentuse.net/v1/namespaces/{namespace}/provideradapters`. Each spec declares authorization methods, credential fields, options and actions. Status reports executable availability and missing tools. Listing adapters makes no cloud requests.
2. An administrator adds a grant. The [provider service](../providerService/readme.en.md) calls `verify` and saves the validated grant and sealed credentials in `v2_providers`. Startup neither seeds accounts nor scans them.
3. Refresh resources calls `regions` only when neither the request nor the grant specifies regions. Each regional `list` returns one resource type. Server stores public fields in the grant’s inventory. Failed scopes retain their last data and timestamp. Total failure preserves the snapshot. There is no timer or expiry.
4. The [node service](../nodeService/readme.en.md) computes serials and import status from that snapshot. Import by serial creates observed nodes, even if tools are temporarily unavailable.
5. A managed container requires an explicit management grant. Server checks the grant UID, account, region, ownership and workload. The provider service supplies credentials. Node service tracks revisions, external IDs and expiry. [Operation service](../operationService/readme.en.md) records actions. Adapters have no database connection, scheduler or state file.

## Local Docker provider

The `local` adapter runs on Server. Follow the [provider setup](../providerService/readme.en.md) to grant a namespace access. For direct testing, the CLI caller needs access to `/var/run/docker.sock`.

```sh
bin/agentuse infra capabilities local
echo '{"provider":"local","authType":"docker"}' | bin/agentuse infra verify
# Use the account returned by verify
profile='{"provider":"local","authType":"docker","region":"local","account":"<engine-id>"}'
echo "$profile" | bin/agentuse infra list container
```

- The adapter pins the Docker Engine ID and uses the single region `local`. Inventory includes running and stopped containers with full IDs, names, images and phases.
- Set the region in the single-container example below to `local`. Docker pulls missing images. Ports remain unpublished. No cloud network options, remote endpoints, host mounts or extra Docker flags are accepted.
- The `net.agentuse.infractl.node` label identifies the owner. The name includes the deployment revision. Retries reuse the same generation. Mutations target full IDs after checking ownership and reject newer revisions. Restart, stop, expiry and deletion remove the previous managed container and its anonymous volumes. Keep durable data elsewhere.
- Server enforces TTL. After direct CLI tests, run `delete -f` to clean up.

## Commands

| Command | Contract |
| --- | --- |
| `info`, `capabilities [provider]` | Local catalog, versions, dependencies and capabilities |
| `verify` | Return `{"account":"..."}`. STS discovers AWS and Alibaba accounts. Google Cloud checks the specified project |
| `regions` | Return region names. Only identity and region discovery use the default endpoint |
| `list machine`, `list container` | Return regional rows with id, scope, name, phase and optional model, zone and IPs |
| `get machine ID`, `get container ID` | Exactly one match by external ID in the live regional list. Browsing saved inventory skips this call |
| `apply -f`, `start -f`, `restart -f` | Managed containers only. Reuse the node ID and revision for retries. Increment the revision for a rollout or restart |
| `stop -f`, `delete -f` | Release owned cloud workloads. Server keeps the spec on stop and waits for cleanup before removing a node |
| `run` | Read one full versioned JSON request from stdin |

Server maps provisioning, changes, starts and restarts to `apply` and handles TTL renewal locally. Machine writes, cloud logs and asynchronous operation queries are unsupported. Cloud containers accept one application with an image and ports. Cloud Run requires one TCP port.

## Protocol and development

[infractl](../../../infractl) sits alongside [harnessctl](../../../harnessctl). Server and the standalone CLI use the same Go runner. A dedicated process reads a single JSON request from stdin and emits one result on stdout.

```json
{
  "apiVersion": "infra.agentuse.net/v1",
  "profile": {
    "provider": "aws", "account": "123456789012", "region": "us-east-1",
    "authType": "access_key",
    "credentials": {"accessKey": "<AK>", "secretKey": "<SK>"}
  },
  "command": {"action": "list", "spec": {"type": "machine"}}
}
```

Writes include `command.nodeID`, `command.revision`, the validated node spec and optionally the previous `externalID`. Deployment returns Running and a nonempty external ID. Cleanup returns Stopped. Requests and responses are limited to 1 MiB and 8 MiB respectively. Calls time out after four minutes. Raw vendor errors stay private. Adapters run with Server privileges and require build-time review.

1. Add `manifest.json` and `adapter.py` under `infractl/adapters/<name>/`. See the [AWS manifest](../../../infractl/adapters/aws/manifest.json). Declare identity, versions, executable, region, auth fields, management options and actions. Mark options affecting inventory with `discovery`.
2. Implement `authenticate` and `perform` on `Adapter(BaseAdapter)`. The shared runtime implements exact lookups and standard reports. Recheck accounts and verify ownership before writes. Keep secrets out of arguments, labels and results.
3. Add mock tests, run `python3 -B -m unittest discover -s infractl` and `go test ./infractl/... ./server/internal/service/provider ./server/internal/service/node`, then rebuild Server.

## Operator diagnostics

```sh
go build -o bin/agentuse ./cmd/agentuse
bin/agentuse infra info
bin/agentuse infra capabilities aws
bin/agentuse infra verify < profile.json
bin/agentuse infra list machine < profile.json
```

Supply just the profile object via protected stdin. Direct commands use caller credentials without Server persistence, audit or automatic expiry. For `bin/agentuse infra apply -f app.yaml < profile.json`, set networking and execution identity in profile options. Optional `spec.providerOptions` can add nonconflicting values. Provisioning may incur charges. Run `delete -f app.yaml` with the same profile to release the resource.

```yaml
apiVersion: infra.agentuse.net/v1
kind: Container
metadata: {name: demo-web, revision: 1}
spec:
  region: us-east-1
  containers:
    - name: app
      image: nginx:alpine
      ports: [{name: http, containerPort: 80}]
```

## Infra in the unified design (proposal)

[One binary](../agentuse/readme.en.md) exposes a shared adapter set under `agentuse infra`. Server may execute locally or delegate through an authorized Client route. The target checks engine identity, ownership, generation and local grants. Upstreams receive only approved capabilities and results. Provider credentials stay with the grant holder and never travel hop by hop with the task.

Converging Docker and Podman must preserve [Node container group](../nodeService/readme.en.md) semantics for ordered init, persistent sidecars, shared networking and volumes, retries and cleanup. Single-container adapters reject unsupported specs before creating anything. They must never silently run only the first container.

## TODO

- Define signing, isolation, distribution and updates for third-party extensions.

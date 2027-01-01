# One AgentUse binary and cascading deployments

[简体中文](readme.md)

> **Target design, not yet released.** Current releases build separate Server, Client and proxy programs. For deployment today, see the [Server CLI](../../server/cli.md) and [Client CLI](../../client/cli.md). The commands, image and behavior below describe the proposed design.

## What runs on one machine

Install AgentUse once and run `agentuse start`. **Server and Client are roles that can run together. Both use the same local Harness and Infra capabilities.** Every Server has a Node representing its own environment. To run Claude Code locally, enable Harness and grant access. No registration with the local Server is necessary.

| Module | Responsibilities | Example |
| --- | --- | --- |
| `server` | Web UI, API, business data, scheduling, downstream enrollment and Ingress | Accept a task, choose a node and record the Run |
| `client` | Upstream registration, Profiles, connections, task delivery, results and Proxy | Receive a task, invoke local execution and return events |
| `harness` | Discover CLIs and models, manage native sessions, execute and resume work | Run Claude Code with access to the current Context |
| `infra` | Discover adapters, verify grants, inventory and operate resources | Create a container group on the chosen node’s Docker Engine |

Both roles use in-process calls and share one local concurrency budget. A Client-only installation needs no business database or scheduler. A Server-only installation can accept downstream connections and use local execution capabilities.

## One command

`agentuse --help` groups commands by lifecycle, roles and execution capabilities. Use `--help` on each group to drill down. Explicit subcommands select behavior. Only the `agentuse` executable is required, with no filename-based dispatch.

```text
agentuse
├── start / stop / restart / status / config / upgrade / version
├── server
│   ├── enable / disable / status
│   ├── user / namespace / database
│   └── downstream / ingress
├── client
│   ├── enable / disable / status / register
│   ├── profile / upstream
│   └── proxy
│       └── start / stop / status / list
├── harness
│   ├── list / models / install / session
│   ├── init / send / status / cancel
│   └── context
│       ├── status / enter
│       ├── conversation / attachment / item / page
│       └── node / port
└── infra
    ├── capabilities / verify / regions
    └── list / get / apply / delete
```

| Task | Proposed command |
| --- | --- |
| Enroll with an upstream | `agentuse client register --profile work` |
| Inspect profiles and tunnels | `agentuse client profile list`, `agentuse client proxy status` |
| Inspect local models and infrastructure | `agentuse harness models codex`, `agentuse infra capabilities local` |
| Enter an authorized local Run | `agentuse harness context --run <run-id> enter` |
| Discover executors as an agent | `agentuse harness context conversation executors` |
| List users on the local Server | `agentuse server user list` |

The [harness protocol](../harnessctl/readme.en.md) and [infrastructure adapters](../infractl/readme.en.md) keep the internal names `harnessctl` and `infractl`. Both roles share their implementations, versions and capability descriptions. Business resources remain accessible through the [Kubernetes-style API](../cloudNativeControlPlane/readme.en.md) and kubectl.

## One Docker image, several deployments

The official image uses `agentuse` as its entrypoint and `start` as the default command. A hub, worker and relay on the same release use the same image. Enable both roles inside one container or run separate containers on different machines. Give each instance its own persistent directory to prevent identity and credential reuse.

| Deployment | Server | Client | Harness | Infra |
| --- | --- | --- | --- | --- |
| Central management | On | Off | Off | Off |
| Standalone development | On | Off | On | Optional |
| Worker receiving upstream tasks | Off | On | On | Optional |
| Infrastructure worker | Off | On | Off | On |
| Relay managing downstreams | On | On | Optional | Optional |

This proposed `~/.agentuse/setting.yaml` connects to `work` while accepting downstream connections. Configure a trusted HTTPS endpoint before exposing it externally.

```yaml
server:
  enabled: true
  listen: 0.0.0.0:8080
client:
  enabled: true
  profiles: [work]
harness:
  enabled: true
infra:
  enabled: false
```

```bash
# Pin AGENTUSE_IMAGE to a unified release and supply settings and an enrolled Profile.
docker run -d --name agentuse -p 127.0.0.1:8080:8080 \
  -v "$PWD/agentuse-data:/data/.agentuse" "$AGENTUSE_IMAGE"
```

- `profiles/work.yaml` holds the upstream address, namespace, identity and trust material. Enrollment requires proof of identity. `client.profiles` selects connections. Each Profile authenticates and reconnects independently. See [Client service](../clientService/readme.en.md).
- `harness.enabled` and `infra.enabled` allow local capabilities, subject to dependency and permission checks. Supply model CLIs, cloud SDKs and engines as needed. Containers sharing a network still need an explicit way to access each other’s executables.
- Persist identity, business data and execution state. Give workloads only the files they need. Isolate management credentials, database files and engine sockets.

## The Server’s own node

After the database and default namespace are ready, [Node service](../nodeService/readme.en.md) registers or recovers the local node by canonical serial before restoring channels or accepting work. The Nodes page marks it as **Local · Server**. A native install represents a `machine`. A Docker install represents its own `container` and never assumes the host’s identity.

Local execution uses in-process calls. Enabling Client adds upstream connections without creating a second local Node or a loopback Profile. Node presence, task execution and infrastructure management are separate decisions. Operators can inspect the node even with only Server enabled. Other namespaces require explicit enrollment.

## A task and preview across three instances

A is a team endpoint, B runs both roles on a private network and C is a developer machine. Arrows show who initiates a connection. Both messages and data can travel in either direction.

```text
A Server  ←──  B Client  │  B Server  ←──  C Client
                         │                    ├── Harness → Claude Code
                    One instance              └── Proxy   → 127.0.0.1:3000
```

1. **Enroll.** C registers with B and B registers with A. B explicitly makes approved downstream resources available to A. A can target C when authorized. Other downstreams and Profiles remain private by default. Each hop enforces local policy.
2. **Dispatch.** A owns the Conversation and dispatch record. B forwards to C. When Harness accepts work on C, A records the actual Run. B can run its own tasks without copying A’s database, even when A is unreachable.
3. **Deliver.** The agent on C reports a process and requests a preview using the returned node ID. Context follows the task route back to A, preserving the origin instance, namespace, Run, agent and coordinator and executor conversation IDs. Audit records identify the AI actor.
4. **Access.** [Ingress](../ingressService/readme.en.md) on A verifies the viewer and expiry. B bridges the authorized tunnels. [Client Proxy](../agentuse-proxy/readme.en.md) on C dials the registered loopback port. Preview traffic stays separate from task control messages.
5. **Reclaim.** A preview may outlive the Run. Its default lifetime is 60 minutes. The coordinator can close an authorized child preview early. Stop forwarding on expiry or revocation and revalidate on reconnect.

```bash
agentuse harness context node report --type process --pid "$PID" --name demo
# Set NODE_ID to node_id from the previous response.
agentuse harness context port open 3000 --node "$NODE_ID" --ttl 60
```

**Maintain separate connection and resource graphs.** Forwarding C’s messages does not make B its host. Route by origin instance and authorized path. Reject routes that revisit an instance. On disconnect, withdraw stale routes and keep the original dispatch ID. Reconcile acceptance and terminal results before retrying work or provisioning resources.

## Acceptance scenarios

- Start the same image as hub, worker and relay. A pure Client has no business database. A standalone Server can use an authorized local Harness.
- Restart or recreate a container with its volume. Node ID and channel ownership survive. Both roles share one local capacity budget.
- Dispatch from A to C via B. Open, visit and close a preview. Another Profile cannot reuse the preview or access its attachments.
- Disconnect B from A. B continues its own work. Reconnection neither repeats dispatches nor restores expired previews.

# One AgentUse binary and cascading deployments

[简体中文](readme.md)

> Server and Client use a single binary and image. The [proxy](../agentuse-proxy/readme.en.md) stays independent. Multi-hop dispatch and relay below are future work.

## What runs on one machine

Install AgentUse once and run `agentuse start`. **Server and Client are roles that can run together. Both use the same local Harness and Infra capabilities.** Every Server has a Node representing its own environment. To run Claude Code locally, enable Harness and grant access. No registration with the local Server is necessary.

| Module | Responsibilities | Example |
| --- | --- | --- |
| `server` | Web UI, API, business data, scheduling, downstream enrollment and Ingress | Accept a task, choose a node and record the Run |
| `client` | Upstream registration, Profiles, connections, task delivery, results and Proxy | Receive a task, invoke local execution and return events |
| `harness` | Discover CLIs and models, manage native sessions, execute and resume work | Run Claude Code with access to the current Context |
| `infra` | Discover adapters, verify grants, inventory and operate resources | Create a container group on the chosen node’s Docker Engine |

All profiles use the same WebSocket protocol and share one local execution budget. A Client-only installation needs no business database or scheduler. Use `profiles: []` to serve downstreams without running a local worker.

## Starting an instance

Run `agentuse start` everywhere. A fresh installation with no profiles initializes Server. Registering an upstream first initializes a worker. `server.enabled` is persisted. `agentuse server enable` and `disable` change that setting for the next start. Omit `profiles` for all registrations including `self`, or use `profiles: []` for none. No Client switch is required. Reload with `agentuse restart`.

## One command

`agentuse --help` groups commands by lifecycle, roles and execution capabilities. Use `--help` on each group to drill down. Explicit subcommands select behavior. Only the `agentuse` executable is required, with no filename-based dispatch.

```text
agentuse
├── start / stop / restart / status / config / upgrade / version
├── server
│   ├── enable / disable / status
│   └── login / user / database
├── client
│   ├── status / register
│   ├── profile / ui / conversation / page
│   └── proxy
│       └── start / stop / status
├── harness
│   ├── list / models / install / usage
│   ├── init / send / status / cancel / reply
│   └── context
│       ├── status / enter
│       ├── conversation / attachment / item / page
│       └── node / port
└── infra
    ├── info / capabilities / verify / regions
    └── list / get / apply / start / restart / stop / delete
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

| Deployment | Server | Profiles | Harness | Infra |
| --- | --- | --- | --- | --- |
| Central management | On | [] | Off | Off |
| Standalone development | On | [self] | On | Optional |
| Worker receiving upstream tasks | Off | [work] | On | Optional |
| Infrastructure worker | Off | [work] | Off | On |
| Relay managing downstreams | On | [self, work] | Optional | Optional |

This proposed `~/.agentuse/setting.yaml` connects to `work` while accepting downstream connections. Configure a trusted HTTPS endpoint before exposing it externally.

```yaml
server:
  enabled: true
  listen: 0.0.0.0:8080
profiles: [self, work]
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

- `profiles/work.yaml` holds the upstream address, namespace, identity and trust material. Enrollment requires proof of identity. `profiles` selects connections. Each Profile authenticates and reconnects independently. See [Client service](../clientService/readme.en.md).
- `harness.enabled` and `infra.enabled` allow local capabilities, subject to dependency and permission checks. Supply model CLIs, cloud SDKs and engines as needed. Containers sharing a network still need an explicit way to access each other’s executables.
- Persist identity, business data and execution state. Give workloads only the files they need. Isolate management credentials, database files and engine sockets.

## The Server’s own node

After the database and default namespace are ready, [Node service](../nodeService/readme.en.md) registers or recovers the local node by canonical serial before restoring channels or accepting work. The Nodes page marks it as **Local · Server**. A native install represents a `machine`. A Docker install represents its own `container` and never assumes the host’s identity.

The reserved profile `profiles/self.yaml` uses an authenticated WebSocket at `127.0.0.1`. The Server maintains its key, pinned identity and actual port. A listener on another interface gets a private IPv4 loopback listener. There is no manual enrollment. A local-only connection skips public IP discovery.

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

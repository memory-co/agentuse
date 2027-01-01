## harnessctl · Harness protocol

> The [unified design](../agentuse/readme.en.md) groups execution under `agentuse harness`. Local Server dispatch and incoming Client tasks call the same adapters. The AgentUse runtime binds `agentuse harness context` to the active Run and authorized route. Native adapters only handle the execution protocol. They need no knowledge of Items, Pages or port permissions. Historical status remains readable, but a completed Run ID cannot authorize writes. The current protocol follows.

**harnessctl gives the Client a common interface to local harnesses.** Codex, Claude Code, Antigravity CLI, and Pi each have an independently distributed adapter. The Client uses the same commands and events across adapters. Each adapter handles native startup, follow-up inputs, queuing, and context recovery. The Server dispatches work and receives results through the Client.

The [Harness service design](../harnessService/readme.en.md) describes package management, distribution, and rollback through the Server.

When Server supports deferred questions, Client sets `HARNESSCTL_DEFER_QUESTIONS=1`. The adapter ends the run and passes ordinary questions to the [decision service](../decisionService/readme.en.md) in `result.deferred_questions`. The device can go offline while the user decides. Client resumes the original event address with `send` after submission. Tool approvals stay with the original process and use `reply`.

### Session address and configuration

The canonical absolute path to `events.jsonl` identifies a local harness session. `init` binds the working directory and model and snapshots the supplied instructions and skills. The first `send` starts the native session. Later inputs use the same event address, and configuration changes require a new address. Recovery uses the original address and its accompanying private state.

### Commands and execution events

`harnessctl/3` exposes `init`, `send`, `status`, `reply`, and `cancel`. Adapters that advertise `models` can list selectable models for the current account and working directory before `init`. The returned IDs can be passed to `init --model`. The Client reads execution facts from append-only JSONL. `accepted` records the adapter-confirmed `input_id` and `run_id`. One Run can accept multiple inputs. `message` stores complete text, `request` tracks approvals and questions, and `result` records the terminal outcome and the inputs it covers. Those four event types are durable. `log` carries disposable progress and diagnostic information. Read `result` to determine the outcome of a send.

The execution trace opens during a run and collapses when the run ends. The duration indicator reopens it in place. The trace displays public reasoning from `thinking.process` and action details from `pretty.trace` in event order. During a run, the trace also shows the latest snapshot of each message as a progress update. These previews disappear when the run ends. Adapters assemble the final `message` snapshots into `result.output`, which supplies the conversation reply. The raw log retains each snapshot. [Event contract](../../../harnessctl/EVENT.md)

### How harnessctl compares with ACP

[Agent Client Protocol (ACP)](https://agentclientprotocol.com/protocol/overview) connects interactive clients such as editors to Agents. It uses JSON-RPC messages over a live connection, commonly stdio. `harnessctl/3` gives the AgentUse Client a stable local execution interface across native harnesses and an event file it can read after the invocation returns.

| Design question | ACP | harnessctl/3 |
| --- | --- | --- |
| How are capabilities declared? | `initialize` negotiates the protocol version and capabilities over the connection, such as whether the Agent supports loading session history. | An independent adapter declares its protocol version, commands, platform, and dependencies in `manifest.json`. The Client checks whether the adapter can run on the local machine. |
| How does the caller address a session? | `session/new` returns an Agent-assigned `sessionId`. An Agent that advertises `loadSession` can replay history through `session/load`. | The canonical absolute `events.jsonl` path is the public address. `init` binds the working directory, model choice, and supplied instruction and skill snapshots to it. The adapter keeps native session IDs in private state. |
| When is input accepted or finished? | A `session/prompt` request represents one turn. The Agent streams updates and returns the final `stopReason` for that request. | `send` returns after the `accepted` event is saved. The adapter decides whether a follow-up joins the current Run or a later one. The final `result` names the accepted inputs it covers. |
| What can the caller replay? | `session/update` sends live message chunks, tool activity, and state. History replay depends on the Agent's supported capabilities. ACP defines the exchange over the connection and leaves local persistence to the implementation. | The caller can read complete lines from append-only JSONL after a restart. The durable events preserve accepted input, full response text, request state, and the outcome. Diagnostic logs can be discarded. |
| How do approvals and cancellation work? | The Agent can call `session/request_permission` through the same connection. The Client can cancel a turn with `session/cancel`. | A persisted `request` has a public `request_id`. The caller uses `reply` to answer it or `cancel` to stop current work. The adapter translates those actions to native operations. |

The two interfaces can be used together. The [Antigravity CLI adapter](../../../harnessctl/harness/agy/README.md) exposes `harnessctl/3` to the Client and uses ACP over stdio to talk to `agy`. It translates ACP updates into JSONL events and records the native session ID privately for recovery. It queues inputs received during a turn for later Runs. Other adapters can use their own native interfaces while exposing the same contract to the Client.

[ACP session setup](https://agentclientprotocol.com/protocol/session-setup) · [ACP prompt turns](https://agentclientprotocol.com/protocol/prompt-turn)

[Full protocol and adapter entry points](../../../harnessctl/README.md) · [Event specification](../../../harnessctl/EVENT.md) · [Execution service](../runService/readme.en.md)

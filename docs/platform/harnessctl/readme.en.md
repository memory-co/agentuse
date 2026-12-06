## harnessctl · Harness protocol

**harnessctl gives the Client a common interface to local harnesses.** Codex, Claude Code, Antigravity CLI, and Pi each have an independently distributed adapter. The Client uses the same commands and events across adapters. Each adapter handles native startup, follow-up inputs, queuing, and context recovery. The Server dispatches work and receives results through the Client.

### Session address and configuration

The canonical absolute path to `events.jsonl` identifies a local harness session. `init` binds the working directory and model and snapshots the supplied instructions and skills. The first `send` starts the native session. Later inputs use the same event address, and configuration changes require a new address. Recovery uses the original address and its accompanying private state.

### Commands and execution events

`harnessctl/3` exposes `init`, `send`, `status`, `reply`, and `cancel`. The Client reads execution facts from append-only JSONL. `accepted` records the adapter-confirmed `input_id` and `run_id`. One Run can accept multiple inputs. `message` stores complete text, `request` tracks approvals and questions, and `result` records the terminal outcome and the inputs it covers. Those four event types are durable. `log` carries disposable progress and diagnostic information. Read `result` to determine the outcome of a send.

[Full protocol and adapter entry points](../../../harnessctl/README.md) · [Event specification](../../../harnessctl/EVENT.md) · [Execution service](../runService/readme.en.md)

## What is harnessctl?

`harnessctl` is the adapter protocol between the AgentUse Client and a local coding CLI. The Client calls an executable that implements `harnessctl/3`. The adapter starts the native CLI, submits input, resumes sessions, and converts native output into common events.

`AgentUse Server → Client on the device → harnessctl adapter → native coding CLI`

The Server distributes custom packages and dispatches work. Execution, sign-in configuration, and the native CLI live on the device. The AgentUse Client includes adapters for Claude Code, Codex, AGY, and Pi. Workspace administrators can upload their own adapter for a different CLI or custom integration behavior.

### Commands and sessions

The normalized absolute path to the event file identifies a session. Reuse that address to continue the session. Initialization binds its working directory, model, instructions, and skills. Use a new event address to change that configuration.

| Command | Purpose |
| --- | --- |
| `init EVENTS --cwd DIR` | Initialize the address and bind the working directory and optional model, instructions, and skills. |
| `send EVENTS` | Read UTF-8 input from stdin or accept the prompt as an argument. |
| `status EVENTS` | Return one JSON line with the current state and pending requests. |
| `reply EVENTS REQUEST_ID` | Read a reply to the named request from stdin or an argument. |
| `cancel EVENTS` | Request cancellation of the current turn and keep the session available to resume. |
| `models --cwd DIR` | Optional command to query the native CLI's model catalog. |

The Client reads UTF-8 JSONL events. Use `accepted` to confirm the run associated with an input, `message` for complete message snapshots, `request` for interactions, and `result` for terminal outcomes. Streaming output can use display events such as `log`. The caller uses `result` to determine the outcome.

### Custom packages

A package has a `manifest.json` and executable entry point at the ZIP root. The manifest declares the package name, version, protocol, supported platforms, and dependencies. Names are unique across a Server instance. Built-in names and their aliases are reserved. Devices download the release selected in their workspace. Each release corresponds to one immutable ZIP.

The next guide walks through implementation, testing, packaging, and upload. The protocol references cover complete payloads and exit codes. The Harness service documentation covers releases and rollback. [Claude Code example](../claude-code/readme.en.md) · [harnessctl protocol](../../../../harnessctl/README.md) · [Event format](../../../../harnessctl/EVENT.md) · [Harness service](../../../platform/harnessService/readme.en.md)

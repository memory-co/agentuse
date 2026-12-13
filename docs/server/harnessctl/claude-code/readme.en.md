## Integrate Claude Code

Run the repository's Claude Code adapter locally, then trace what each `harnessctl` command does. The adapter passes options as arguments when it starts the native `claude` process. Once the process is running, it sends input, replies, and interrupts as JSON lines on stdin and reads events from stdout.

### 1. Run a local conversation

Run these commands from the AgentUse repository root on Linux. Install and sign in to Claude Code as the operating-system account that runs the AgentUse Client. The reference adapter requires Python 3.9 or later. The repository records Claude Code 2.1.316 as the tested native version.

```sh
claude --version
python3 --version
adapter="$PWD/harnessctl/harness/claudecode/harnessctl"
workdir="$PWD"
demo_dir=$(mktemp -d)
events="$demo_dir/demo.jsonl"

"$adapter" models --cwd "$workdir"
"$adapter" init "$events" --cwd "$workdir"
"$adapter" status "$events"
"$adapter" send "$events" 'Reply only with “blue”. Leave all files untouched.'
tail -f "$events"
```

After `init`, expect `state: idle` and an empty event file. After `send`, look for `accepted`, the text in `message`, and the terminal `result`. Press Ctrl-C to exit `tail` after the result. Send “What color did you just say?” to the same event path to check that the native conversation continues. To select a model, copy a `models[].id` from the catalog and bind it with `init --model ID` at a new event path.

The absolute event path is the conversation address. The adapter stores configuration, resource snapshots, and Claude's native session ID next to it in `demo.jsonl.d/`. Keep the file and directory together to resume the conversation. [Adapter entry point](../../../../harnessctl/harness/claudecode/harnessctl) · [Command and event contract](../../../../harnessctl/README.md)

### 2. Map the six commands

| AgentUse calls | What happens on the Claude Code side | Where to read the outcome |
| --- | --- | --- |
| `harnessctl init EVENTS [--cwd DIR] [--model ID] [--agents-md FILE] [--skills-dir DIR …]` | The adapter creates an empty event file and saves the binding and resource snapshots locally. Claude starts on the first `send` in the bound working directory. It passes the model as `--model`, the instruction snapshot as `--append-system-prompt-file`, and the plugin generated from the skills snapshot as `--plugin-dir`. | The exit code reports whether initialization succeeded. `status` shows the bound directory and model. |
| `harnessctl send EVENTS [PROMPT]` | On first use, starts `claude` and writes a `control_request` with `request.subtype=initialize`. Then writes the argument or UTF-8 stdin text as a native `type=user` frame. Subsequent inputs use the same process while it is live. A later send after retirement restarts with `claude … --resume SESSION_ID`. | Read `accepted` for input ownership, `message` for text, and `result` for the execution outcome in the event file. |
| `harnessctl status EVENTS` | Reads adapter state. It queries the local runtime when active and reads its saved snapshot otherwise. | One JSON line on stdout with `state`, `run_id`, `queued`, pending `requests`, and the configured `cwd` and `model`. |
| `harnessctl reply EVENTS REQUEST_ID [ANSWER]` | Looks up the native `request_id` from the public ID. Writes `type=control_response` with outer `response.subtype=success` to Claude's stdin. Question answers go in `updatedInput.answers`. Explicit permission replies become `behavior=allow` or `behavior=deny`. | A `request` event with the same public ID and `state=replied`. Read `result` for the turn's outcome. |
| `harnessctl cancel EVENTS` | Clears the adapter queue and sends `cancel_async_message` with the native `message_uuid` for inputs submitted to Claude that it has yet to consume. During an active turn, also sends `interrupt` with `cancel_queued: true`. | The exit status reports submission of the cancellation. Accepted inputs that were cancelled end with `result.status=cancelled`. Continue with `send` at the same address. |
| `harnessctl models [--cwd DIR]` | Starts a short-lived `claude -p --input-format stream-json --output-format stream-json --verbose` process. It sends only `initialize`, reads `response.response.models` from the successful response, then closes the process. | stdout contains the catalog. Native `value` becomes `models[].id` and `displayName` becomes `name`. `default_model` is `null`. This command can run before `init`. |
| `harnessctl usage [--cwd DIR]` | Initializes a short-lived stream-json process and sends `get_usage` with `skip_behaviors: true`. | Converts each available `rate_limits` utilization percentage into remaining quota. Returns an empty list when plan limits do not apply. |

[Command routing and state source](../../../../harnessctl/harness/claudecode/lib/runtime.py) · [Claude Code arguments, frames, and model catalog source](../../../../harnessctl/harness/claudecode/lib/claudecode.py)

### 3. Trace the frames sent to Claude

**First send.** The adapter starts `claude` in the directory bound by `init` with the arguments below. It appends any configured model, resource, or resume arguments. The reference adapter uses `--permission-mode bypassPermissions`. The `--permission-prompt-tool stdio` option provides a reply channel for native questions and any explicit permission requests. [Adapter permissions](../../../../harnessctl/harness/claudecode/README.md)

```sh
claude -p --input-format stream-json --output-format stream-json --verbose \
  --replay-user-messages --permission-mode bypassPermissions \
  --permission-prompt-tool stdio --include-partial-messages
```

For the first `send` above, the adapter writes these two stdin lines. It generates a UUID for each input. Claude returns its native `session_id` in a `system` frame with `subtype=init`. The adapter saves it for later messages and `--resume`.

```jsonl
{"type":"control_request","request_id":"ctl:init","request":{"subtype":"initialize"}}
{"type":"user","uuid":"293ec2ad-87a2-45ac-8669-e08760e72ece","message":{"role":"user","content":"Reply only with “blue”. Leave all files untouched."},"parent_tool_use_id":null,"session_id":"","priority":"next"}
```

**Text, follow-ups, and results.** Full text blocks from native `assistant` frames become public `message` events. Streaming text deltas become `log` events with the `text.delta` topic. The native `result` produces the public terminal event with the run's input IDs, actual model, and usage. While idle, the adapter writes `accepted` as it accepts input. When it can send a follow-up during execution, it writes another `user` frame with `priority: "next"`. It waits for `command_lifecycle` with state `started`, or a native frame that ties the UUID to `user_message_uuids` or `user_message_uuid`, before writing `accepted` for the follow-up. A replay of the `user` frame alone leaves the assignment pending. An input consumed in the active turn shares its `run_id`. An input consumed in the next turn gets a new one. If the run is waiting for a user's reply, the adapter queues the follow-up locally.

**Reply to a question.** When Claude sends a `can_use_tool` control request for `AskUserQuestion`, the adapter emits a public `request(kind=question, state=pending)` event. Use `status` to find the pending request and replace `REQUEST_ID` in the command with its public `request_id`. If `q1` corresponds to the native question “Which language?”, the public command and the resulting native frame look like this. The two request IDs belong to their respective protocols. Multiple choices are joined with `, `. Native answer keys use the question text.

```sh
"$adapter" reply "$events" REQUEST_ID '{"q1":"Go"}'
```

```json
{"type":"control_response","response":{"subtype":"success","request_id":"claude-request-7","response":{"behavior":"allow","updatedInput":{"answers":{"Which language?":"Go"}}}}}
```

The example shows only the answers field in `updatedInput`. The implementation also preserves the original tool input, including `questions`. For explicit permission requests, pass `allow` or `deny` to the same `reply` command.

**Cancel the current turn.** If `status` shows an active turn, `"$adapter" cancel "$events"` sends the interrupt below. Keep reading the event file for the terminal result and use the same address for the next turn.

```json
{"type":"control_request","request_id":"ctl:interrupt:293ec2ad-87a2-45ac-8669-e08760e72ece","request":{"subtype":"interrupt","cancel_queued":true}}
```

**Adapt another CLI.** Identify how the CLI starts, receives text, resumes a native session, and signals input acceptance and completion. Then implement the equivalent process arguments, input/output frames, and event translation in the [native bridge](../../../../harnessctl/harness/claudecode/lib/claudecode.py). The [shared runtime](../../../../harnessctl/harness/claudecode/lib/runtime.py) can continue to handle event addresses, configuration snapshots, command parsing, and status.

### 4. Create and upload a custom package

Copy the reference adapter from the repository root and choose a package name available on your Server. The example uses `claude-team` in the manifest and as the adapter's internal ID.

```sh
root=$(mktemp -d)
adapter="$root/claude-team"
cp -R harnessctl/harness/claudecode "$adapter"
python3 - "$adapter" <<'PY'
import json
import sys
from pathlib import Path

adapter = Path(sys.argv[1])
manifest = adapter / "manifest.json"
data = json.loads(manifest.read_text())
data.update(name="claude-team", version="0.1.0")
manifest.write_text(json.dumps(data, indent=2) + "\n")

backend = adapter / "lib" / "claudecode.py"
source = backend.read_text()
backend.write_text(source.replace("NAME = 'claudecode'", "NAME = 'claude-team'", 1))
PY

events="$root/smoke.jsonl"
"$adapter/harnessctl" init "$events" --cwd "$PWD"
"$adapter/harnessctl" send "$events" 'Reply only with OK. Leave all files untouched.'
tail -f "$events"
```

Exit `tail` after checking `result`. Put the manifest and entry point directly at the ZIP root. The example excludes Python bytecode caches and keeps the test session files outside the package.

```sh
archive="$root/claude-team-0.1.0.zip"
python3 - "$adapter" "$archive" <<'PY'
import sys
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile

adapter = Path(sys.argv[1])
with ZipFile(sys.argv[2], "w", compression=ZIP_DEFLATED) as archive:
    for path in sorted(adapter.rglob("*")):
        if path.is_file() and "__pycache__" not in path.parts and path.suffix != ".pyc":
            archive.write(path, path.relative_to(adapter).as_posix())
PY
```

1. As a workspace administrator, upload the ZIP under **Settings → Harnesses**. The limit is 4 MiB per archive. Click **Select and sync** even for the first version.
2. Online devices receive the selection on the next heartbeat. Offline devices catch up on reconnect. Check the reported version on the Harnesses page and click **Sync again** to retry if needed. Go to Devices and enable `claude-team`.
3. Create an Agent and select that device and `claude-team` as a manager or executor, then send a test message from Explore. Check the input, message, and result in the run details.
4. Bump the manifest version for later changes. Upload the new version, then select it when ready. You can also select a historical version to roll back.

[Back to harnessctl basics](../use/readme.en.md) · [Distribution and rollback](../../../platform/harnessService/readme.en.md)

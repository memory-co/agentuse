## Integrate Claude Code

This guide starts with the repository's Claude Code adapter and publishes a workspace package named `claude-team`. Choose a name that is available on your Server. On a Linux device running the AgentUse Client, install and sign in to Claude Code as the account that runs the Client. Check `claude --version` and `python3 --version`. The reference adapter requires Python 3.9 or later.

### 1. Bridge the native CLI to the protocol

The entry point loads the local runtime and the Claude Code bridge. To support another coding CLI, keep the entry point and runtime and replace the native bridge. [Entry point](../../../../harnessctl/harness/claudecode/harnessctl) · [Claude Code bridge](../../../../harnessctl/harness/claudecode/lib/claudecode.py)

| Step | How Claude Code does it |
| --- | --- |
| Start and initialize | Start `claude -p --input-format stream-json --output-format stream-json --verbose` with JSONL input and output. Use `initialize` to establish the control channel. |
| Submit and confirm input | Translate input into a native `user` frame with its own UUID. During a turn, submit with `priority=next`. Use `command_lifecycle.started` or `user_message_uuids` to confirm which turn consumed the follow-up before emitting its `accepted` event. |
| Map messages and results | Convert completed `assistant` text into `message` and stream deltas into logs. Translate native `result` into a terminal event with the outcome, model, and usage. |
| Cancel, reply, and resume | Map `cancel` to a native interrupt and send interaction answers as native control responses. Keep the native session identifier and pass it to `--resume` when needed. |
| List models | Read `models` from a successful `initialize` response. Use each item's `value` as the ID accepted by `init --model`. |

Verify that the same event address resumes the native conversation, follow-ups bind to the correct run, cancellation produces a terminal event, and startup failures surface through the exit status or result. [Runtime](../../../../harnessctl/harness/claudecode/lib/runtime.py) · [Event contract](../../../../harnessctl/harness/claudecode/EVENT.md) · [Adapter permissions](../../../../harnessctl/harness/claudecode/README.md)

### 2. Copy and test the reference package

Run the commands from the AgentUse repository root. Change the manifest name and the adapter's internal identifier so the new package has its own session identity. Keep the entry point, bundled libraries, and dependency declarations.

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
"$adapter/harnessctl" status "$events"
```

Expect `idle` and an empty event file. Once Claude Code is signed in, send a simple prompt and look for `accepted`, `message`, and `result` in the file. To discover available models, run `"$adapter/harnessctl" models --cwd "$PWD"`.

```sh
printf '%s\n' 'Reply OK. Leave all files unchanged.' | "$adapter/harnessctl" send "$events"
tail -f "$events"
```

Press Ctrl-C to leave `tail` after the `result` event appears. To stop an active run, call `"$adapter/harnessctl" cancel "$events"` with the same address.

### 3. Package, upload, and try a run

Put the manifest and entry point directly at the ZIP root. The example excludes Python bytecode caches and keeps the test session files outside the package.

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

1. As a workspace administrator, upload the ZIP under **Settings → Harnesses**. The limit is 4 MiB per archive. The first published version becomes the selected version.
2. After an online device syncs, check its reported version on the Harnesses page. Go to Devices and enable `claude-team`.
3. Create an Agent using that device and `claude-team`, then send a test message from Explore. Check the input, message, and result in the run details.
4. Bump the manifest version for later changes. Upload the new version, then select it when ready. You can also select a historical version to roll back.

[Back to harnessctl basics](../use/readme.en.md) · [Distribution and rollback](../../../platform/harnessService/readme.en.md)

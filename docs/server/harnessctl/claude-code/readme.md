## 以 Claude Code 为例接入

先用仓库里的 Claude Code 适配器跑一轮，再看每条 `harnessctl` 命令在 Claude Code 侧做了什么。适配器使用原生 `claude` 进程，启动选项通过命令行参数传入。进程启动后，输入、回复和中断通过标准输入发送 JSON 行，输出从标准输出读取。

### 1. 跑通一轮本地会话

在 AgentUse 仓库根目录执行。设备需使用实际运行 AgentUse Client 的系统账号安装并登录 Claude Code。参考适配器运行于 Linux，依赖 Python 3.9 或更新版本，仓库实测原生版本为 Claude Code 2.1.316。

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
"$adapter" send "$events" '请只回复「蓝色」，不要读写文件。'
tail -f "$events"
```

`init` 后应看到 `state: idle`，事件文件为空。`send` 受理后，查看事件中先出现的 `accepted`、回复正文 `message` 和终态 `result`。看到 `result` 后按 Ctrl-C 退出 `tail`。再向同一个文件地址发送一句「刚才的颜色是什么？」就能验证原生会话是否接续。要指定模型，从 `models` 的输出复制一个 `models[].id`，在新的事件地址上用 `init --model ID` 绑定。

事件文件的绝对路径就是调用方的会话地址。适配器使用相邻的 `demo.jsonl.d/` 保存配置、资源快照和 Claude 的原生会话 ID。继续会话时把文件与目录一起保留。[适配器入口](../../../../harnessctl/harness/claudecode/harnessctl) · [完整命令与事件契约](../../../../harnessctl/README.md)

### 2. 六条命令的映射

| AgentUse 调用的命令 | Claude Code 侧实际执行 | 调用方从哪里拿结果 |
| --- | --- | --- |
| `harnessctl init EVENTS [--cwd DIR] [--model ID] [--agents-md FILE] [--skills-dir DIR …]` | 适配器在本地创建空事件文件，绑定参数并保存快照。此时没有 `claude` 进程。首次 `send` 启动时，将目录设为进程的 cwd，将模型传给 `--model`，把指令快照传给 `--append-system-prompt-file`，把技能快照封装后传给 `--plugin-dir`。 | 退出码表示初始化是否成功。`status` 可查看绑定的目录和模型。 |
| `harnessctl send EVENTS [PROMPT]` | 首次启动 `claude` 并写入 `control_request`，其 `request.subtype` 为 `initialize`。然后把参数或 UTF-8 stdin 中的正文写成 `type=user` 帧。后续输入继续写入同一个进程。进程回收后用 `claude … --resume SESSION_ID` 重启。 | 从事件文件读 `accepted` 确认输入归属，读 `message` 获取正文，读 `result` 判断执行结果。 |
| `harnessctl status EVENTS` | 读取适配器本地状态。进程存活时向本地运行时查询，否则读取持久化快照。无需向 Claude stdin 发送查询。 | stdout 返回一行 JSON，包括 `state`、`run_id`、`queued`、待回复的 `requests` 及绑定的 `cwd`、`model`。 |
| `harnessctl reply EVENTS REQUEST_ID [ANSWER]` | 将公开的请求 ID 找回原生 `request_id`。向 Claude stdin 写入 `type=control_response`，外层 `response.subtype=success`。提问答案写入 `updatedInput.answers`，显式权限回复映射为 `behavior=allow` 或 `behavior=deny`。 | 事件文件追加同一公开请求 ID 的 `request`，其 `state=replied`。整轮结果仍从 `result` 获得。 |
| `harnessctl cancel EVENTS` | 清理适配器队列，对已交给 Claude 且尚未消费的输入发送 `cancel_async_message`，带上它的原生 `message_uuid`。有活动轮次时再发送 `interrupt`，带 `cancel_queued: true`。 | 命令退出表示已发出取消动作。已受理且被取消的输入最终写出 `result.status=cancelled`。会话地址仍可用于 `send`。 |
| `harnessctl models [--cwd DIR]` | 短暂启动 `claude -p --input-format stream-json --output-format stream-json --verbose`，只发送 `initialize`。从成功的控制响应 `response.response.models` 取出列表后关闭临时进程。 | stdout 返回模型目录。原生 `value` 对应 `models[].id`，`displayName` 对应 `name`。`default_model` 为 `null`。可以在 `init` 前调用。 |
| `harnessctl usage [--cwd DIR]` | 初始化临时 stream-json 进程，发送 `get_usage` 并设置 `skip_behaviors: true`。 | 只读取 `rate_limits`，按各项的使用百分比计算剩余额度。没有订阅额度时返回空列表。 |

[命令分发与本地状态源码](../../../../harnessctl/harness/claudecode/lib/runtime.py) · [Claude Code 启动参数、帧和模型查询源码](../../../../harnessctl/harness/claudecode/lib/claudecode.py)

### 3. 看一遍实际传给 Claude 的内容

**首次发送。** 带着 `init` 保存的 cwd，适配器按下面的基础参数启动 `claude`，再根据已绑定配置追加模型、资源或恢复参数。`--permission-mode bypassPermissions` 是参考适配器的默认权限模式。`--permission-prompt-tool stdio` 为原生提问和实际出现的显式权限请求提供回复通道。[适配器权限说明](../../../../harnessctl/harness/claudecode/README.md)

```sh
claude -p --input-format stream-json --output-format stream-json --verbose \
  --replay-user-messages --permission-mode bypassPermissions \
  --permission-prompt-tool stdio --include-partial-messages
```

对上面的第一次 `send`，适配器写入如下两行 stdin。示例 UUID 由适配器为每次输入生成。首条输入的 `session_id` 为空，收到 Claude 的 `system` 帧（`subtype=init`）后，适配器保存帧里的原生 `session_id`，供后续发送和 `--resume` 使用。

```jsonl
{"type":"control_request","request_id":"ctl:init","request":{"subtype":"initialize"}}
{"type":"user","uuid":"293ec2ad-87a2-45ac-8669-e08760e72ece","message":{"role":"user","content":"请只回复「蓝色」，不要读写文件。"},"parent_tool_use_id":null,"session_id":"","priority":"next"}
```

**消息、补充输入和结果。** 原生 `assistant` 的完整文本块转换为公开的 `message`。流式文本增量记为 `log` 中的 `text.delta`，原生 `result` 转换为公开的终态，附上本轮输入 ID、实际模型和用量等信息。空闲时，适配器在受理输入时写出 `accepted`。执行中可直接补充时，适配器也发送 `priority: "next"` 的 `user` 帧，但要看到对应 UUID 的 `command_lifecycle` 进入 `started`，或原生帧用 `user_message_uuids` / `user_message_uuid` 关联到该输入，才写出补充输入的 `accepted`。Claude 仅回显 `user` 帧时，补充输入仍在等待归属。实际被当前轮消费就共用当前 `run_id`，被下一轮消费就使用新的 `run_id`。若正在等待用户回复，补充输入先留在适配器队列。

**回复提问。** Claude 用 `control_request` 的 `can_use_tool` 请求调用 `AskUserQuestion` 时，适配器写出公开的 `request(kind=question, state=pending)`。用 `status` 查看 `requests`，把命令里的 `REQUEST_ID` 替换为其中的 `request_id`。假设 `q1` 对应原生题目「Which language?」，公开的调用和实际写回 Claude 的帧如下。两个请求 ID 各属于自己的协议。多选数组会按 `, ` 拼接，答案键使用原生题目原文。

```sh
"$adapter" reply "$events" REQUEST_ID '{"q1":"Go"}'
```

```json
{"type":"control_response","response":{"subtype":"success","request_id":"claude-request-7","response":{"behavior":"allow","updatedInput":{"answers":{"Which language?":"Go"}}}}}
```

示例只展示 `updatedInput` 中的答案字段。实际实现也会保留原始工具输入，包括 `questions`。对于显式权限请求，用同一个 `reply` 命令传 `allow` 或 `deny`。

**取消本轮。** 当 `status` 显示正在运行时，`"$adapter" cancel "$events"` 会触发下面的中断帧。继续读事件文件确认终态，再用同一个地址开始下一轮。

```json
{"type":"control_request","request_id":"ctl:interrupt:293ec2ad-87a2-45ac-8669-e08760e72ece","request":{"subtype":"interrupt","cancel_queued":true}}
```

**换成另一种 CLI 时。** 先确认它如何启动、投递正文、恢复原生会话，以及如何识别输入受理和终态。再实现 [Claude Code 接入模块](../../../../harnessctl/harness/claudecode/lib/claudecode.py) 中对应的进程参数、帧读写和事件转换。会话地址、配置快照、公开命令解析和状态查询可以沿用 [通用运行时](../../../../harnessctl/harness/claudecode/lib/runtime.py)。

### 4. 派生自定义包，再上传

从仓库根目录复制参考适配器，为新包选择一个 Server 内可用的名称。示例使用 `claude-team`，同时更新 manifest 和适配器的内部标识。用新包的入口和一个新事件地址验证执行。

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
"$adapter/harnessctl" send "$events" '请只回复 OK，不要读写文件。'
tail -f "$events"
```

检查 `result` 后退出 `tail`。ZIP 根目录直接包含 manifest 和入口。下面的命令排除了 Python 字节码缓存，并把会话事件文件留在包外。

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

1. 工作区管理员进入「设置 → 运行框架」，上传 ZIP。压缩包大小上限为 4 MiB。上传后点击「选用并同步」，首次安装也需要这一步。
2. 在线设备在下次心跳时接收版本信息，离线设备上线后同步。在「设备实际版本」核对结果，失败时可点「重新同步」。打开「设备」并启用 `claude-team`。
3. 新建智能体，在管理者或执行者配置中选择该设备和 `claude-team`，再从探索发一条测试消息。在运行详情检查输入受理、正文和结果。
4. 后续修改使用新的 manifest 版本号。上传后可手动选用新版本，也可选择历史版本回退。

[返回 harnessctl 入门](../use/readme.md) · [文件分发与版本回退](../../../platform/harnessService/readme.md)

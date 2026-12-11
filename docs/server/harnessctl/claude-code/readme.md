## 以 Claude Code 为例接入

下面从仓库中的 Claude Code 适配器派生一个工作区自定义包。示例包名是 `claude-team`。请换成自己 Server 中尚未使用的名称。准备一台运行 AgentUse Client 的 Linux 设备，使用设备的执行账号安装和登录 Claude Code，并确认 `claude --version` 和 `python3 --version` 可用。参考适配器要求 Python 3.9 或更新版本。

### 1. 把原生 CLI 接到协议

适配器入口加载包内的通用运行时和 Claude Code 接入代码。给其他代码 CLI 写适配器时，可以保留入口和运行时，替换原生接入部分。 [适配器入口](../../../../harnessctl/harness/claudecode/harnessctl) · [Claude Code 接入实现](../../../../harnessctl/harness/claudecode/lib/claudecode.py)

| 步骤 | Claude Code 的做法 |
| --- | --- |
| 启动与初始化 | 启动 `claude -p --input-format stream-json --output-format stream-json --verbose`，使用 JSONL 标准输入和输出。通过 `initialize` 建立控制通道。 |
| 投递与确认 | 把输入转换成原生 `user` 帧，为每条输入分配原生 UUID。忙时提交 `priority=next`，用 `command_lifecycle.started` 或 `user_message_uuids` 确认补充输入在哪一轮消费，再发布对应的 `accepted`。 |
| 映射消息和结果 | 将 `assistant` 的完整文本输出成 `message`，把流式增量写入日志。将原生 `result` 转成带退出状态、模型和用量的终态事件。 |
| 取消、回复和恢复 | 将 `cancel` 映射成原生中断。用原生控制响应回传交互请求的答案。保存原生会话标识并在需要时用 `--resume` 恢复。 |
| 列出模型 | 从 `initialize` 的成功响应读取 `models`，用每项的 `value` 作为 `init --model` 可接受的 ID。 |

重点验证同一事件地址能继续原生会话，补充输入归到正确的 run，取消后有终态，并且原生启动失败能通过退出状态或结果体现。 [运行时](../../../../harnessctl/harness/claudecode/lib/runtime.py) · [事件契约](../../../../harnessctl/harness/claudecode/EVENT.md) · [Claude Code 适配器及权限说明](../../../../harnessctl/harness/claudecode/README.md)

### 2. 复制参考包并在本机验证

从 AgentUse 仓库根目录运行。修改 manifest 名称和适配器内部标识，让新包使用独立的会话状态。保留包内的入口、`lib/` 和依赖声明。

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

此时状态应为 `idle`，事件文件为空。用已登录的原生 CLI 测试一个简单请求，再读事件文件检查 `accepted`、`message` 和 `result`。如需查询可用模型，可以运行 `"$adapter/harnessctl" models --cwd "$PWD"`。

```sh
printf '%s\n' '请回复 OK，不修改文件。' | "$adapter/harnessctl" send "$events"
tail -f "$events"
```

等待出现 `result` 后用 Ctrl-C 退出 `tail`。需要停止适配器当前执行时，用同一事件地址调用 `"$adapter/harnessctl" cancel "$events"`。

### 3. 打包、上传和试跑

ZIP 根目录直接包含 manifest 和入口。下面的命令排除了 Python 字节码缓存，并把会话事件文件留在包外。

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

1. 工作区管理员进入「设置 → 运行框架」，上传 ZIP。压缩包大小上限为 4 MiB。首次发布会选定上传的版本。
2. 等在线设备同步后，在运行框架页面核对「设备实际版本」。打开「设备」并启用 `claude-team`。
3. 新建智能体，选择该设备和 `claude-team`，再从探索发一条测试消息。在运行详情检查输入受理、正文和结果。
4. 后续修改使用新的 manifest 版本号。上传后可手动选用新版本，也可选择历史版本回退。

[返回 harnessctl 入门](../use/readme.md) · [文件分发与版本回退](../../../platform/harnessService/readme.md)

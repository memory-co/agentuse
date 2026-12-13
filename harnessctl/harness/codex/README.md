# codex harnessctl 适配器

> 当前实现为 harnessctl/3（包版本 0.5.5）。执行前先 init；send 不再接受配置参数，旧版命令协议不兼容。

本目录是完整独立分发包，入口仅加载本目录 lib/。依赖 Linux、Python 3.9+ 标准库以及已安装并配置认证的原生 codex，不依赖父目录、其他适配器或 AgentUse。

```sh
A=/path/to/codex/harnessctl
"$A" models --cwd /path/to/workspace
"$A" usage --cwd /path/to/workspace
"$A" init /tmp/task.jsonl --cwd /path/to/workspace \
  --agents-md /configs/AGENTS.md \
  --skills-dir /skills/common --skills-dir /skills/team
printf '%s' "$prompt" | "$A" send /tmp/task.jsonl
"$A" send /tmp/task.jsonl '补充要求'
"$A" status /tmp/task.jsonl
"$A" reply /tmp/task.jsonl request-id allow
"$A" cancel /tmp/task.jsonl
```

`usage` 使用 app-server 的 `account/rateLimits/read` 读取本机登录账号的额度，优先使用分组数据，按实际窗口时长显示。只输出剩余百分比、额度名称、可选分组和重置时间，不发起对话。

公开命令为 init、send、cancel、status、reply、models、usage、voice。init 绑定 cwd/model 和可选资源，保存快照，不启动原生执行进程、不调用模型、不产生 run；send 只接收事件地址和正文，不接受配置参数，未 init 返回 4。send/reply 省略正文参数时从 UTF-8 stdin 读取。事件文件路径是唯一会话身份；首次发送自动启动，空闲回收后自动恢复原生上下文。无需管理 start、投递策略、session ID 或进程生命周期。cancel 停止当前工作和待处理输入，保留对话历史。

命令协议为 harnessctl/3，见 [完整协议规范](https://github.com/memory-co/agentuse/blob/main/harnessctl/README.md)。问题回复使用统一 question id 到文本/数组的 JSON 对象，适配器转换原生格式。能力和依赖见 manifest.json。运行状态保存在事件文件旁的 .d/，分发包按只读使用。

init 的 --agents-md 保存为私有快照，创建和恢复原生 thread 时以 developerInstructions 注入。--skills-dir 可重复，技能快照在创建 thread 前通过 skills/extraRoots/set 注册，并用 skills/list 确认发现。整个资源目录放在事件地址旁的 .d/resources/，不在 cwd 创建指令文件或技能目录，不改用户全局配置。原生进程重建时重新应用同一快照。

JSONL 完整事件契约见 [EVENT.md](EVENT.md)，机器格式见 [event.schema.json](event.schema.json)。写入前由本包校验，不依赖外部模块。

公共事件包括 accepted、message、request、result、log、pretty.trace 和 thinking.process。前四种可靠落盘，后三种用于展示和诊断。run_id 由本适配器分配 UUID，确认的插话共享当前 run，使用方不能指定。

每个 run 的 result 包含 model（string 或 null），记录原生确认的主执行模型；无法确认或排队后未执行时为 null。status.model 仍表示 init 绑定的配置选择，含义与 result.model 不同。

默认执行权限为自动放行：thread/start 和 thread/resume 均显式设置 approvalPolicy=never、sandbox=danger-full-access，不继承本机较保守的默认值。普通工具执行不进入 reply 链路；同步提问支持 request(kind=question) 和 reply。启用 HARNESSCTL_DEFER_QUESTIONS=1 时，同步提问和带 questions 的异步 agentMessage 都可通过 result.deferred_questions 跨 Run 续答。异步通知没有可供 reply 的 RPC ID，无法延期时保留原文。若原生仍发出显式权限请求，作为例外保留 permission 请求，不擅自吞掉或伪造批准。组织策略拒绝、认证错误和执行失败不会通过自动 reply 绕过。

工具 Shell 使用非 login 模式（allow_login_shell=false），並明確繼承呼叫端環境（shell_environment_policy.inherit=all），避免系統 profile 重設 PATH，導致 session 私有命令無法找到。這些設定僅作用於適配器啟動的原生進程，不修改全域 Codex 或 Shell 設定；建立及恢復 thread 均使用相同設定。適配器只傳遞環境，不感知上層命令的業務含義。


## 设备侧实时语音

manifest 的 commands 声明 voice。Codex CLI 0.177.4 使用 ChatGPT 登录可通过实验性 Realtime v3 WebRTC 接口通话。请在 Client 设备上为启动 harnessctl 的 Python 解释器安装 aiortc（已验证 Python 3.11、aiortc 1.17.2）。仅语音流需要该依赖。设备还需能访问模型媒体服务。

```sh
python3 -m pip install aiortc==1.17.2
"$A" voice list
"$A" voice stream /tmp/task.jsonl
```

Codex 适配器将双方的最终转写和通话结束标记分别以 `voice.transcript`、`voice.drained` 写入事件文件并同步落盘。Client 按事件位置补送转写。通话期间的音频和未完成的增量不写入对话。

voice.task 表示原生委派已受理。`voice-pcm24-v2` 的受理记录包含 `voice_call_id`。Client 从日志按顺序补送任务关联，即使媒体已断开也可继续同步。只有一条待处理输入与原生委派匹配时才绑定该任务。挂断后继续从 events.jsonl 按 run_id 读取 result，后续文字会排队。恢复同一原生会话后若仍无法确认任务结果，会返回 failed 并说明执行结果未知。请先核对任务实际效果，避免重复执行。

stream 通过 stdin/stdout 交换 JSONL。收到 voice.ready 后传入 voice.audio，每帧为 20 ms、24 kHz 单声道 PCM16 小端音频的 Base64 编码。voice.interrupt 请求打断，voice.stop 或 stdin EOF 挂断。Client 与 Server 始终复用原有设备连接，浏览器只访问 Server。详见[语音协议](https://github.com/memory-co/agentuse/blob/main/harnessctl/README.md#22-voice--设备侧实时语音可选)。

## 什么是 harnessctl

`harnessctl` 是 AgentUse Client 和本机代码 CLI 之间的适配协议。Client 调用一个实现 `harnessctl/3` 的可执行入口，适配器负责启动原生 CLI、投递输入、继续会话，并把原生输出转换成统一事件。

`AgentUse Server → 执行设备上的 Client → harnessctl 适配器 → 原生代码 CLI`

Server 负责分发自定义包和派发任务。实际运行、登录配置和原生 CLI 都在执行设备上。AgentUse Client 自带一套 Claude Code、Codex、AGY 和 Pi 适配器。工作区管理员可以上传自己的适配器，用另一种 CLI 或自定义接入行为。

### 接口与会话

事件文件的规范化绝对路径是会话地址。同一个地址会继续同一会话。工作目录、模型、指令和技能在初始化时绑定。需要改变这些配置时使用新的事件地址。

| 命令 | 用途 |
| --- | --- |
| `init EVENTS --cwd DIR` | 创建会话地址并绑定工作目录，可选模型、指令和技能。 |
| `send EVENTS` | 从标准输入读取 UTF-8 正文，也可把正文作为参数传入。 |
| `status EVENTS` | 返回一行 JSON，显示当前状态和待回复请求。 |
| `reply EVENTS REQUEST_ID` | 从标准输入或参数读取对指定请求的回复。 |
| `cancel EVENTS` | 请求停止本轮执行，保留会话供继续使用。 |
| `models --cwd DIR` | 可选命令，查询原生 CLI 可用的模型。 |

Client 从 UTF-8 JSONL 读取执行事件。用 `accepted` 确认输入的运行归属，用 `message` 提供完整正文快照，用 `request` 表达交互请求，用 `result` 表达终态。流式输出可以写到 `log` 等展示事件。上层根据 `result` 判断执行结果。

### 自定义包

一个包至少包含 ZIP 根目录的 `manifest.json` 和可执行入口。manifest 声明包名、版本、协议、支持的平台和依赖。包名在整个 Server 实例内唯一。内置名称及别名已经保留。设备按工作区下载选定的版本，每个发布版本对应一个固定 ZIP。

下一篇介绍如何适配、测试、打包和上传。协议资料列出了完整的输入、事件及退出码，执行框架服务文档说明发布和回退规则。 [Claude Code 接入示例](../claude-code/readme.md) · [harnessctl 协议](../../../../harnessctl/README.md) · [事件格式](../../../../harnessctl/EVENT.md) · [执行框架服务](../../../platform/harnessService/readme.md)

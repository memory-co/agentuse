# harnessctl：五种公共 JSONL 事件

事件只有 **accepted、message、request、result、log** 五种。前四种是关键消息：可靠落盘，不能通过丢日志的方式丢弃；log 只用于展示过程和诊断，可以丢弃、合并或限流。机器契约见 [event.schema.json](event.schema.json)。每个独立适配器包携带相同文档、Schema 和标准库校验器，所有写入均校验。

## 1. 公共字段和可靠性

每个完整行是一个 UTF-8 JSON 对象，以换行结束。字符串里的换行转义为 `\n`。文件只追加，按完整行数推进游标；半行等待后续数据。

| 字段 | 类型 | 说明 |
|---|---|---|
| type | string | 仅允许五种公共类型 |
| ts | string | UTC RFC 3339，`Z` 或 `+00:00`，可带小数秒；按行序消费，不依赖时间唯一性 |
| run_id | UUID string | 适配器分配的一次交互身份；只有不属于具体交互的 log 可以为 null |

关键消息先校验、再加锁追加并 flush/fsync；accepted 完成落盘后 send 才返回成功。log 不要求 fsync，其写入或校验失败不影响执行、请求状态或结果。关键写入失败不能当作成功返回。文件系统故障和进程崩溃仍不具备跨进程事务或恰好一次保证。

丢弃全部 log 后，仍须能还原用户输入、agent 完整正文、请求状态和每条输入的最终结果。流式片段不能是正文唯一来源，终态必须将仍在内存中的完整正文写成 message。致命错误必须体现在 result，不能只写 error 级日志。

当前 Schema 是写入白名单：未知类型、额外顶层字段、错误枚举/类型、非有限数字均拒绝写入。native 原生报文只能放在 log.data 等诊断数据内；关键消息不携带原生 session/thread ID 或控制报文。读取方可忽略后续版本中的未知字段。

## 2. run_id、input_id 和交互归属

事件文件的规范绝对路径仍是唯一会话地址；run_id 不是另一个 session ID，也不是命令参数，由适配器使用 UUID 分配，使用方不能指定。

- 一次新的交互分配新 run_id；确认插入当前交互的补充输入沿用当前 run_id。
- 适配器内部排到下一次交互的输入使用新的 run_id。多个已受理的交互可以在文件中交错出现，不能按物理连续行切分 run。
- Codex 的运行中输入先等待原生插话回执，确认后才公开 accepted 的归属；若原生报告当前轮刚结束，则内部改为下一次交互并分配新 run_id。公布后不再修改该 input_id 的 run_id。
- Claude Code 忙时直接通过 stream-json 提交 priority=next 输入，在工具轮次之间消费。以 command_lifecycle.started 或 assistant/result 的 user_message_uuids 确认归属后才写 accepted；user replay 本身不算消费证据。当前轮结束后才被消费的输入使用新 UUID。已验证后端 2.1.316。
- input_id 标识一条已受理输入，由适配器分配。一个 run 可以包含初始输入和多条补充输入。result.input_ids 明确列出本次结果覆盖的输入。
- 每条 accepted 输入最终由一个 result 覆盖；同一 run 的输入归并到同一个结果。取消尚未开始的交互也产生 cancelled 结果。run 可能在原生启动前失败，不虚报执行过模型。

send 等待本机受理和必要的原生消费回执；Claude 插话可能等待当前工具结束，到消费边界才确认 run_id，不主动等待模型完成。等待期间 status、reply、cancel 仍可用。控制回执或 IPC 超时时，结果可能不确定，调用方应读取文件；不能根据一次超时盲目重发。

## 3. accepted：已受理输入，关键

必填字段：run_id、input_id（非空 string）、text（非空 string），以及 type、ts。text 原样保存完整输入，支持多行和特殊字符；它不是可丢日志。

```json
{"type":"accepted","ts":"2026-11-01T12:00:00Z","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"in-1","text":"修复测试"}
```

确认中途补充进入同一次交互：

```json
{"type":"accepted","ts":"2026-11-01T12:00:05Z","run_id":"550e8400-e29b-41d4-a716-446655440000","input_id":"in-2","text":"先别跑集成测试"}
```

accepted 表示适配器已承担处理责任，不保证模型已经遵循输入内容。run_id 是适配器确认的交互归属，不要求使用方解析原生 turn ID。

## 4. message：完整 agent 正文，关键

必填字段：run_id、message_id（非空 string）、text（string，可为空）。message_id 是正文关联标识，不是会话或运行身份。

```json
{"type":"message","ts":"2026-11-01T12:00:10Z","run_id":"550e8400-e29b-41d4-a716-446655440000","message_id":"msg-1","text":"已修复单元测试，没有运行集成测试。"}
```

同一 message_id 的后续 message 是完整替换快照，读取方按 ID 更新正文，不能再次拼接。流式增量只用于实时展示；即使这些 log 全部丢失，仍可用 message 恢复完整正文。仅有流式输出的后端，也由适配器在交互结束前汇总为完整快照。

一段交互可以有多条完整消息。result.output 为最终输出快照，不应再次作为新对话正文追加，避免重复显示。

## 5. request：待回复请求及状态，关键

每个 request 都是完整快照，按 request_id 更新。必填公共字段：run_id、request_id（非空 string）、state、kind、message（string）。

| 字段 | 取值 |
|---|---|
| state | pending、replied、expired |
| kind | permission、question |

### 权限请求

pending 不带 answer/reason：

```json
{"type":"request","ts":"2026-11-01T12:00:01Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-1","state":"pending","kind":"permission","message":"执行 npm test？"}
```

replied 必须带 answer=allow/deny：

```json
{"type":"request","ts":"2026-11-01T12:00:02Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-1","state":"replied","kind":"permission","message":"执行 npm test？","answer":"deny"}
```

expired 必须带非空 reason，不能再回复：

```json
{"type":"request","ts":"2026-11-01T12:00:03Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-1","state":"expired","kind":"permission","message":"执行 npm test？","reason":"cancelled"}
```

### 问题请求

所有状态都必须带 questions，至少一项。每项包含 id（非空 string）、text、header（string）、multiple（boolean）、options（array）。每个选项严格包含 label 和 description 两个 string；无预设选项时使用空数组。

```json
{"type":"request","ts":"2026-11-01T12:00:01Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-2","state":"pending","kind":"question","message":"选择语言","questions":[{"id":"q1","text":"使用什么语言？","header":"语言","multiple":false,"options":[]}]}
```

replied 的 answer 是 question id 到非空文本或非空文本数组的 JSON 对象。命令验证必须完整回答所有问题；非多选问题只能提供一个答案。适配器负责转换原生格式。

```json
{"type":"request","ts":"2026-11-01T12:00:02Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-2","state":"replied","kind":"question","message":"选择语言","questions":[{"id":"q1","text":"使用什么语言？","header":"语言","multiple":false,"options":[]}],"answer":{"q1":"Go"}}
```

```json
{"type":"request","ts":"2026-11-01T12:00:03Z","run_id":"550e8400-e29b-41d4-a716-446655440000","request_id":"req-2","state":"expired","kind":"question","message":"选择语言","questions":[{"id":"q1","text":"使用什么语言？","header":"语言","multiple":false,"options":[]}],"reason":"runtime_lost"}
```

replied 说明答案已写向原生连接，不保证工具已执行。执行结束、取消或失联会过期待回复请求，必须在 result 前记录请求终态，不能只写日志。原生请求标识不直接复用为公共 request_id。

## 6. result：交互终态与计量，关键

除 model 为兼容旧事件允许缺省外，以下字段全部必填；0.4.1 起的内置适配器始终返回 model：

| 字段 | 类型/取值 |
|---|---|
| run_id | UUID string |
| input_ids | 非空、无重复的 string 数组；均属于此 run |
| status | completed、cancelled、failed |
| output | string；完整输出汇总，可为空 |
| model | 非空 string 或 null；原生回报的本次主执行模型，未知或排队后未执行时为 null |
| usage | object 或 null；统一为 input_tokens、output_tokens、cache_read_tokens、cache_write_tokens 非负整数，未知时为 null。input_tokens 包含缓存输入计量 |
| cost_usd | 非负有限 number 或 null |
| error | failed 时为非空 string；其余状态必须为 null |

```json
{"type":"result","ts":"2026-11-01T12:00:11Z","run_id":"550e8400-e29b-41d4-a716-446655440000","input_ids":["in-1","in-2"],"status":"completed","output":"已修复单元测试，没有运行集成测试。","model":"gpt-6","usage":{"input_tokens":120,"output_tokens":20},"cost_usd":0.001,"error":null}
```

```json
{"type":"result","ts":"2026-11-01T12:00:11Z","run_id":"550e8400-e29b-41d4-a716-446655440000","input_ids":["in-1"],"status":"cancelled","output":"","model":null,"usage":null,"cost_usd":null,"error":null}
```

```json
{"type":"result","ts":"2026-11-01T12:00:11Z","run_id":"550e8400-e29b-41d4-a716-446655440000","input_ids":["in-1"],"status":"failed","output":"","model":null,"usage":null,"cost_usd":null,"error":"原生执行进程失联"}
```

model 优先使用本 run 的原生主回复或模型重路由信息，否则使用原生会话确认的模型；不使用 init 的 --model 别名猜测。若主执行切换模型，返回最后确认的主模型，不汇总子 Agent 的模型或表示按模型拆分的计费。正常取消和失败结果保留已确认模型；失联恢复仅在状态快照能确认同一 run 时沿用，其他情况为 null。读取旧事件时缺少 model 按未知处理。

结束一条工具调用、收到中断控制回执或回收空闲进程，都不是 result。只有交互终态才产生结果，不能靠日志判断是否完成。未知计量保持 null，不能当作零。

进程异常失联时，适配器读取关键事件，按 run_id 找出仍未有结果的已受理输入，记录失败结果，不自动重放。日志缺失不影响此判断。原生副作用、事件落盘、状态快照和 IPC 回复不是事务，异常窗口可能存在结果不确定性；不能据此盲目重发。

## 7. log：可丢过程与诊断

必填字段：run_id（UUID string 或 null）、topic（非空 string）、level（debug/info/warning/error）、message（string）、data（object 或 null）。topic 是开放诊断标签，不再形成一套上层必须识别的事件枚举。

```json
{"type":"log","ts":"2026-11-01T12:00:04Z","run_id":"550e8400-e29b-41d4-a716-446655440000","topic":"text.delta","level":"debug","message":"","data":{"data_text":"检查中","message_id":"msg-1"}}
```

```json
{"type":"log","ts":"2026-11-01T12:00:12Z","run_id":null,"topic":"runtime.stopped","level":"debug","message":"","data":{"reason":"idle"}}
```

流式增量、工具进度、计划、原生投递回执、重试和运行进程生命周期都可放入日志。native 帧只作 data 内的诊断信息。error 级日志不是失败终态；权限请求、正文和致命错误不能只存在于 log。

## 8. 过程日志映射与分组

适配器把原生事件映射为 `log`，用 `topic` 标识用途。结构化字段由适配器从原生事件取值。有原生帧可记录时，在 `data.native` 原样保留。以下规则只用于执行过程，关键正文、请求、结果与计量仍使用第 3 至 6 节的事件。

### 8.1 日志类别与聚合键

| 类别 | `topic` 和 `data` | 聚合键 | 写入和消费规则 |
|---|---|---|---|
| 正文增量 | `text.delta`，`message_id` 和 `data_text` | `(run_id, message_id)` | 按行序追加可见正文的增量，收到同 ID 的 `message` 后用完整快照替换。原生一段公开正文结束时写 `message`，使随后的工具事件能进入新组。 |
| 工具调用 | `tool.started` / `tool.finished`，`activity` | 单次调用用 `(run_id, activity.tool_call_id)`，组用 `(run_id, activity.group_id)` | 每条日志携带完整的调用摘要。同一调用更新同一项，多个调用可展开为一组。 |
| 上下文压缩 | `context.compaction`，`compaction` | `(run_id, compaction.compaction_id)` | 对同一次压缩更新状态，单独显示一项，有正文时按事件行序穿插。 |
| 执行计划 | `plan`，`steps` 为 `{text, status}` 的数组 | `(run_id, topic)` | 写当前主计划的完整快照。读取方以最新快照替换之前的计划。步骤状态为 `pending`、`in_progress`、`completed` 或 `unknown`。 |
| 计量预览 | `usage`，`usage` 为用量对象或 `null` | `(run_id, topic)` | 写当前 run 的用量快照，字段含义与 `result.usage` 一致。读取方取最新快照，结算时使用 `result.usage`。 |
| 诊断 | 其他 `topic`，例如 `native.error`、`input.observed`、`runtime.stopped` | 原始事件游标 | 保留原始记录。可按 `run_id` 和 `topic` 筛选，`run_id: null` 的记录属于运行时。 |

同一个文件可以交错写入不同 run 的日志，聚合时以 `run_id` 隔离。适配器只映射有原生证据的类别，未知 `topic` 和缺少结构化字段的旧工具日志仍可作为诊断查看。`result.output` 是结果快照，正文以 `message` 展示一次。

### 8.2 工具调用摘要

`tool.started` 和 `tool.finished` 为同一调用的状态快照。采用本映射的适配器在这两个 `topic` 中写非空 `run_id` 和 `data.activity`。

| `activity` 字段 | 类型与取值 | 来源 |
|---|---|---|
| `tool_call_id` | 必填，非空 string | 原生调用 ID，在一个 run 内稳定且唯一。原生 ID 的作用域更小时，由适配器拼入稳定的原生作用域。 |
| `group_id` | 必填，非空 string | 适配器在该 run 第一次写入组内调用时分配，在同一个 run 内每个组的 ID 唯一。 |
| `tool_name` | 可选，非空 string | 原生工具名或类型，缺失时省略。 |
| `action` | 必填，`command`、`read`、`edit`、`search`、`tool` | 取原生显式类型或已知内置工具名，未知工具用 `tool`。 |
| `title` | 必填，非空 string | 优先使用本次调用的原生标题或描述，再取目标、命令预览、工具名，最后用 `Tool`。 |
| `status` | 必填，`pending`、`running`、`completed`、`failed`、`interrupted`、`unknown` | 取原生状态或该事件明确的阶段。 |
| `target`、`command_preview` | 可选，非空 string | 从结构化输入取路径、查询或命令的单行预览。 |
| `exit_code` | 可选，integer | 原生明确回报的进程退出码。 |

`title`、`target` 和 `command_preview` 去掉首尾空白，折叠为单行，最多各 200 个 Unicode 码点。完整命令、工具参数与输出可随原始事件查看。`action` 与状态取自原生事实，标题、命令文本和 stdout 只作展示。比如带 `grep` 的 Bash 命令仍是 `command`。

第一次看到调用时保存 `tool_call_id`、`group_id` 和摘要。原生非终态更新继续用 `tool.started`（`pending`、`running` 或 `unknown`），原生结束事件用 `tool.finished`（`completed`、`failed`、`interrupted` 或 `unknown`）。后续快照合并新报出的字段，沿用未更新的描述和原来的分组。收到结束后忽略重复的非终态更新。原生结束帧缺少状态证据且其定义只表示生命周期结束时，写 `unknown`。只提供结束帧的原生调用有稳定 ID 时，以该帧开项。缺少可关联的调用 ID 时写诊断日志。

以下是同一次调用的两条 JSONL 记录，每个示例省略可选的 `data.native`。

```json
{"type":"log","ts":"2026-11-01T12:00:01Z","run_id":"550e8400-e29b-41d4-a716-446655440000","topic":"tool.started","level":"debug","message":"","data":{"activity":{"tool_call_id":"toolu_1","group_id":"group-1","tool_name":"Bash","action":"command","title":"Run unit tests","status":"running","command_preview":"npm test"}}}
```

```json
{"type":"log","ts":"2026-11-01T12:00:06Z","run_id":"550e8400-e29b-41d4-a716-446655440000","topic":"tool.finished","level":"debug","message":"","data":{"activity":{"tool_call_id":"toolu_1","group_id":"group-1","tool_name":"Bash","action":"command","title":"Run unit tests","status":"failed","command_preview":"npm test"}}}
```

### 8.3 适配器字段映射

| 适配器 | 原生事件和调用 ID | 操作、标题和状态 |
|---|---|---|
| Claude Code | `type=assistant` 帧的 `message.content[i]` 中，`tool_use.id` 对应 `type=user` 帧 `message.content[j]` 中的 `tool_result.tool_use_id`。逐个读取匹配的 block。 | `name` 为工具名。`Bash` → `command`，`Read` → `read`，`Edit`、`MultiEdit`、`Write` → `edit`，`Grep`、`Glob`、`WebSearch` → `search`。标题优先取该 `tool_use` block 的 `input.description`，路径或命令取 `input.file_path` / `input.command`。开始为 `running`，有效 `tool_result` 的 `is_error=true` 为 `failed`，`false` 或按原生约定省略为 `completed`。结束帧沿用开始帧的标题。 |
| Codex | `item/started` 和 `item/completed` 的 `params.item.id`。 | `commandExecution` → `command`，取 `item.command`，可用时取 `item.exitCode`；`fileChange` → `edit`，取 `item.changes[0].path`（若有）；`mcpToolCall` → `tool`，用 `item.tool` 作工具名，`item.server` 和 `item.tool` 可组成标题；`webSearch` → `search`，取 `item.query`。`inProgress` → `running`，`completed` → `completed`，`failed` / `declined` → `failed`。搜索项按原生 `item/completed` 报告完成，无明确含义的其他缺省结束状态写 `unknown`。 |
| Pi | `tool_execution_start` 和 `tool_execution_end` 的 `toolCallId`。 | `toolName` 为工具名，内置 `bash` → `command`，`read` → `read`，`edit` / `write` → `edit`，有相应字段时取 `args.command` / `args.path`。开始为 `running`，结束按 `isError` 的 `true` / `false` 写 `failed` / `completed`，缺省为 `unknown`。 |
| AGY / ACP | `session/update` 的 `params.update` 中，`sessionUpdate=tool_call` / `tool_call_update` 用 `toolCallId` 关联。 | `title` 优先，原生提供 `name` 时作为工具名，有位置时取 `locations[0].path`。`kind` 为 `execute` / `read` / `edit` / `search` 时分别映射 `command` / `read` / `edit` / `search`。初始默认 `pending`，`in_progress` → `running`，`completed` / `failed` 直接对应。更新可只带 ID 和变化字段，合并成完整快照后再写。 |

上下文压缩写 `topic=context.compaction`，带所属 `run_id` 和 `data.compaction`。`compaction` 包含非空 `compaction_id` 和 `status`（`running`、`completed`、`failed` 或 `interrupted`）。用同一个 ID 写开始和结束，只收到明确结束时可直接写终态。

| 适配器 | 原生压缩信号 |
|---|---|
| Claude Code | `type=system` 且 `subtype=compact_boundary` 时分配 ID 并写 `completed`。 |
| Codex | `params.item.type=contextCompaction`，使用 `item.id`。`item/started` → `running`，`item/completed` → `completed`。 |
| Pi | `compaction_start` → `running`，`compaction_end` 沿用为这次压缩分配的 ID。`aborted=true` → `interrupted`，有 `errorMessage` → `failed`，有 `result` → `completed`。 |
| AGY / ACP | 暂无已确认的映射。 |

原生字段可对照 [Claude Agent SDK 参考](https://platform.claude.com/docs/en/agent-sdk/typescript)、[Codex app-server v0.165.0](https://github.com/openai/codex/blob/rust-v0.165.0/codex-rs/app-server-protocol/schema/json/v2/ItemCompletedNotification.json)、[Pi 1.6.0 事件定义](https://github.com/earendil-works/pi/blob/v1.6.0/packages/coding-agent/src/core/agent-session.ts) 和 [ACP 工具调用](https://agentclientprotocol.com/protocol/tool-calls)。

```json
{"type":"log","ts":"2026-11-01T12:00:09Z","run_id":"550e8400-e29b-41d4-a716-446655440000","topic":"context.compaction","level":"info","message":"","data":{"compaction":{"compaction_id":"compact-1","status":"completed"}}}
```

### 8.4 分配 `group_id`

适配器按各 run 的事件写入顺序处理分组。每个 run 保存当前组及已见工具调用到组的映射。

1. **开组。** 遇到新的 `tool_call_id` 时，沿用当前组。没有当前组时分配新 `group_id`，从这条调用开始。每组最多 12 个不同的调用 ID，第 13 个开启下一组。同组可以同时包含读取、编辑和命令。
2. **分段。** 确认一条新的输入（`accepted.input_id`）、某个 `message_id` 第一次写出非空白的 `message.text`、某个 `request_id` 首次写 `pending`，或者某个 `compaction_id` 第一次出现时，清空当前组。下一次新工具调用才开新组，所以连续边界不会产生空组。同一正文的后续快照、请求或压缩的状态更新、增量、计划和计量日志不触发分组。
3. **回填。** 已见 `tool_call_id` 的更新始终携带原来的 `group_id`，包括在正文之后才结束的并行调用。边界只改变后续新调用的归属。适配器按原生调用归属路由，不能因新 run 开始就把旧调用迁入新 run。
4. **结束。** `result` 结束该 run 的分组。已观察到的 `pending` 或 `running` 调用若未收到终态，显示未知结局。`log` 可丢弃，单独收到一条结束快照也可以按其 `group_id` 和 `tool_call_id` 呈现。

组默认折叠，显示操作类别、观察到的去重调用数以及运行或失败状态。展开后按首次观察到的顺序列出每次调用的 `title`、状态和可用的预览，还可查看这次调用对应的原始日志。类别和图标由界面根据 `action` 生成，调用标题保留原始描述。组以首次收到该 `group_id` 的事件定位，后续更新留在原位。

一个 run 写入以下事件时，最终看到三个可展开的工具组，中间穿插正文和压缩事件。

| 写入顺序 | 归组与展示 |
|---|---|
| `Read README.md` 开始、`npm test` 开始、`Read README.md` 结束 | 两个调用写 `group-1`，第一组折叠显示「读取 1 项 · 命令 1 项」。 |
| `message`「我已经找到问题，开始修改。」 | 正文单独显示，后续新调用进入新组。 |
| `npm test` 结束，`Edit test.js` 开始并结束 | `npm test` 回填 `group-1`，编辑调用写入 `group-2`。 |
| 同一压缩的 `running` 和 `completed` 日志 | 显示一条更新为「上下文已压缩」的记录。 |
| 运行 `npm test -- test.js`，随后写最终 `message` 和 `result` | 验证命令写入 `group-3`，最终正文展示一次。 |

若两段正文之间连续写入 25 个新调用，按首次出现顺序写成 12、12、1 三组。调用的多次状态更新不增加组大小。

## 9. 写入和测试边界

独立包内的校验器在写入前验证公共契约，拒绝旧事件类型和额外字段。关键消息写入失败不得作为受理成功处理；日志校验、写入失败可以丢弃。读取方忽略 log 后仍可按 accepted、message、request、result 重建业务视图。

关键事件不承诺复制原生隐藏推理，也不依赖原生内部 turn ID。原生只提供增量时，适配器负责生成完整 message。异常退出可能丢失尚未完成、尚未可靠写入的正文片段，必须记录失败而不是声称成功；文件系统故障时无法承诺错误事件一定可落盘。

测试覆盖五种类型的 Schema、示例、两个独立分发包一致性、插话归属竞态、日志全部丢弃、正文流式汇总、关键状态恢复和非法事件拒写。

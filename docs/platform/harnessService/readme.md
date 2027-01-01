## harnessService · 执行框架服务

内置框架跟随 Client 发版。执行框架服务管理工作区自定义框架的上传、版本选择和设备分发。

[![内置框架随 Client 发布，自定义框架由工作区上传并经 fileService 分发。新会话使用选定版本，已有会话沿用本机保存的原 revision。](./distribution.svg)](./distribution.svg)

### 1. 内置框架

构建时把 Codex、Claude Code、AGY 和 Pi 的适配器 ZIP 编入 Client。Client 启动时把当前内置包释放到本机，探测入口及原生 CLI 依赖。设备向 Server 报告框架名称和可用性。内置包的版本随 Client 二进制确定，Server 的框架目录和 fileService 都只接收工作区自定义包。

升级 Client 后，新会话使用新版内置包。原有会话使用本机保存的 `revision` 续接，旧包留在本机缓存。Codex、Claude Code、Pi 等原生 CLI 和登录凭据仍由设备本机管理。[Client 内置包加载](../../../client/internal/service/harness/builtin.go) · [harnessctl 协议](../harnessctl/readme.md)

### 2. 工作区自定义框架

1. 管理员在「设置 → 运行框架」上传 ZIP，服务校验 manifest、入口、平台和包结构。每个包限 4 MiB。**框架名称在同一个 Server 实例内全局唯一**，数据库以名称建立唯一索引。工作区 A 注册 `abc` 后，工作区 B 上传 `abc` 返回 HTTP 409。内置名称和别名同样保留，例如 `claude` 和 `claudecode`。
2. 框架、版本历史和选择都归属上传的工作区。每个版本固定对应一个 ZIP，File 服务保留不可覆盖的归档，逻辑地址如 `harness/abc/1.2.0.zip`。重复上传同一版本的相同字节复用原记录。相同版本内容不同时返回冲突。上传只归档，包括首个版本。管理员点击「选用并同步」才会将该版本设为工作区默认版本。[文件服务](../fileService/readme.md)
3. Server 在设备上线后的首次心跳响应中附上工作区已选版本。管理员选用、回退或点击「重新同步」时，当前工作区的在线设备在下一次心跳响应中接收最新选择，离线设备重连时补齐。连续操作合并为最新选择。平时 Client 不轮询目录，Server 也不在普通心跳中查询目录。设备只在缺少对应缓存时建立短时 WebSocket 下载包。Server 根据设备身份授权目录及具体版本。Client 校验 SHA-256、大小和归档结构，再将包原子写入本机缓存。缓存隔离键由认证的 Server ID、工作区和框架 ID 生成，包内容按 `revision` 定位。设备即使同时连接两个各自发布了 `abc` 的 Server，也会分别使用各自的包。[Client 同步](../../../client/internal/service/run/harness_packages.go)
4. 管理员可在同一页面选用历史版本。设备探测并报告选定版本后，新会话才使用该版本。原有会话按本机记录的缓存键和 `revision` 续接。设备同步失败时仍可上线，管理页报告设备实际版本。排除故障后在选定版本旁点击「重新同步」即可重试。离线调试可通过 `agentuse harness list --install ./adapter.zip` 明确导入本机包。[设备服务](../clientService/readme.md)

### 3. 数据库与接口

| 记录 | 关键字段 | 职责 |
| --- | --- | --- |
| [`harnesses`](../../../server/internal/database/models/harnesses.go) | `id`、`namespace`、`name`、`default_version_id` | 工作区归属、全局唯一名称和当前选定版本 |
| [`harness_versions`](../../../server/internal/database/models/harnesses.go) | `id`、`harness_id`、`version`、`revision`、`file_use_id` | 固定一个自定义 ZIP 的内容和元数据 |
| [`node_harnesses`](../../../server/internal/database/models/device_harnesses.go) | `device_id`、`harness`、`available`、`id` | 记录设备探测结果和执行器授权标识，自定义框架额外记录实际版本和 `harness_revision` |

浏览器接口使用 `/apis/agentuse.net/v1/namespaces/{namespace}` 前缀。

| 请求 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/harnesses/catalog` | 查看当前工作区自定义目录、历史版本和选定版本 |
| POST | `/harnesses/catalog` | 管理员通过 multipart 字段 `file` 上传自定义 ZIP |
| PUT | `/harnesses/catalog/{id}/selection` | 管理员通过 `version_id` 选用、回退或重新同步当前版本 |
| GET | `/harnesses/versions/{version_id}/archive` | 当前工作区的成员下载固定版本 |

设备从心跳响应的 `harness_packages` 读取选定版本，通过 `harness_package` 的 `download` 操作下载缺少的 ZIP，普通设备心跳同时上报内置和自定义框架的可用性。[Server API](../../server/api.md)

### 4. 上线

先升级 Server，再升级 Client。已选版本保留。旧 Client 仍会定时请求目录，升级 Client 后停止轮询。

[智能体服务](../agentService/readme.md) · [执行服务](../runService/readme.md) · [harnessctl](../harnessctl/readme.md)

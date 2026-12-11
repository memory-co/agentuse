## harnessService · 执行框架服务

**设计方案。** AgentUse Server 负责执行框架包的发布、版本选择和分发。Client 连接 Server 后按版本下载安装，并将实际安装和探测结果上报给设备服务。设置中的「执行器」改为「运行框架」，统一显示内置包和工作区自定义包的版本历史。

框架包包含 `manifest.json`、`harnessctl` 入口和适配代码。Codex、Claude Code、Pi 等原生 CLI 及其认证仍由设备本机配置。命令和事件继续遵循 [harnessctl 协议](../harnessctl/readme.md)。

### 1. 从发布包到设备

[![Server 启动导入内置包，工作区管理员上传自定义包。执行框架服务登记版本并交由文件服务存储。设备认证后下载、校验、安装并上报实际版本。回退后的版本用于新会话，原有会话沿用固定版本。](./distribution.svg)](./distribution.svg)

1. **构建与导入。** Server 构建产物内嵌确定性生成的 ZIP 包。Server 启动时，数据库与 fileService 就绪后校验 manifest 和归档摘要，再补齐缺失的内置版本。当前发布脚本生成 `.tar.gz`，ZIP 是此方案的 Server 分发格式。上线前可从历史发布包补录需要回退的版本。[打包脚本](../../../harnessctl/package.py)
2. **登记与存储。** 工作区管理员上传自定义 ZIP 后，服务验证框架名称、版本、协议、平台、入口和包结构。文件服务保存完整归档，版本记录引用固定的 `file_use.id`。内置包在 Server 实例级保存一份，自定义包归属上传它的工作区。
3. **认证与下载。** Client 二进制移除内置适配器包。Client 先用设备凭据建立受信连接，由 Server 根据设备身份确定工作区，再获取该设备可用的版本清单和归档下载授权。清单包含包版本、平台、大小和 SHA-256。下载授权绑定设备、工作区和具体版本，下载可以在连接中断后重新申请。
4. **安装与上报。** Client 校验归档大小和 SHA-256，在临时目录检查归档路径和 manifest，再原子安装到按 `revision` 寻址的本机缓存。Client 探测入口与原生 CLI 依赖，成功后上报版本、`harness_revision` 和可用性。安装失败时，设备仍可在线，已有会话可继续使用原缓存。新派发以目标版本的设备探测结果为准。[设备服务](../deviceService/readme.md)

上传端和安装端都检查解包边界、入口和解包后的大小。自定义包会在执行设备上运行，安装权限沿用工作区和设备的管理授权。多 Server 或多工作区接入时，每个接入独立记录其授权与版本选择，本机可以复用字节相同的已校验缓存。

### 2. 目录、版本与存储

| 记录 | 关键字段 | 职责 |
| --- | --- | --- |
| 框架目录 `harnesses` | `id`、范围、名称、来源 | 区分实例级内置目录与工作区自定义目录。使用框架 ID 建立引用，同名包按来源和作用域区分 |
| 发布版本 `harness_versions` | `id`、`harness_id`、发布版本、manifest、`file_use_id` | 保存协议与平台要求，固定一份不可覆盖的归档 |
| 工作区版本选择 | `workspace_id`、`harness_id`、`selected_version_id` | 指定该工作区新会话所用的版本 |
| 设备探测结果 `device_harnesses` | `device_id`、框架、`harness_revision`、可用状态 | 记录设备实际上报的框架和版本 |

每个发布版本有自己的逻辑路径，例如 `harness/codex/0.4.4.zip`。fileService 内部使用相对路径，可用 `scope_kind=harness` 和框架 ID 定位文件树。内置包采用专用的实例存储范围，通过框架服务授权访问。工作区自定义包沿用现有文件隔离和配额。物理位置由 fileService 决定，可使用持久化本地存储、OSS 或 S3。[文件服务](../fileService/readme.md)

同一框架、同一发布版本和平台的归档身份固定。启动导入遇到相同 SHA-256 时复用现有记录，遇到不同摘要时报告冲突并保留原版本。导入支持并发重试，管理员的版本选择只在首次配置或显式切换时写入。可回退版本及仍被会话引用的版本继续持有 `file_use` 引用，归档随数据库和实际文件存储一起备份。

manifest 的发布版本用于显示，归档 SHA-256 用于校验下载，设备的 `harness_revision` 用于定位本机会话所绑定的适配器内容。三个值各自独立。[Client 版本计算](../../../client/internal/service/harness/service.go#L62)

### 3. 选定版本、回退与离线

设置页同时显示**选定版本**和**设备实际版本**。回退时管理员选择一个历史版本，Client 同步、验证并上报后，新会话才使用该版本。正在执行和需要续接的会话按已记录的 `revision` 使用原包。原生 CLI 仍需满足该包的依赖。Client 已有按 `revision` 查找历史安装的恢复逻辑。[Client 会话恢复](../../../client/internal/service/harness/recovery.go#L38)

联网运行的版本由当前 Server 和工作区授权。离线时可以使用已下载的框架包，也可以手动导入本地包用于未注册的调试。全新 Client 需要首次同步或手动导入后才能运行框架。[本机调试入口](../../../test/e2e/session/ledger_test.go#L266)

### 4. 上线顺序

1. 先发布 Server，完成内置包导入、版本历史、自定义包上传和设备下载授权。核对可见的历史版本以及 Server 文件存储的持久性。
2. 再发布移除内置包的 Client，验证空缓存设备能够完成首次连接、下载、安装、探测与上报。保留已有会话用到的本机缓存。
3. 管理页以设备上报作为版本切换成功的依据，并提供历史版本下载、选择和回退入口。验证回退后新会话采用选定版本，原有会话仍能按其 `revision` 续接。

[智能体服务](../agentService/readme.md) · [执行服务](../runService/readme.md) · [harnessctl 协议](../harnessctl/readme.md)

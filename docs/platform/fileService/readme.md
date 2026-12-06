## fileService · 文件服务

同一张截图可以从不同路径被使用，同一路径下的报告也可能每天更新。文件服务把**存了什么**和**哪里在用、用的是哪个版本**分开。物理内容按 SHA-256 去重。每个业务路径独立记录版本，消息能一直打开当时发出的那一版。

### 存储抽象

Server 默认使用本地存储，也可以配置阿里云 OSS。沿用现有 [fileService 存储接口](../../../server/internal/service/file/service.go) 的读、写和删除能力，通过 [OSS 适配器](../../../server/internal/service/file/oss.go) 接入。现有 [S3 后端](../../../server/internal/service/file/s3.go) 可沿用。

所有后端使用统一的相对对象键，例如 `blobs/sha256/3a/<sha256>`。本地以配置的存储目录为根，OSS 以配置的 Bucket 和前缀为根。业务路径从数据库读取。切换后端时，先按对象键复制并校验内容，再切换 Server 配置。

### 两张表

一个 [`file`](../../../server/internal/database/models/file.go) 可以对应多个 [`file_use`](../../../server/internal/database/models/file_use.go)。

| 表 | 字段 | 含义 |
| --- | --- | --- |
| `file` | `sha256` | 主键，Server 根据完整字节计算的 64 字符小写十六进制摘要 |
| `file` | `storage_path` | 唯一的存储对象键，由当前后端解析到磁盘或 Bucket |
| `file_use` | `id` | 主键，标识一条固定的路径版本 |
| `file_use` | `workspace_id`、`scope_kind`、`scope_id` | 界定业务文件树，例如某个工作区下的一条会话 |
| `file_use` | `path`、`path_hash`、`version` | 规范相对路径、用于索引的路径摘要、从 1 起递增的版本号 |
| `file_use` | `file_sha256` | 外键，指向 `file.sha256`。删除路径的记录用空值，其他记录必须指向现有物理文件 |
| `file_use` | `filename`、`content_type`、`size_bytes` | 文件名、类型和大小，用于展示、下载和配额 |
| `file_use` | `created_at`、`created_by`、`source`、`device_id`、`run_id` | 版本来源。设备和 Run 字段仅在适用时填写 |

路径版本的唯一键为 `(workspace_id, scope_kind, scope_id, path_hash, version)`。按同一个键读取时也核对完整 `path`。给 `file_sha256` 加索引，便于检查内容还有哪些引用。路径沿用现有相对路径校验，禁止绝对路径和越出业务目录。

### 路径、版本与引用

以同一条会话为例，A 和 B 代表两份不同内容的 SHA-256。

| 业务路径 | 版本 | 物理内容 |
| --- | --- | --- |
| `reports/result.md` | 1 | A |
| `reports/result.md` | 2 | B |
| `exports/result-copy.md` | 1 | A |

物理存储只有 A 和 B 两份内容。文件树里的 `reports/result.md` 打开版本 2。此前发送了版本 1 的消息，通过当时的 `file_use.id` 打开 A。资产里的会话制品同样固定到一个版本，并沿用源会话的读取权限。

- **写入路径。** 首次写入产生版本 1，同一路径再次写入追加版本。并发写入由数据库事务和唯一约束分配版本。按预期版本保存时，若已有更新则返回冲突，调用方可以先读取最新版本。
- **上传附件。** 批量上传中用于避开重名的路径继续可以分配独立文件名。明确写入同一逻辑路径时，才追加该路径的版本。
- **删除路径。** 追加一条无内容的版本记录，文件树隐藏该路径。再次创建沿用原版本序列。消息引用的历史版本在其有效期内仍可按原 ID 读取。

### 读写与权限

写入先流式计算摘要和大小、检查业务权限与配额，再按摘要创建对象或复用已完整写入的对象，最后在同一数据库事务中登记 `file` 和 `file_use`。数据库提交失败留下的对象交给回收流程。同摘要的发布和回收共享跨进程锁，回收前在锁内重新检查引用。配额按业务文件树保留的版本大小计算。

读取先按工作区和业务文件树校验权限，再解析路径或固定版本 ID，最后打开物理对象。知道 SHA-256 或对象键无法获得读取权限。用户仍使用账号授权，Client 仍使用当前会话或 Run 授予的权限。物理文件只有在所有路径版本和业务引用都释放后才可回收。

### 接口与接入

| fileService 操作 | 输入与结果 |
| --- | --- |
| `PutUse` | 业务文件树、路径、字节流及可选预期版本，返回写入的 `file_use` |
| `Resolve` / `OpenUse` | 按路径解析当前或指定版本，或按版本 ID 打开固定内容 |
| `LivePaths` / `ListVersions` | 列出文件树当前可见路径，或查询某一路径的历史版本 |
| `DeletePath` | 删除业务路径，返回该路径的删除版本 |

首批接入会话附件和会话文件，文件树用 `scope_kind=conversation` 和会话 ID 定位。现有 `/conversations/{id}/attachments` 用于附件上传、列表和按 ID 下载，`/conversations/{id}/files/{path...}` 用于按路径读写。两类入口都由会话服务授权后调用 fileService。消息里的附件 ID 对应固定版本，文件管理器按路径浏览最新版本。

路径接口支持 `GET ?version=N` 读取历史版本。`PUT` 和 `DELETE` 可提交 `?expected_version=N`，成功时在响应头 `X-File-Version` 返回新版本号。附件列表默认显示当前路径，按 `run_id` 筛选时列出该 Run 的固定输出版本。按附件 ID 删除会移除未被引用的版本，按路径删除则隐藏当前文件，并保留固定版本。

v4 以空数据库和新的文件存储启动。Server 每小时检查并回收无引用的物理对象。见[会话文件与消息附件](../../server/conversation-files.md)和[存储配置](../../server/cli.md)。

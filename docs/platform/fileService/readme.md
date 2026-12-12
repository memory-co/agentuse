## fileService · 文件服务

同一张截图可以从不同路径被使用，同一路径下的报告也可能每天更新。文件服务把**存了什么**和**哪里在用、用的是哪个版本**分开。物理内容仅在同一空间内按 SHA-256 去重。每个业务路径独立记录版本，消息能一直打开当时发出的那一版。

### 存储抽象

Server 默认使用本地存储，也可以配置阿里云 OSS。沿用现有 [fileService 存储接口](../../../server/internal/service/file/service.go) 的读、写和删除能力，通过 [OSS 适配器](../../../server/internal/service/file/oss.go) 接入。现有 [S3 后端](../../../server/internal/service/file/s3.go) 可沿用。

后端在独立的空间前缀下存放对象，内部键为 `blobs/workspaces/<workspace_id>/sha256/3a/<sha256>`。数据库记录写入时的实际位置。本地使用磁盘绝对路径，OSS 使用 `oss://<bucket>/<完整对象键>`，S3 使用 `s3://<bucket>/<完整对象键>`，对象键包含配置的前缀。

读取或回收前，Server 检查实际位置是否与当前后端配置匹配。迁移已有文件时，需要复制并校验对象，同时更新数据库位置和 Server 配置。

### 两张表

一条 [`file`](../../../server/internal/database/models/file.go) 可以对应同一空间内的多条 [`file_use`](../../../server/internal/database/models/file_use.go)。

| 表 | 字段 | 含义 |
| --- | --- | --- |
| `file` | `workspace_id`、`sha256` | 复合主键，摘要由 Server 根据完整字节计算 |
| `file` | `size_bytes` | 物理内容的字节数，供读取校验和配额统计使用 |
| `file` | `storage_backend`、`storage_path` | 存储后端与实际磁盘绝对路径或对象 URI |
| `file_use` | `id` | 主键，标识一条固定的路径版本 |
| `file_use` | `workspace_id`、`scope_kind`、`scope_id` | 界定业务文件树，例如某个空间下的一条会话 |
| `file_use` | `path`、`path_hash`、`version` | 规范相对路径、用于索引的路径摘要、从 1 起递增的版本号 |
| `file_use` | `workspace_id`、`file_sha256` | 复合外键，指向同一空间的 `file`。删除记录的摘要为空 |
| `file_use` | `filename`、`content_type` | 此版本显示的文件名和类型 |
| `file_use` | `created_at`、`created_by` | 版本的创建时间和创建者 |

路径版本的唯一键为 `(workspace_id, scope_kind, scope_id, path_hash, version)`。按同一个键读取时也核对完整 `path`。通过 `(workspace_id, file_sha256)` 索引检查有哪些引用。路径沿用现有相对路径校验，禁止绝对路径和越出业务目录。

Run 产出的文件版本仍属于会话文件树。[执行服务](../runService/readme.md)在 `run_file_outputs` 中引用固定的 `file_use.id`，会话接口据此提供产物归属。

### 路径、版本与引用

以同一条会话为例，A 和 B 代表两份不同内容的 SHA-256。

| 业务路径 | 版本 | 物理内容 |
| --- | --- | --- |
| `reports/result.md` | 1 | A |
| `reports/result.md` | 2 | B |
| `exports/result-copy.md` | 1 | A |

这个空间只存 A 和 B 两份内容。另一个空间上传 A 时会写入自己的对象。文件树里的 `reports/result.md` 打开版本 2。此前发送了版本 1 的消息，通过当时的 `file_use.id` 打开 A。[资产服务](../assetService/readme.md)收录会话文件时，为固定内容在资产范围内登记版本，并沿用源会话的读取权限。

- **写入路径。** 首次写入产生版本 1，同一路径再次写入追加版本。并发写入由数据库事务和唯一约束分配版本。按预期版本保存时，若已有更新则返回冲突，调用方可以先读取最新版本。
- **上传附件。** 批量上传中用于避开重名的路径继续可以分配独立文件名。明确写入同一逻辑路径时，才追加该路径的版本。
- **删除路径。** 追加一条无内容的版本记录，文件树隐藏该路径。再次创建沿用原版本序列。消息引用的历史版本在其有效期内仍可按原 ID 读取。

### 读写与权限

写入先流式计算摘要和大小、检查业务权限与配额，再按空间和摘要创建对象或复用同一空间已完整写入的对象，最后在同一数据库事务中登记 `file` 和 `file_use`。数据库提交失败留下的对象交给回收流程。同摘要的发布和回收共享跨进程锁，回收前在锁内重新检查引用。配额按业务文件树保留的版本大小计算。

读取先按空间和业务文件树校验权限，再解析路径或固定版本 ID，最后打开物理对象。知道 SHA-256 或对象键无法获得读取权限。用户仍使用账号授权，Client 仍使用当前会话或 Run 授予的权限。空间内的路径版本和业务引用全部释放后，才回收该空间的物理文件。

### 接口与接入

| fileService 操作 | 输入与结果 |
| --- | --- |
| [`PutUse`](../../../server/internal/service/file/uses.go#L96) | 业务文件树、路径、字节流及可选预期版本，返回写入的 `file_use` |
| [`LinkUse`](../../../server/internal/service/file/uses.go#L137) | 复用同一空间的已有物理内容，为另一业务范围追加版本 |
| [`Resolve`](../../../server/internal/service/file/uses.go#L204) / [`OpenUse`](../../../server/internal/service/file/uses.go#L212) | 按路径解析当前或指定版本，再用空间标识与该版本的摘要打开内容 |
| [`LivePaths`](../../../server/internal/service/file/uses.go#L246) / [`ListVersions`](../../../server/internal/service/file/uses.go#L254) | 列出文件树当前可见路径，或查询某一路径的历史版本 |
| [`DeletePath`](../../../server/internal/service/file/uses.go#L262) | 删除业务路径，返回该路径的删除版本 |

首批接入会话附件和会话文件，文件树用 `scope_kind=conversation` 和会话 ID 定位。以下路径以 `/apis/agentuse.net/v1/namespaces/{namespace}/conversations/{id}` 为前缀。

- 用 `POST /attachments` 上传，`GET /attachments` 列出附件，`GET /attachments/{attachment_id}/content` 下载固定版本。
- 用 `GET`、`PUT` 或 `DELETE /files/{path...}` 按路径读取、写入或删除文件。

两类入口都由会话服务授权后调用 fileService。消息里的附件 ID 对应固定版本，文件管理器按路径浏览最新版本。

路径接口支持 `GET ?version=N` 读取历史版本。`PUT` 和 `DELETE` 可提交 `?expected_version=N`，成功时在响应头 `X-File-Version` 返回新版本号。附件列表默认显示当前路径，按 `run_id` 筛选时列出该 Run 的固定输出版本。按附件 ID 删除会移除未被引用的版本，按路径删除则隐藏当前文件，并保留固定版本。

v4 以空数据库和新的文件存储启动。Server 每小时检查并回收无引用的物理对象。见[会话文件与消息附件](../../server/conversation-files.md)和[存储配置](../../server/cli.md)。

### 文件预览

**先问能否预览，再按需取一段内容。** 打开一份 80 MiB 的日志时，先显示开头 64 KiB，用户继续滚动时再读下一段。打开 ZIP 只列出当前目录，打开 PDF 则按需加载目标页所依赖的数据。

[会话文件管理器](../../../server/frontend/src/components/FileManager.tsx)和[资产版本历史](../../../server/frontend/src/pages/Assets.tsx)共用[预览组件](../../../server/frontend/src/components/FilePreview.tsx)。文本、ZIP 和 PDF 通过 [fileService](../../../server/internal/service/file/preview.go) 按需读取。图片仍按原有规则预览，单张上限为 16 MiB。原文件下载保持不变。预览不新增数据库表、文件版本或持久化副本。

#### 能力判断和服务接口

会话服务或资产服务沿用下载的权限校验，将已授权的固定版本交给 fileService。以下方法签名省略公共参数 `ctx` 和 `db`。

```go
type PreviewRef struct {
    Scope Scope  // 空间、业务类型、业务 ID
    UseID string // file_use.id
}

type Previewer interface {
    CanPreview(ref PreviewRef) (PreviewInfo, error)
    PreviewText(ref PreviewRef, req TextRequest) (TextChunk, error)
    PreviewZIP(ref PreviewRef, req ZIPRequest) (ZIPPage, error)
    PreviewPDF(ref PreviewRef, req PDFRequest) (PDFChunk, error)
}
```

`CanPreview` 对已授权的版本返回 `PreviewInfo`。调用方根据 `can_preview` 决定是否展示预览，再按 `kind` 选择对应方法。

- 可预览时，返回 `can_preview=true`、`size_bytes` 和 `kind`（`text`、`zip` 或 `pdf`）。
- 类型不支持、格式无效或超限时，返回 `can_preview=false` 和 `reason`（`unsupported_type`、`invalid_format` 或 `limit_exceeded`）。这两种判断结果的 HTTP 状态码都是 `200`。
- 权限不足、版本不存在和存储故障通过 `error` 返回。

选中文件时才探测，列目录时不逐个打开。按路径写入的文件可能标为 `application/octet-stream`，文件名和 `content_type` 只作提示。读取开头最多 8 KiB，优先检查 `%PDF-` 和 ZIP 签名（含空包）。ZIP 再检查尾部目录记录和声明的大小。其余内容接受不含 NUL 的 UTF-8 文本，允许空文本和跨采样边界的字符。探测只决定能否开始预览，后续读取仍须校验实际内容。

#### 按类型读取

偏移从 0 开始，按原文件字节计数。每次请求只处理一个版本。

| 预览类型 | 请求参数 | 返回字段 |
| --- | --- | --- |
| 文本 | `offset`、`limit` | `offset`、`text`、`next_offset` |
| ZIP | `dir`、`cursor`、`limit` | `entries`、`next_cursor` |
| PDF | `offset`、`length` | `offset`、`length`、`size_bytes`、`body` |

- **`PreviewText`** 从 `offset`（默认 0）读取最多 `limit` 字节（默认 64 KiB，范围 4 字节到 256 KiB）。起点须在 UTF-8 字符边界。末尾遇到不完整字符时退到上一边界，调用方用返回的 `next_offset` 续读。读到文件末尾时 `next_offset` 为 `null`，起点恰在文件末尾时返回空串。遇到无效编码或 NUL 停止预览。代码、JSON、HTML 等均按纯文本转义显示。
- **`PreviewZIP`** 列出 `dir`（默认根目录）的直接子项，每页 `limit` 条（默认 100，范围 1 到 200）。首次省略 `cursor`，末页的 `next_cursor` 为 `null`。[ZIP 读取器](../../../server/internal/service/file/preview_zip.go)校验签名后仅从尾部记录和中央目录提取元数据，补齐隐含目录。子项返回 `name` 和 `kind`（`directory` 或 `file`），文件另有 `size_bytes` 和 `compressed_bytes`。目录排在文件前，同类按名称排序。游标绑定固定版本和目录，切换目录后重新分页。只列元数据，不解压、不跟随链接、不打开内嵌包。拒绝越界路径、绝对路径和规范化后重名的条目。解析前检查目录范围，解析中限制实际读取量和条目数（中央目录最多 8 MiB、10,000 项）。仅支持单卷 ZIP 和 UTF-8 路径名，遇到需要 ZIP64 扩展记录的大小或偏移时提示下载。
- **`PreviewPDF`** 从 `offset` 读取一个连续区间，`length` 最多 1 MiB。返回实际长度、文件总长和 `io.ReadCloser` 字节流。前端仅在打开 PDF 时加载 [PDF.js 阅读器](../../../server/frontend/src/components/PDFPreview.tsx)，用 `size_bytes` 初始化范围读取器。字体和字符映射表等资源随应用提供。用户跳到第 20 页时，阅读器按需请求交叉引用表、该页内容和字体等多个字节段。服务端无须解析页码或生成整份缩略图。关闭整份预取、文档脚本和外部资源加载。遇到加密或损坏且无法显示的文档，提示用户下载原件。

#### 业务入口与示例

[预览接口](../../../server/internal/controller/file_preview.go)在 `/apis/agentuse.net/v1/namespaces/{namespace}` 下提供两种固定版本入口，用下列路径替换示例中的 `{ref}`。

- 会话文件、消息附件和 Run 产物使用 `/conversations/{id}/attachments/{attachment_id}`。文件树使用选中项的附件 ID。按路径进入时先用 `Scope.Resolve` 选定版本，后续请求始终使用该版本的 ID。
- 资产使用 `/assets/{id}/versions/{version}`。资产服务按下载规则解析该版本，收录文件沿用来源会话的读取权限。

先用 `GET {ref}/preview` 调用 `CanPreview`。JSON 请求沿用 `Accept: application/vnd.agentuse.dto+json`。例如 `ab你好` 共 8 字节，前 6 字节只能容纳 `ab你` 三个完整字符，下一段从偏移 5 开始。

```http
GET {ref}/preview
200 {"can_preview":true,"kind":"text","size_bytes":8}

GET {ref}/preview/text?offset=0&limit=6
200 {"offset":0,"text":"ab你","next_offset":5}

GET {ref}/preview/text?offset=5&limit=6
200 {"offset":5,"text":"好","next_offset":null}
```

ZIP 用返回的游标续取同一目录。PDF 仅接受单个 `Range: bytes=start-end`，首尾均包含在内。例如阅读器请求区间 `[0, 65536)` 时，HTTP 末字节为 `65535`。

```http
GET {ref}/preview/zip?dir=src&limit=1
200 {"entries":[{"name":"lib","kind":"directory"}],"next_cursor":"c1"}

GET {ref}/preview/pdf
Range: bytes=0-65535

206 Partial Content
Content-Type: application/pdf
Accept-Ranges: bytes
Content-Range: bytes 0-65535/2097152
Content-Length: 65536
```

#### 读取保证与验收

1. **版本和权限。** 每次探测、翻页和分段请求都重新鉴权，按 `Scope` 与 `file_use.id` 一起查找，拒绝删除标记。外部请求不能指定摘要或存储位置。路径更新后已打开的 v1 继续读取 v1。版本被移除或权限被撤销后，下一次读取按原下载接口返回错误，不能切到 v2。所有预览响应设置 `Cache-Control: private, no-store` 和 `X-Content-Type-Options: nosniff`。
2. **存储也要分段。** [Backend](../../../server/internal/service/file/service.go) 提供 `GetRange(ctx, key, offset, length)`，返回范围流和对象总长度。与 `OpenUse` 共用存储位置和总长度校验。本地使用 `ReaderAt` 和 `SectionReader`，OSS、S3 使用原生 Range，核对实际范围及总长。后端忽略范围请求时关闭流并报错，禁止整份下载再切片。取消请求时关闭流，执行凭据沿用[传输中的权限复查](../../../server/internal/controller/stream_access.go)。
3. **失败与降级。** 分段接口自行核验类型和上限。参数、游标或类型不匹配，或 PDF 未指定单段范围时返回 `400`，不可满足的 PDF 范围返回 `416` 并携带 `Content-Range`（如 `bytes */2097152`）。读取时才发现文件损坏或超限返回 `422`。预览失败且仍有下载权限时保留下载入口。
4. **验收。** [接口测试](../../../server/internal/controller/file_preview_test.go)覆盖中文分段、ZIP 游标隔离和 PDF 响应范围。[读取量测试](../../../server/internal/service/file/preview_test.go)限制每次操作的读取量。[存储测试](../../../server/internal/service/file/range_test.go)验证本地读取和模拟 OSS、S3 响应，覆盖忽略范围与返回错误区间的情况。

## assetService · 资产服务

一份报告可以先作为会话附件交付，再收录成有独立名称和版本历史的资产。也可以直接上传文件创建资产。资产服务管理工作区内的身份、来源和权限，[文件服务](../fileService/readme.md)负责字节存储和版本。

### 资产与版本

创建资产时，文件服务在 `(workspace_id, 'asset', asset_id, 'content')` 下写入版本 1。发布新文件时沿用同一个逻辑路径，文件名可以变化。请求携带 `base_version`，若已有其他发布，Server 返回 409，旧版本的下载地址仍指向原来的字节。

收录会话附件时，Server 校验当前用户能读取指定附件版本，然后为资产新增一条 `file_use`。两个用途共享同一工作区的物理文件。源路径后来更新或隐藏时，资产依然打开收录的版本。直接上传、发布和下载都使用现有本地、OSS 或 S3 文件后端。

### 数据库表

| 表 | 关联 | 职责 |
| --- | --- | --- |
| [`asset`](../../../server/internal/database/models/asset.go) | 主键 `id`，按 `workspace_id` 隔离 | 名称、所有者、类型、时间和可选的来源会话及附件 ID |
| [`file_use`](../../../server/internal/database/models/file_use.go) | `scope_kind='asset'`，`scope_id=asset.id` | 每个固定版本的文件名、版本号、摘要和发布者。最大版本号为当前版本 |
| [`file`](../../../server/internal/database/models/file.go) | `(workspace_id, sha256)` | 物理位置和字节大小。相同内容在同一工作区内去重 |

### 权限与生命周期

工作区成员可读取直接上传的文件资产。会话收录的资产继承来源会话的读取权限，包括后来发布的资产版本。所有者和工作区管理员可以发布或删除。删除资产释放它的全部文件版本，不删除来源附件。被收录的附件版本仍受引用保护。删除来源会话时会连同收录资产一起清理。物理文件由 fileService 在引用全部释放后回收。

现有会话制品会保留资产 ID 并接入上述版本模型。Skill 仍使用现有服务，迁移另行安排。

### 接口

以下路径使用工作区前缀 `/api/workspaces/{workspace_id}`。上传和发布使用 multipart 的 `file` 字段，单文件上限沿用 Server 的 `attachment-max-bytes`。

| 操作 | 方法与路径 |
| --- | --- |
| 列出或读取资产 | `GET /assets`、`GET /assets/{id}` |
| 上传文件创建资产 | `POST /assets/upload`，可选 `name` |
| 收录会话附件 | `POST /assets`，提交 `kind=artifact`、`conversation_id`、`attachment_id`，可选 `name` |
| 列出版本 | `GET /assets/{id}/versions` |
| 发布版本 | `POST /assets/{id}/versions`，同时提交 `base_version` |
| 下载固定版本 | `GET /assets/{id}/versions/{version}/content` |
| 删除资产 | `DELETE /assets/{id}` |

[资产使用说明](../../server/assets/use/readme.md) · [会话服务](../conversationService/readme.md)

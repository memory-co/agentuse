## assetService · 资产服务

资产服务管理工作区内的文件、技能、数据库和代码库。每份资产有稳定的 ID，内容和版本都由[文件服务](../fileService/readme.md)管理。智能体可以同时绑定多种资产。

### 1. 内容与执行

| 类型 | 每个版本保存的内容 | Client 初始化会话时的行为 |
| --- | --- | --- |
| 文件 `file` | 上传的文件或收录的会话附件 | 校验大小和 SHA-256，放到会话工作目录下的 `.agentuse-assets/<资产 ID>/<版本>/<文件名>`，把相对路径写入智能体指令 |
| 技能 `skill` | 根目录含 `SKILL.md` 的 ZIP，名称和说明来自包内元数据 | 校验并解压，通过 `--skills-dir` 交给运行框架。新版本须保留技能名称 |
| 数据库 `database` | 包含驱动、主机、端口和库名的 JSON | 核对固定版本的元数据，暂不连接数据库 |
| 代码库 `repository` | 包含 HTTPS 或 SSH 仓库地址和可选 Git 引用的 JSON | 核对固定版本的元数据，暂不检出代码 |

数据库和代码库只保存配置，配置版本不包含数据快照或 Git 对象。配置上限为 64 KiB，凭据用 `credential_ref` 引用，当前不解析凭据。[配置示例](../../server/assets/use/readme.md) · [类型校验](../../../server/internal/service/asset/content.go) · [Client 初始化](../../../client/internal/service/run/resources.go)

### 2. 存储与版本

| 表 | 职责 |
| --- | --- |
| [`asset`](../../../server/internal/database/models/asset.go) | 工作区、类型、名称、说明、所有者、可见范围、来源和删除时间 |
| [`file_use`](../../../server/internal/database/models/file_use.go) | `(workspace_id, 'asset', asset_id, 'content')` 下每个版本的文件名、摘要和发布者，最大版本号为当前版本 |
| [`file`](../../../server/internal/database/models/file.go) | 按工作区和 SHA-256 去重，保存大小与物理位置 |
| [`agent_assets`](../../../server/internal/database/models/agent_assets.go) | 主键为 `(agent_version_id, asset_id)`，`asset_version` 固定版本号，`position` 记录顺序 |

首次发布生成 v1。收录附件时，资产获得独立的文件引用，复用同一工作区的文件字节。源文件后续修改不影响收录内容。发布新版本须提供当前的 `base_version`，并发冲突返回 409。每次发布都按资产原有类型校验。

[智能体服务](../agentService/readme.md)在发布时验证所有者可读取的资产及其版本。每版最多绑定 64 项，资产 ID 不可重复，技能名称忽略大小写后也必须唯一。资产发布 v2 后，原先固定 v1 的智能体仍使用 v1。要升级依赖，需选择新版本并发布智能体。

### 3. 访问与删除

直接上传的文件默认工作区可见，其他三类默认私有。收录的文件随来源会话的读取权限变化。所有者和工作区管理员可发布和删除。共享智能体的执行环境能读取已绑定的私有文件和技能，分享前应检查内容。

删除资产或删除来源会话时，对相应资产做软删除。普通查询和新绑定不再可见，文件历史仍保留。执行凭据只能读取本次授权的工作区、智能体版本、资产 ID 和版本号对应的内容。[执行授权](../../../server/internal/service/run/resources.go)

### 4. 接口与升级

列表支持通过 `filters` 按类型、登记人和可见范围组合筛选。会话收录的文件按 `visibility=conversation` 匹配。[保存视图](../viewService/readme.md)

工作区前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}`。上传使用 multipart 的 `file` 字段，遵守 Server 的 `attachment-max-bytes`。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。

| 操作 | 方法与路径 |
| --- | --- |
| 列表、详情、软删除 | `GET /assets`、`GET /assets/{id}`、`DELETE /assets/{id}` |
| 上传创建 | `POST /assets/upload`，可传 `kind`、`name`、`description`、`visibility` |
| 收录会话附件 | `POST /assets`，提交 `kind=file`、`conversation_id`、`attachment_id`，可选 `name` |
| 查询历史、发布新版本 | `GET /assets/{id}/versions`、`POST /assets/{id}/versions`，发布时同时提交 `base_version` |
| 固定版本详情、下载 | `GET /assets/{id}/versions/{version}`、`GET /assets/{id}/versions/{version}/content` |
| [预览固定版本](../fileService/readme.md#文件预览) | 用 `GET /assets/{id}/versions/{version}/preview` 查询类型，再按需请求 `/preview/text`、`/preview/zip` 或 `/preview/pdf` |

**升级要求**　Server 与 Client 同步升级。此版本不提供旧技能表和绑定的自动迁移。请先备份数据库和文件后端，使用新库或手工完成结构和数据迁移。新库需重新发布资产并配置智能体。

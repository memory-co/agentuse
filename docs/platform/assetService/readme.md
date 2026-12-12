## assetService · 资产服务

资产服务管理工作区内的文件、技能、数据库、时序数据和代码库。每份资产有稳定的 ID，内容和版本都由[文件服务](../fileService/readme.md)管理。智能体可以同时绑定多种资产。

### 1. 内容与执行

| 类型 | 每个版本保存的内容 | Client 初始化会话时的行为 |
| --- | --- | --- |
| 文件 `file` | 上传的文件或收录的会话附件 | 校验大小和 SHA-256，放到会话工作目录下的 `.agentuse-assets/<资产 ID>/<版本>/<文件名>`，把相对路径写入智能体指令 |
| 技能 `skill` | 根目录含 `SKILL.md` 的 ZIP，名称和说明来自包内元数据 | 校验并解压，通过 `--skills-dir` 交给运行框架。新版本须保留技能名称 |
| 数据库 `database` | 包含驱动、主机、端口和库名的 JSON | 把数据源代码写入智能体指令。SQL 由 Server 通过只读事务执行 |
| 时序数据 `timeseries` | 内置 AgentUse 或外部 Prometheus 的 JSON 描述 | 按绑定版本告知数据源代码，PromQL 在 Server 执行 |
| 代码库 `repository` | 包含 HTTPS 或 SSH 仓库地址和可选 Git 引用的 JSON | 核对固定版本的元数据，暂不检出代码 |

数据库、时序数据和代码库只保存配置，配置版本不包含数据快照或 Git 对象。配置上限为 64 KiB，凭据用 `credential_ref` 引用，查询时由 Server 核对授权。[配置示例](../../server/assets/use/readme.md) · [类型校验](../../../server/internal/service/asset/content.go) · [Client 初始化](../../../client/internal/service/run/resources.go)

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

直接上传的文件默认工作区可见，其他自定义类型默认私有。收录的文件随来源会话的读取权限变化。[资源权限](../permissionService/readme.md)区分查看基本信息、使用内容和发布版本。直接上传的资产只能由所有者或空间管理员管理共享和删除。共享智能体的执行环境能读取已绑定的私有文件和技能，分享前应检查内容。

删除资产或删除来源会话时，对相应资产做软删除。普通查询和新绑定不再可见，文件历史仍保留。执行凭据只能读取本次授权的工作区、智能体版本、资产 ID 和版本号对应的内容。[执行授权](../../../server/internal/service/run/resources.go)

### 4. 接口与升级

列表支持通过 `filters` 按类型、登记人和可见范围组合筛选。会话收录的文件按 `visibility=conversation` 匹配。[保存视图](../viewService/readme.md)

工作区前缀为 `/apis/agentuse.net/v1/namespaces/{namespace}`。上传使用 multipart 的 `file` 字段，遵守 Server 的 `attachment-max-bytes`。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。

| 操作 | 方法与路径 |
| --- | --- |
| 列表、详情、软删除 | `GET /assets`、`GET /assets/{id}`、`DELETE /assets/{id}` |
| 上传创建 | `POST /assets/upload`，可传 `kind`、`name`、`description`、`access` |
| 管理共享 | `GET /assets/{id}/access`、`PUT /assets/{id}/access` |
| 收录会话附件 | `POST /assets`，提交 `kind=file`、`conversation_id`、`attachment_id`，可选 `name` |
| 查询历史、发布新版本 | `GET /assets/{id}/versions`、`POST /assets/{id}/versions`，发布时同时提交 `base_version` |
| 固定版本详情、下载 | `GET /assets/{id}/versions/{version}`、`GET /assets/{id}/versions/{version}/content` |
| [预览固定版本](../fileService/readme.md#文件预览) | 用 `GET /assets/{id}/versions/{version}/preview` 查询类型，再按需请求 `/preview/text`、`/preview/zip` 或 `/preview/pdf` |

**升级**　先备份数据库和文件后端。已使用统一资产表的部署由迁移 0027、0028 增加数据源标识和页面表，无需重建。仍使用旧技能表的部署须先手工迁移技能和绑定。同步升级 Client 以使用页面命令。

### 5. 数据源授权与查询

数据库和时序资产在工作区内使用唯一的 `code`，未指定时使用资产 ID。升级时已有数据库资产也使用 ID。每个工作区自动初始化不可修改的 `agentuse` 时序资产，描述文件只含 `{"driver":"agentuse"}`。内置源调用[指标服务](../metricService/readme.md)，沿用查看者可见的设备范围。

外部连接由管理员核验地址、只读账号和查询内容后，在 Server 的 `settings.yaml` 中配置 `asset_access` 并重启。资产详情可复制 ID 和当前版本的 SHA-256。保护好配置文件，限制读取权限。凭据仅写在服务器配置中。

```yaml
asset_access:
  "<asset-id>":
    sha256: "<descriptor-sha256>"
    credential_ref: metrics-reader
    secret: "<bearer-token>"
    queries:
      - up
  "<database-asset-id>":
    sha256: "<database-descriptor-sha256>"
    credential_ref: db-reader
    secret: "<database-password>"
    queries:
      - 'SELECT created_at, amount FROM orders WHERE $__timeFilter(created_at) AND region=$region'
```

[查询入口](../../../server/internal/service/asset/query.go)校验资产可见性、固定版本、摘要和 `credential_ref`。每个外部资产同时授权一个摘要，切换摘要后依赖旧摘要的页面需重新绑定。默认校验 TLS，外部 Prometheus 拒绝重定向。仅在受信网络测试时才设置 `allow_insecure: true`，这会允许 HTTP 并关闭数据库 TLS。

- `POST /assets/{id}/test` 由管理员测试连接。`POST /assets/{id}/query` 传 `version`、`query`，可附 `params` 或区间 `from/to/step`（秒）。管理员直接预览可尝试新模板。普通预览和[页面服务](../pageService/readme.md)执行的外部查询须精确匹配 `queries`。日志记录查询摘要、执行人、版本、耗时和成功状态。
- PostgreSQL 和 MySQL 使用[只读事务和参数绑定](../../../server/internal/service/asset/sql.go)，必须另配只有 SELECT 权限的账号。只接受单条 SELECT，禁止注释和分号。支持 `$__timeFilter(column)`、`$__timeFrom()`、`$__timeTo()` 和 `$region` 等值参数，参数位置不加引号。单次最多 10,000 行、128 列。
- Prometheus 使用 `/api/v1/query` 或 `/api/v1/query_range`。每次最多 1,000 组、50,000 个样本。查询最长 15 秒，全局最多 8 个并发。返回列式 `DataFrame`，含系列名称、标签、列类型和值。HTTP API 数据源留作 TODO。

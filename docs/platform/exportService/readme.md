# 导出服务

实例管理员在 **设置 → 平台 → 数据导出** 创建 ZIP。任务覆盖整个 Server 上的所有工作区，包括私有资源。关闭页面不影响生成，返回后可查看进度、下载或删除结果。默认只导出 JSON，勾选「包含存储的附件」后再加入文件正文。

## 如何读一个导出包

```text
manifest.json
data/namespaces/000001.json
data/messages/000001.json
data/messages/000002.json
data/run_events/000001.json
data/file/000001.json
data/file_use/000001.json
files/default/<sha256>
```

先读 `manifest.json`。格式标识为 `agentuse.export.v1`，`tables` 按去掉 `v2_` 前缀后的逻辑表名索引，`rows` 是该表的总行数，`parts` 是按读取顺序排列的分片路径。每片都是独立的 UTF-8 JSON 数组，最多 10,000 行。空表也有一片，内容为 `[]`。用主键和外键关联记录，分片顺序不代表时间顺序。

例如在 ZIP 所在目录用 Python 逐片读取会话消息。

```python
import json
from zipfile import ZipFile

with ZipFile("export.zip") as archive:
    manifest = json.loads(archive.read("manifest.json"))
    table = manifest["tables"]["messages"]
    count = 0
    for part in table["parts"]:
        with archive.open(part) as stream:
            count += len(json.load(stream))
    assert count == table["rows"]
```

- 对象键使用数据库列名，保留空值、数值、布尔值和文本。JSON 文本字段保留原字符串，二进制列按 Base64 编码。
- `run_events` 合并数据库中的事件和由 [执行服务](../runService/readme.md) 还原的历史事件。原始事件归档不会重复作为附件打包。
- 两种模式都保留 `file`、`file_use` 索引。包含附件时，用 `file_use.namespace` 和非空的 `file_sha256` 定位 `files/{namespace}/{sha256}`。原名、路径、用途和版本见 `file_use`。同一工作区同一内容只写一次。文件范围包括会话附件、资产、页面源码、自定义运行框架及已引用的历史版本。
- 范围限定于 [应用数据表](../../../server/internal/database/0001_baseline.go) 和 [文件服务](../fileService/readme.md) 管理的引用。外部数据库、Prometheus 等数据源的远端数据、其他应用的表、迁移和锁表、导出任务及旧 ZIP 均不打包。
- 排除 `settings` 中的 `server.security`、用户密码和令牌哈希、设备注册令牌和密钥哈希、运行令牌哈希及 `providers.credentials`。清单在 `excluded_settings`、`excluded_columns` 中列出这些例外。导出用于数据查阅和迁移，无法直接恢复登录身份。**ZIP 未加密**，聊天、日志和资产文件可能包含业务秘密或连接凭据，请限制访问并在使用后删除。

## 异步任务与一致性

[导出服务](../../../server/internal/service/export/service.go) 在独立的 [server_exports 表](../../../server/internal/database/models/server_exports.go) 中保存任务 ID、发起人、附件选项、状态、进度、时间、错误、记录数、文件数、ZIP 字节数和 SHA-256。只有运行中的任务持有唯一的 `active_marker=1`，同一数据库同时最多一个任务。

1. 创建任务后立即返回 `202` 和 `Location`。后台任务独立于请求。工作进程每秒写入进度和心跳，前端在运行时每两秒刷新。`phase_current / phase_total` 表示当前阶段的实际工作量。
2. `tables` 按表计数，`row_count` 随写入增加。SQLite 文件库使用单独的只读 WAL 连接，MySQL 和 PostgreSQL 使用可重复读事务。业务表、归档引用和文件引用取自同一快照。逐行写入 JSON，归档和附件的引用暂存在本机临时文件中，按顺序读取。
3. 释放事务后，`archives` 按已处理的运行归档数计数，`attachments` 按读入的原文件字节计数。逐个校验附件大小和 SHA-256。必要的对象缺失、读取或校验失败时，任务失败。
4. `publishing` 表示正在封包和保存，此时总量未知。服务通过临时文件生成 ZIP，写入文件服务的 `exports/{id}.zip`。部署时需为临时文件留足磁盘空间。只有 `completed` 可下载，下载后可按记录中的 `sha256` 校验。
5. 正常关闭会取消任务。异常退出后，若心跳超过 5 分钟未更新，下次查询或创建任务时标记为 `failed` 并释放占位。健康任务没有固定时限。失败后重新创建导出。已完成的包保留到管理员手动删除。

## 实例级接口

所有接口都校验实例管理员身份。普通成员和仅有工作区管理权限的用户无法访问。

| 请求 | 作用 |
| --- | --- |
| `POST /api/exports` | 创建任务，请求体为 `{"include_attachments":false}`。已有运行任务时返回 `409` |
| `GET /api/exports` | 按创建时间倒序列出任务 |
| `GET /api/exports/{id}` | 查询阶段、计数、状态和校验值 |
| `GET /api/exports/{id}/download` | 流式下载 `application/zip`，未完成时返回 `409` |
| `DELETE /api/exports/{id}` | 删除已结束任务及其 ZIP，保留原始数据，成功返回 `204` |

## 跨数据库大版本迁移

普通包的 `agentuse.export.v1` 表示格式，`database_major: 2` 表示源库版本。网页导出保留脱敏规则。跨版本升级单独使用停服后的 `agentuse-server database export-v1` 和 `database import-v2`，凭据仅进入受保护的离线包。导入按表核对列、行数和摘要，新表与旧表隔离，附件仍使用原对象路径。详见[备份、导入与回退步骤](../../server/database.md#结构版本)。

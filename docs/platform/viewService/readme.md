## viewService · 视图服务

视图描述如何筛选和呈现一个功能的资源。问题页的「列表」和「看板」是同一批资源的两种呈现方式。切换视图不会改变问题本身。

### 现有哪些视图

| 模块 | 视图 | 保存方式 |
| --- | --- | --- |
| 探索 | 收件箱、概况 | 页面内置入口 |
| 问题 | 用户保存的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 智能体 | 用户保存的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 节点和 Client | 用户保存的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 模型 | 我使用的、全部、执行失败、未上报 | 页面内置筛选 |
| 资产 | 用户保存的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 页面 | 用户保存的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 导航 | 手机底栏、电脑左侧栏 | 两套个人配置分别写入 `views` |

条目、智能体、节点、Client、资产和页面默认展示当前账号可读的全部记录。各页面的个人视图和公共视图分别保存，初始均为空。修改筛选条件后，列表左侧出现「保存视图」。首次保存时确认名称、条件和可见范围。打开自己保存的视图再修改条件，点击「保存视图」直接覆盖原条件，原链接保持有效。

- 条目视图的链接为 `/{namespace}/{item_code}?view_key={key}`。
- 智能体视图的链接为 `/{namespace}/agents?view_key={key}`。打开智能体详情时保留 `view_key`，并加上 `agent_id`。
- 节点视图的链接为 `/{namespace}/node?view_key={key}`，详情增加 `node_name`。
- Client 视图的链接为 `/{namespace}/node/clients?view_key={key}`，打开详情时增加 `device_id`。
- 资产视图的链接为 `/{namespace}/assets?view_key={key}`，打开详情时增加 `asset_id`。
- 页面视图的链接为 `/{namespace}/pages?view_key={key}`，打开页面时保留视图，链接为 `/{namespace}/pages/{name}?view_key={key}`。

公共视图可分享给工作区成员，个人视图仅创建者可见。其他成员可通过菜单复制公共视图。只有创建者可以覆盖筛选条件或删除视图。链接中的 `view_key` 定位已保存的配置，临时修改仅在本页生效。前端读取视图后，把 `filters` 提交给对应列表接口，由对应的服务按查看者权限查询。

### 数据库表

所有已保存视图都存入 [`v2_views`](../../../server/internal/database/models/views.go)。联合主键为 `(namespace, kind, owner, view_key)`，`owner` 是账号 ID。`name` 和 `public` 保存显示名称和共享范围，`config` 保存 JSON 配置。

`category` 字段为空表示主模块视图，有值时对应已注册的[分类](../routerService/readme.md)。保存时在请求体中传入分类标识，查询时传同名查询参数。清空筛选不会改变分类。

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `item` | 每个保存视图的 UUID | `layout`（列表或看板）和 `filters`（条件组） |
| `agent` | 每个保存视图的 UUID | `filters`（条件组） |
| `device` | 每个保存视图的 UUID | `filters`（条件组） |
| `asset` | 每个保存视图的 UUID | `filters`（条件组） |
| `page` | 每个保存视图的 UUID | `filters`（条件组） |
| `navigation` | `mobile` 或 `desktop` | `items` 有序数组，分别记录手机固定项及电脑完整入口顺序 |

两套导航配置都属于登录账号，在同一个工作区里可以跨设备取回。手机未保存时默认固定「探索」和「智能体」，其余入口可从「更多」进入。电脑未保存时按默认顺序展示全部入口。其他模块如开放自定义视图，可以在同一张表中增加对应的 `kind`。

### 接口

| 场景 | 方法 | 路径 |
| --- | --- | --- |
| 读取视图 | `GET` | `/apis/agentuse.net/v1/namespaces/{namespace}/views?kind={kind}`，可加 `key` 筛选 |
| 新建条目、智能体、节点、Client、资产或页面视图，或保存导航配置 | `POST` | `/apis/agentuse.net/v1/namespaces/{namespace}/views` |
| 更新本人保存的条目、智能体、节点、Client、资产或页面视图筛选条件 | `PATCH` | `/apis/agentuse.net/v1/namespaces/{namespace}/views/{key}` |
| 删除本人保存的条目、智能体、节点、Client、资产或页面视图 | `DELETE` | `/apis/agentuse.net/v1/namespaces/{namespace}/views/{key}` |

读取返回视图数组，每条记录包含 `kind`、`key`、`owner`、`name`、`public` 和 `config`。保存返回单条视图。

- **问题**填写 `kind: "item"`、名称、共享范围和筛选配置，Server 分配 UUID。读取时能看到自己的视图和工作区公共视图。
- 更新已有视图时提交 `{"filters":[...]}`。Server 替换筛选条件并返回同一视图，名称、共享范围和布局沿用原配置。传 `{"filters":[]}` 可清空条件。
- `filters` 中的每个非空数组是一组条件。组内全部满足，组间满足任一组即可。条件使用 `field` 和 `value`。`created_by` 和 `follower` 保存账号 ID，`status` 支持 `open`、`closed`，`tag` 保存工作区标签 ID。省略 `filters` 或传空数组时显示所有可读条目。公共视图使用保存的账号 ID，条目读取权限取决于查看者。
- **智能体**使用 `kind: "agent"`。在 `config.filters` 中按 `user_id`（创建人账号 ID）、`access`（`private`、`shared`、`namespace`）和 `harness`（执行器名称）组合条件。传空数组可查看全部可读智能体。执行器条件只匹配查看者有权读取的运行配置。[智能体服务](../agentService/readme.md)
- **节点**使用 `kind: "node"`，支持按 `type`、`management` 和 `provider` 筛选。
- **Client** 使用 `kind: "device"`，支持按状态 `status`（`pending`、`online`、`offline`）、登记人 `user_id` 和共享范围 `access`（`private`、`shared`、`namespace`）筛选。状态变化后，设备可能移出当前列表，已打开的详情仍按查看者权限加载。[设备服务](../clientService/readme.md)
- **资产**使用 `kind: "asset"`，支持按类型 `kind`（`file`、`skill`、`database`、`repository`）、登记人 `owner` 和共享范围 `access`（`private`、`shared`、`namespace`、`conversation`）筛选。收录文件归入「随会话」，共享视图不会授予会话访问权限。[资产服务](../assetService/readme.md)
- **页面**使用 `kind: "page"`，支持按创建人账号 ID `owner`、共享范围 `access`（`private`、`shared`、`namespace`）和发布状态 `status`（`draft`、`published`）筛选。已有发布版的页面即使保存了新草稿，仍归入「已发布」。[页面服务](../pageService/readme.md)
- **导航**填写 `kind: "navigation"`，以 `key: "mobile"` 或 `key: "desktop"` 定位当前账号的配置，`config` 里提交 `{"items":["explore","agents"]}` 这类有序列表。手机可保存空列表，仍可从「更多」进入全部功能。桌面提交六个入口的完整顺序。

以下问题视图匹配 Alice 创建的已打开问题，或 Bob 关注的问题。

```json
{
  "layout": "list",
  "filters": [
    [{"field": "created_by", "value": "alice"}, {"field": "status", "value": "open"}],
    [{"field": "follower", "value": "bob"}]
  ]
}
```

按保存的视图读取条目时，发送 `Accept: application/vnd.agentuse.dto+json`。`GET /apis/agentuse.net/v1/namespaces/{namespace}/items` 的 `filters` 查询参数接收同一条件数组的 JSON 字符串。关联会话的执行状态仅用于展示。升级时移除旧视图中的会话成员和执行状态条件，并保留其他条件。若没有剩余条件，视图展示全部可读条目。

新增可保存视图的模块时，为它注册 `kind` 和配置校验即可沿用这组接口。

### 相关文档

- [问题使用说明](../../server/issues/use/readme.md)
- [会话设计](../conversationService/readme.md)

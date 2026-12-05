## viewService · 视图服务

视图描述如何筛选和呈现一个功能的资源。事项列表里的「我创建的」是一个筛选预设，「列表」和「看板」是同一批资源的两种呈现方式。切换视图不会改变事项本身。

### 内置预设和保存的视图

- 探索的收件箱和概况是两种固定入口。设备、智能体、模型和资产使用各自的产品预设。
- 事项同时提供内置预设和可保存的视图。内置预设由前端定义。
- 个人视图仅对创建者可见。公共视图在同一工作区内共享配置。Server 仍以每个访问者的身份查询其可见的事项。例如「我创建的」中的「我」指当前查看者。

### 手机和电脑导航

「设置 → 导航」提供两套个人视图。手机底栏默认固定「探索」和「智能体」，其他功能可以从「更多」打开或固定。电脑左侧导航保留全部功能，可以调整顺序。

同一账号在同一个工作区里可以跨设备取回对应视图。保存其中一套时，另一套的顺序独立保留。

### 数据库表

| 表结构源码 | 主键 | 保存的字段 |
| --- | --- | --- |
| [`issue_views`](../../../server/internal/database/models/issue_views.go) | `id` | `workspace_id`、`owner`、`public` 决定归属和共享范围。`name` 是视图名称。`scope`、`status`、`execution` 保存筛选条件，`layout` 保存列表或看板布局。 |
| [`navigation_views`](../../../server/internal/database/models/navigation_views.go) | `(workspace_id, user_id, surface)` | `surface` 区分 `mobile` 和 `desktop`。`items` 是有序的 JSON 入口数组，手机用它记录固定项，电脑用它记录全部入口的顺序。 |

事项视图保存配置，列表按当前数据实时查询。导航还没有保存记录时，Server 返回对应端的默认入口。

### 导航接口

使用 `GET /api/workspaces/{workspace_id}/views/navigation/{surface}` 读取，使用 `PUT` 向同一路径提交 `{"items":["explore","agents"]}` 保存手机示例。桌面视图提交六个入口的完整顺序。手机可保存空列表，仍可从「更多」进入全部功能。

### 相关文档

- [事项使用说明](../../server/issues/use/readme.md)
- [会话设计](../conversationService/readme.md)

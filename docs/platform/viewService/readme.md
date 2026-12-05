## viewService · 视图服务

视图描述如何筛选和呈现一个功能的资源。事项列表里的「我创建的」是一个筛选预设，「列表」和「看板」是同一批资源的两种呈现方式。切换视图不会改变事项本身。

### 内置预设和保存的视图

- 探索的收件箱和概况是两种固定入口。设备、智能体、模型和资产使用各自的产品预设。
- 事项同时提供内置预设和可保存的视图。内置预设由前端定义。保存后的配置存放在 [`issue_views`](../../../server/internal/database/models/issue_views.go) 中。
- 个人视图仅对创建者可见。公共视图在同一工作区内共享配置。Server 仍以每个访问者的身份查询其可见的事项。例如「我创建的」中的「我」指当前查看者。

### 事项视图保存什么

| 配置 | 含义 |
| --- | --- |
| `id`、`name` | 视图标识和名称 |
| `workspace_id`、`owner`、`public` | 工作区归属、创建者和共享范围 |
| `scope` | 全部、我创建的或我参与的 |
| `status`、`execution` | 事项状态及可选的等待回复条件 |
| `layout` | 列表或看板 |

列表按查询结果实时读取，保存视图时只存条件。事项和执行进度更新后，继续使用原视图即可看到新的结果。

### 手机和电脑导航

「设置 → 导航」提供两套个人视图。手机底栏默认固定「探索」和「智能体」，其他功能可以从「更多」打开或固定。电脑左侧导航保留全部功能，可以调整顺序。

Server 在 [`navigation_views`](../../../server/internal/database/models/navigation_views.go) 中按工作区、登录账号和设备类型（`mobile` 或 `desktop`）保存有序入口。同一账号在同一个工作区里可以跨设备取回对应视图。保存其中一套时，另一套的顺序独立保留。

使用 `GET /api/workspaces/{workspace_id}/views/navigation/{surface}` 读取，使用 `PUT` 向同一路径提交 `{"items":["explore","agents"]}` 保存手机示例。桌面视图提交六个入口的完整顺序。手机可保存空列表，仍可从「更多」进入全部功能。

### 相关文档

- [事项使用说明](../../server/issues/use/readme.md)
- [会话设计](../conversationService/readme.md)

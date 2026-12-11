## viewService · 视图服务

视图描述如何筛选和呈现一个功能的资源。问题列表里的「我创建的」是一个筛选预设，「列表」和「看板」是同一批资源的两种呈现方式。切换视图不会改变问题本身。

### 现有哪些视图

| 模块 | 视图 | 保存方式 |
| --- | --- | --- |
| 探索 | 收件箱、概况 | 页面内置入口 |
| 问题 | 我创建的、我参与的、开放中等预设，以及用户命名的个人或公共视图 | 仅用户保存的视图写入 `views` |
| 智能体 | 我创建的、全部、按 Harness | 页面按当前数据生成预设 |
| 设备 | 我的设备、全部、按连接状态 | 页面内置筛选 |
| 模型 | 我使用的、全部、执行失败、未上报 | 页面内置筛选 |
| 资产 | 我的资产、全部、按 Skill 或文件资产筛选 | 页面内置筛选 |
| 导航 | 手机底栏、电脑左侧栏 | 两套个人配置分别写入 `views` |

问题的个人视图仅对创建者可见，公共视图在同一工作区内共享配置。Server 仍以每个访问者的身份查询问题。例如「我创建的」中的「我」指当前查看者。列表实时读取资源与运行状态。

### 数据库表

所有已保存视图都存入 [`views`](../../../server/internal/database/models/views.go)。联合主键为 `(workspace_id, kind, owner, view_key)`，`owner` 是账号 ID。`name` 和 `public` 保存显示名称和共享范围，`config` 保存 JSON 配置。

| `kind` | `view_key` | `config` |
| --- | --- | --- |
| `issue` | 每个保存视图的 UUID | `created_by`、`follower`、`conversation_member`、`match_any_person`、`status`、`execution` 及 `layout`（列表或看板） |
| `navigation` | `mobile` 或 `desktop` | `items` 有序数组，分别记录手机固定项及电脑完整入口顺序 |

两套导航配置都属于登录账号，在同一个工作区里可以跨设备取回。手机未保存时默认固定「探索」和「智能体」，其余入口可从「更多」进入。电脑未保存时按默认顺序展示全部入口。其他模块如开放自定义视图，可以在同一张表中增加对应的 `kind`。

### 接口

| 场景 | 方法 | 路径 |
| --- | --- | --- |
| 读取视图 | `GET` | `/api/workspaces/{workspace_id}/views?kind={kind}`，可加 `key` 筛选 |
| 保存视图 | `POST` | `/api/workspaces/{workspace_id}/views` |
| 删除本人保存的问题视图 | `DELETE` | `/api/workspaces/{workspace_id}/views/{key}` |

读取返回视图数组，每条记录包含 `kind`、`key`、`owner`、`name`、`public` 和 `config`。保存返回单条视图。

- **问题**填写 `kind: "issue"`、名称、共享范围和筛选配置，Server 分配 UUID。读取时能看到自己的视图和工作区公共视图。
- 人员条件保存所选账号的 ID。公共视图按同一组账号筛选，条目读取权限仍取决于查看者。设 `match_any_person: true` 时，已填写的人员条件匹配任一个即可，状态与执行状态仍需同时满足。打开历史个人范围视图时，页面以视图所有者的账号填入对应条件。
- **导航**填写 `kind: "navigation"`，以 `key: "mobile"` 或 `key: "desktop"` 定位当前账号的配置，`config` 里提交 `{"items":["explore","agents"]}` 这类有序列表。手机可保存空列表，仍可从「更多」进入全部功能。桌面提交六个入口的完整顺序。

新增可保存视图的模块时，为它注册 `kind` 和配置校验即可沿用这组接口。

### 相关文档

- [问题使用说明](../../server/issues/use/readme.md)
- [会话设计](../conversationService/readme.md)

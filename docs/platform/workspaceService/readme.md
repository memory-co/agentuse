## workspaceService · 工作空间服务

**工作空间是 Server 上业务数据的归属和访问边界。** 同一个人可以用同一个账号参与多个团队，在一个空间管理成员，在另一个空间参与会话。界面里的「工作区」指的就是这个 Workspace。

[![同一账号在 Default 中是管理员，在 Research 中是普通成员。两个空间分别拥有自己的业务记录。](./topology.svg)](./topology.svg)

### 1. 初始化和成员角色

- v4 从空库初始化，并创建 ID 为 `default`、名称为 `Default` 的工作空间。额外的工作空间由实例管理员创建，创建者同时成为新空间的首位管理员。工作空间名称和链接使用的 ID 均在创建时确定。
- 一个账号通过 `namespace_members` 加入多个工作空间。`admin` 和 `user` 是成员在该空间里的角色。工作空间管理员可以添加或移除成员以及调整角色。移除或降级后，空间必须仍有一名管理员。
- 实例角色用于创建工作空间和实例级运维。访问空间内的业务接口时，Server 先确认调用者在该空间的成员资格和角色，再检查具体资源的所有者或参与者权限。

### 2. 数据归属和连接

会话、问题、设备、Agent、资产 和执行记录归属各自的 `namespace`。绑定问题和会话、为 Agent 选择设备等操作按同一空间校验目标记录。账号身份在实例内通用，账号加入的工作空间和各空间角色由 `namespace_members` 记录。

浏览器从 `GET /api/v1/namespaces` 获取当前账号加入的空间。深链接使用 `/{namespace}/...`，业务请求使用 `/apis/agentuse.net/v1/namespaces/{namespace}/...`。从头像菜单切换空间时，前端切换查询缓存和浏览器 WebSocket 订阅。通知指向该空间里发生变化的资源，读取详情时再检查权限。

`{namespace}` 填工作区标识（如 `default`），数据库也使用 `namespace`。网页读取 Namespace 列表，创建工作区时发送 `Accept: application/vnd.agentuse.dto+json`。

同一 Client 可以用同一 Server 地址接入多个工作空间。每个接入有独立的设备 ID、凭据和 WebSocket，Server 从认证后的设备身份确定空间。本机执行容量由同一个 Client 进程统一管理。[设备服务与多空间接入](../deviceService/readme.md)

### 路由与分类

空间管理员在 **设置 → 常规 → 路由与分类** 中管理菜单。[路由服务](../routerService/readme.md)统一存储主模块和分类的名称、图标、网页路径及历史别名。空间列表的 `status.routes` 返回完整路由。条目定义和导航字段由主模块的路由配置生成。

### 3. 数据库表

| 表 | 主键与关键关联 | 职责 |
| --- | --- | --- |
| [`v2_namespaces`](../../../server/internal/database/models/namespaces.go) | `id`，创建者 `created_by` | 空间身份与创建记录 |
| [`namespace_members`](../../../server/internal/database/models/namespace_members.go) | `(namespace, user_id)` | 账号的成员资格和空间角色 |

`namespace_members.user_id` 关联实例级账号。账号身份和凭据由用户服务管理。[用户服务](../userService/readme.md)

### 4. 接口

| 场景 | 方法与路径 |
| --- | --- |
| 列出当前账号加入的空间 | `GET /api/v1/namespaces` |
| 创建空间 | `POST /api/v1/namespaces`，需要实例管理员权限 |
| 添加现有账号或调整角色 | `PUT /api/v1/namespaces/{namespace}/members/{id}` |
| 移除成员 | `DELETE /api/v1/namespaces/{namespace}/members/{id}` |
| 设置条目定义和菜单别名 | `PUT /api/v1/namespaces/{namespace}/item-definition` |
| 读取与保存路由和分类 | `GET` / `PUT /api/v1/namespaces/{namespace}/routers` |

成员管理需要目标空间的管理员权限。[Server API](../../server/api.md) · [会话服务](../conversationService/readme.md) · [视图服务](../viewService/readme.md)

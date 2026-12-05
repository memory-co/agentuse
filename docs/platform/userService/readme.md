## userService · 用户服务

**同一个账号在 Server 实例内只需要一套登录凭据，可以加入多个工作空间。** 用户服务管理账号身份和令牌。请求进入某个工作空间后，Server 再按该空间的成员角色和资源权限判断能做什么。

### 账号和成员身份

- 账号 ID 在同一 Server 实例内唯一。创建时可以用接入方已有的用户 ID，省略时由 Server 生成 UUID。用户名在实例内唯一。
- 创建账号时，Server 同时为它建立所在工作空间的成员记录。在工作空间内创建的账号拥有普通实例角色，可以在该空间被设为管理员。
- 已有账号加入另一个空间时，工作空间服务添加一条成员记录。一个账号在 Default 可以是管理员，在另一个空间可以是普通成员。[工作空间服务](../workspaceService/readme.md)

### 登录和凭据

1. 创建账号后，Server 返回明文登录令牌和登录链接，数据库保存令牌哈希。安装时配置的管理员登录密码也走同一凭据校验。
2. 网页登录后使用 HttpOnly Cookie。SDK 或 API 调用使用 `Authorization: Bearer <token>`。Server 每次请求都通过当前令牌确认账号。
3. 重置令牌后，旧令牌及使用它的 Cookie 立即失效。网页退出只清除当前浏览器的 Cookie。

### 数据库表

| 表结构源码 | 主键 | 职责 |
| --- | --- | --- |
| [`users`](../../../server/internal/database/models/users.go) | `id` | 保存用户名、实例角色、账号记录归属的 `workspace_id` 和 `token_hash` |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | 保存账号在各空间里的成员资格及空间角色 |

### 接口

| 场景 | 方法与路径 |
| --- | --- |
| 网页登录、退出 | `POST /api/login`、`POST /api/logout` |
| 读取当前账号 | `GET /api/me` |
| 列出成员或创建账号并加入空间 | `GET` / `POST /api/workspaces/{workspace_id}/users`，需空间管理员 |
| 重置该空间内成员的登录令牌 | `POST /api/workspaces/{workspace_id}/users/{id}/token`，需实例管理员并满足该空间的管理权限 |

工作空间管理员可在支持的业务接口上通过 `X-Agentuse-User` 代为工作空间里的另一名成员。Server 先核验登录者和目标成员，再以目标成员身份处理该业务请求。[Server API](../../server/api.md)

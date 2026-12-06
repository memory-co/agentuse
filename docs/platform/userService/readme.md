## userService · 用户服务

**同一个账号用邮箱在 Server 实例内登录，可以加入多个工作空间。** 用户服务管理账号身份和登录凭据。请求进入某个工作空间后，Server 再按该空间的成员角色和资源权限判断能做什么。

### 账号和成员身份

- 账号 ID 在同一 Server 实例内唯一。创建时可以用接入方已有的用户 ID，省略时由 Server 生成 UUID。用户名在实例内唯一。
- 创建账号时，Server 同时为它建立所在工作空间的成员记录。在工作空间内创建的账号拥有普通实例角色，可以在该空间被设为管理员。
- 已有账号加入另一个空间时，工作空间服务添加一条成员记录。一个账号在 Default 可以是管理员，在另一个空间可以是普通成员。[工作空间服务](../workspaceService/readme.md)

### 登录和凭据

1. 管理员填写成员邮箱，Server 创建账号和工作空间成员记录，回传一次性密码供管理员复制转交。同一实例的邮箱唯一，匹配时忽略大小写。
2. 用户输入邮箱和一次性密码，先设置自己的常用密码。Server 在同一事务中写入常用密码哈希、清除一次性密码哈希并建立浏览器会话。之后用邮箱和常用密码登录。
3. 浏览器通过 HttpOnly Cookie 使用会话，退出后服务端撤销该会话。SDK 和 API 调用使用独立的 `Authorization: Bearer <token>` 凭据。
4. 已有账号可先使用原凭据登录，再在个人资料里设置邮箱和常用密码。邮箱配置完成后，网页使用邮箱登录，已有 API 令牌仍可用于集成。

### 数据库表

| 表结构源码 | 主键 | 职责 |
| --- | --- | --- |
| [`users`](../../../server/internal/database/models/users.go) | `id` | 保存用户名、实例角色、唯一邮箱及三个独立字段 `token_hash`、`one_time_password_hash` 和 `password_hash` |
| [`workspace_members`](../../../server/internal/database/models/workspace_members.go) | `(workspace_id, user_id)` | 保存账号在各空间里的成员资格及空间角色 |
| [`browser_sessions`](../../../server/internal/database/models/browser_sessions.go) | `token_hash` | 关联账号和会话到期时间 |

### 接口

| 场景 | 方法与路径 |
| --- | --- |
| 按邮箱邀请成员 | `POST /api/workspaces/{workspace_id}/users/invitations`，需空间管理员 |
| 邮箱登录、首次改密 | `POST /api/login/email`。验证一次性密码后，带 `new_password` 再次提交 |
| 为已有账号设置邮箱登录 | `POST /api/me/password` |
| 网页退出 | `POST /api/logout` |
| 读取当前账号 | `GET /api/me` |
| 列出成员或创建账号并加入空间 | `GET` / `POST /api/workspaces/{workspace_id}/users`，需空间管理员 |
| 重置该空间内成员的登录令牌 | `POST /api/workspaces/{workspace_id}/users/{id}/token`，需实例管理员并满足该空间的管理权限 |

工作空间管理员可在支持的业务接口上通过 `X-Agentuse-User` 代为工作空间里的另一名成员。Server 先核验登录者和目标成员，再以目标成员身份处理该业务请求。[Server API](../../server/api.md)

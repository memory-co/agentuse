## itemService · 条目服务

条目记录一项工作，包括目标、验收标准和已确认的进展。不同工作区可以把它叫作「问题」或「需求」，共用同一套正文、状态、关联和会话能力。

### 工作区定义与 URL

工作区管理员在 **设置 → 工作区 → 常规** 中保存 `item_code` 和 `item_name`。默认是 `issue` 和「问题」。显示名称用于导航、列表和会话中的切换按钮。代码是实际路径段，例如设置为 `requirement` 后，列表地址为 `/{workspace_id}/requirement`，详情为 `/{workspace_id}/requirement/{issue_id}`。修改定义保留所有条目编号和内容。

代码以小写字母开头，可包含小写字母、数字和连字符，最多 32 个字符，避开系统保留路径。已有 `/issues` 网页链接会转到当前代码，稳定的 `/api/issues` 接口及工作区下的 `/issues` API 继续服务 SDK。

### 会话、关联与删除

同一工作区、同一所有者的条目与会话可独立创建，然后一对一绑定。已绑定条目在会话空闲或结束后可关闭。关闭后仍可补充备注或接收在途回报，重开后可以继续派活。[会话服务](../conversationService/readme.md)

条目之间使用双向弱关联。同一对只存一行，两个条目各自维护状态、正文和会话。双方可访问时才能建立关联。解除关联只隐藏这条关联。删除条目时软删除条目记录，保留正文版本、进展和关联；列表和关联视图只显示仍有效的条目。绑定会话继续按会话的删除规则清理。

条目编号是随机八位数字，碰撞时重新取号，条目表主键负责防重。软删除的记录继续占用原编号。升级会把旧父子关系转成普通关联，并把曾分配但已硬删除的编号保留为已删除记录。

### 数据库表

| 表 | 关键字段 | 职责 |
| --- | --- | --- |
| [`workspaces`](../../../server/internal/database/models/workspaces.go) | `item_code`、`item_name` | 工作区的路径代码和显示名称 |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id`、`workspace_id`、`conversation_id`、`deleted_at` | 条目身份、会话绑定、状态和删除标记 |
| [`item_relations`](../../../server/internal/database/models/item_relations.go) | `(workspace_id, item_id, related_item_id)` | 两个编号按升序存储，形成唯一的双向关联 |
| [`issue_versions`](../../../server/internal/database/models/issue_versions.go) | `(issue_id, version)` | 正文版本与作者、来源消息 |
| [`issue_updates`](../../../server/internal/database/models/issue_updates.go) | `update_id`、`(issue_id, seq)` | 有序进展及发布、编辑记录 |
| [`issue_update_messages`](../../../server/internal/database/models/issue_update_messages.go) | `(update_id, message_id)`、`position` | 进展引用的原消息与顺序 |

正文修改基于当前版本号。活动根协作 Run 可发布进展并引用已保存的会话消息。

### 接口

以下路径以 `/api/workspaces/{workspace_id}` 为前缀。下表以 `/{item_code}` 表示实际条目路径。

| 场景 | 方法与路径 |
| --- | --- |
| 配置工作区条目 | `PUT /item-definition`，提交 `item_code` 和 `item_name` |
| 创建、列表和详情 | `POST /{item_code}`、`GET /{item_code}`、`GET /{item_code}/{issue_id}` |
| 查询和修改关联 | `GET /{item_code}/{issue_id}/relations`、`PUT` 或 `DELETE /{item_code}/{issue_id}/relations/{related_id}` |
| 绑定会话与反查 | `PUT /{item_code}/{issue_id}/conversation`、`GET /conversations/{id}/issue` |
| 正文、消息和进展 | 在 `/{item_code}/{issue_id}` 下使用 `/body`、`/versions`、`/messages` 和 `/updates` |
| 关闭、重开和软删除 | `POST /{item_code}/{issue_id}/close`、`POST /{item_code}/{issue_id}/reopen`、`DELETE /{item_code}/{issue_id}` |

[条目使用说明](../../server/issues/use/readme.md) · [工作空间服务](../workspaceService/readme.md) · [API 文档](../../server/api.md)

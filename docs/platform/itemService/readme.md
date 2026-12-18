## itemService · 条目服务

条目记录一项工作，包括目标、验收标准和已确认的进展。不同工作区可以把它叫作「问题」或「需求」，共用同一套正文、状态、关联和会话能力。

### 工作区定义与 URL

工作区管理员在 **设置 → 工作区 → 常规** 中保存 `item_code`、`item_name` 和 `item_icon`。默认是 `issue`、「问题」和清单图标（`list-checks`）。图标用于桌面与手机的条目导航，可在图标网格里分类浏览或搜索本版 Lucide 图标库。显示名称用于导航、列表和会话中的切换按钮。代码是实际路径段，例如设置为 `requirement` 后，列表地址为 `/{namespace}/requirement`，详情为 `/{namespace}/requirement/{issue_id}`。修改定义保留所有条目编号和内容。

代码以小写字母开头，可包含小写字母、数字和连字符，最多 32 个字符，避开系统保留路径。已有 `/issues` 网页链接会转到当前代码。SDK 和 kubectl 可使用固定资源名 `items`，例如 `GET /apis/agentuse.net/v1/namespaces/default/items`。

### 会话、关联与删除

同一工作区、同一所有者的条目与会话可独立创建，然后一对一绑定。已绑定条目在会话空闲或结束后可关闭。关闭后仍可补充备注或接收在途回报，重开后可以继续派活。[会话服务](../conversationService/readme.md)

从会话关联已有条目时，选择器通过 `GET /items` 传入 `unbound=true` 和会话所有者的 `created_by`。可选的 `search` 按标题或八位编号片段匹配，编号前可带 `#`。会话尚未空闲或结束时只查询开放条目。筛选先于分页执行，提交关联时再次校验双方状态。

点击 **自动创建** 会向 `POST /conversations/{id}/messages` 发送一条带 `create_item: true` 的用户指令，指定一个智能体。收到指令的活动运行可执行 `context item create --title '标题' -- '正文'`。该命令固定使用 `item`，与空间的 `item_code` 无关。服务端在同一事务中创建条目、保存第一版正文并绑定当前会话。所有者是会话所有者，正文作者为该智能体。

条目之间使用双向弱关联。同一对只存一行，两个条目各自维护状态、正文和会话。双方可访问时才能建立关联。解除关联只隐藏这条关联。删除条目时软删除条目记录，保留正文版本、进展和关联；列表和关联视图只显示仍有效的条目。绑定会话继续按会话的删除规则清理。

条目编号是随机八位数字，碰撞时重新取号，条目表主键负责防重。软删除的记录继续占用原编号。升级会把旧父子关系转成普通关联，并把曾分配但已硬删除的编号保留为已删除记录。

### 创建人和关注人

创建时将发起账号写入 `issues.owner`，API 的 `created_by` 始终取该值。创建人或工作区管理员可添加和移除关注人，每位关注人可以修改自己的通知范围或取消关注。能查看条目的成员可以自行关注。新增关注从后续活动开始。

- `updates` 接收新增评论以及进展发布或编辑的提醒。
- `conversation` 同时接收关联会话的新消息提醒，包括智能体回复。自己发出的内容沿用收件箱规则。

工作区成员都可以读取条目、动态、关联会话及其子会话，也可以发表评论。编辑条目正文、管理标签和绑定会话继续按条目创建者与工作区管理员权限执行。条目关注提醒在收件箱的「关注动态」中显示，按活动类型记录未读进度。动态或消息与收件记录在同一事务中保存，提交后通过 WebSocket 提示浏览器刷新。离开工作区时清理对应的关注记录。

### 动态与评论

「动态」按顺序展示进展和评论。普通评论只写入条目动态，任何条目都可以发表评论。已绑定会话的开放条目支持在评论中 @ 可用的智能体。服务端在同一事务中保存评论和关联会话消息，通过既有的会话调度执行智能体。客户端可以用同一个评论 ID 重试发布。

智能体的回复按话题显示在发起评论下方，并链接到会话中的原消息。单线程会话使用接收评论的 Run 的最终回复。多线程会话沿委派的子轮次和管理者接收的回报继续追踪，等管理者汇总完成后展示最终回复。历史进展、引用和序号继续保留。[评论发布](../../../server/internal/service/item/comments.go) · [回复关联](../../../server/internal/service/item/comment_replies.go)

### 标签

一个条目可以关联多个标签。条目创建人和工作区管理员在详情的「标签」中选择已有标签，或输入新名称后创建并添加。标签目录在同一工作区内复用，名称去除首尾空白并按大小写无关的方式去重。移除标签只解除当前条目的关联，标签仍可用于其他条目和已保存视图。

条目列表支持 `field: "tag"` 与标签 ID 组成的条件。先按读取权限限定条目，再按标签关联过滤并分页。同组放入多个标签条件时需同时具备这些标签。需要匹配任一标签时，把它们放进不同的「或」条件组。[视图服务](../viewService/readme.md)

### 数据库表

| 表 | 关键字段 | 职责 |
| --- | --- | --- |
| [`workspaces`](../../../server/internal/database/models/workspaces.go) | `item_code`、`item_name`、`item_icon` | 工作区的路径代码、显示名称和导航图标 |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id`、`workspace_id`、`owner`、`conversation_id`、`deleted_at` | 条目身份、创建人、会话绑定、状态和删除标记 |
| [`item_followers`](../../../server/internal/database/models/item_followers.go) | `(workspace_id, item_id, user_id)`、`level` | 每人一条关注记录，保存通知范围及各类活动的未读进度 |
| [`item_tags`](../../../server/internal/database/models/item_tags.go) | `id`、`(workspace_id, name_key)` | 工作区标签目录与规范化名称 |
| [`item_tag_assignments`](../../../server/internal/database/models/item_tags.go) | `(workspace_id, item_id, tag_id)` | 条目和标签的多对多关联 |
| [`item_relations`](../../../server/internal/database/models/item_relations.go) | `(workspace_id, item_id, related_item_id)` | 两个编号按升序存储，形成唯一的双向关联 |
| [`issue_versions`](../../../server/internal/database/models/issue_versions.go) | `(issue_id, version)` | 正文版本与作者、来源消息 |
| [`issue_updates`](../../../server/internal/database/models/issue_updates.go) | `update_id`、`(issue_id, seq)`、`kind`、`conversation_message_id` | 有序进展和评论，带智能体的评论引用会话消息 |
| [`issue_update_messages`](../../../server/internal/database/models/issue_update_messages.go) | `(update_id, message_id)`、`position` | 进展引用的原消息与顺序 |

在右侧属性中点击版本号，可以分页查看历史正文和作者。窄屏上先展开条目属性。预览旧版不影响当前正文和编辑草稿。正文修改基于当前版本号。活动根协作 Run 可发布进展并引用已保存的会话消息。

### 接口

通过 `PUT /api/v1/namespaces/{namespace}/item-definition` 设置 `item_code` 和 `item_name`，可带 `item_icon` 更新图标。

以下路径以 `/apis/agentuse.net/v1/namespaces/{namespace}` 为前缀。下表以 `/{item_code}` 表示实际条目路径。

下表使用业务格式，请在请求中加入 `Accept: application/vnd.agentuse.dto+json`。使用 kubectl 时，资源名称和字段见[云原生操作平面](../cloudNativeControlPlane/readme.md)。

| 场景 | 方法与路径 |
| --- | --- |
| 创建、列表和详情 | `POST /{item_code}`、`GET /{item_code}`、`GET /{item_code}/{issue_id}` |
| 查询和修改关注 | `GET /{item_code}/{issue_id}/followers`、`PUT` 或 `DELETE /{item_code}/{issue_id}/followers/{user_id}` |
| 读取和标记关注动态 | `GET /{item_code}/inbox`、`PUT /{item_code}/{issue_id}/inbox/read`，提交 `kind` 和 `activity_seq` |
| 标签目录与标记 | `GET /{item_code}/tags`、`PUT /{item_code}/{issue_id}/tags`（提交 `name`）、`DELETE /{item_code}/{issue_id}/tags/{tag_id}` |
| 查询和修改关联 | `GET /{item_code}/{issue_id}/relations`、`PUT` 或 `DELETE /{item_code}/{issue_id}/relations/{related_id}` |
| 绑定会话与反查 | `PUT /{item_code}/{issue_id}/conversation`、`GET /conversations/{id}/issue` |
| 发表评论 | `POST /{item_code}/{issue_id}/comments`，提交 `body`，可带 `id` 和 `to_agent_ids` |
| 正文、消息和动态 | 在 `/{item_code}/{issue_id}` 下使用 `/body`、`/versions`、`/messages` 和 `/updates` |
| 关闭、重开和软删除 | `POST /{item_code}/{issue_id}/close`、`POST /{item_code}/{issue_id}/reopen`、`DELETE /{item_code}/{issue_id}` |

[条目使用说明](../../server/issues/use/readme.md) · [工作空间服务](../workspaceService/readme.md) · [API 文档](../../server/api.md)

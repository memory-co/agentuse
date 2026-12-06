## issueService · 问题服务

问题记录一件要交付的事，包括目标、验收标准和已经确认的进展。用户可以先写清楚目标，等需要让 Agent 执行时再绑定会话。协调 Agent 可以把几条对话中的结论整理成一条进展，并保留来源消息，便于验收时追溯。

### 问题与会话

两者可以独立创建。同一工作区、同一所有者的问题和会话可以建立一对一绑定。问题用可空且唯一的 `issues.conversation_id` 保存关联，会话响应通过反查提供 `issue_id`。同一对重复绑定返回已有关系。

问题的状态是开放或关闭。绑定会话须已空闲或完成才能关闭问题。关闭后仍可记备注和接收入途回报，重新派活前需重开问题。问题的父子关系用来拆分工作，每个子问题可单独绑定会话。执行过程中由 Agent 创建的子会话独立管理。删除绑定的一方会按会话删除规则清理双方，直接子问题移到根列表。[会话服务](../conversationService/readme.md)

### 正文与进展

正文保存目标和验收标准。修改时提交当前版本号，正文变化才生成新版本。并发编辑发现版本已更新时，Server 返回冲突。进展（Update）是组织后的阶段性结论。活动根协作 Run 可发布或编辑进展，并链接当前会话中已保存的消息。

### 数据库表

| 表 | 关键字段 | 职责 |
| --- | --- | --- |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id`、`workspace_id`、`parent_issue_id`、`conversation_id`、`status`、`version` | 问题归属、层级、会话绑定和当前正文版本 |
| [`issue_numbers`](../../../server/internal/database/models/issue_numbers.go) | `issue_id`、`workspace_id` | 编号分配记录 |
| [`issue_versions`](../../../server/internal/database/models/issue_versions.go) | `(issue_id, version)`、`body`、作者和来源消息 | 正文版本历史 |
| [`issue_updates`](../../../server/internal/database/models/issue_updates.go) | `update_id`、`(issue_id, seq)`、`summary` | 有序进展和发布、编辑记录 |
| [`issue_update_messages`](../../../server/internal/database/models/issue_update_messages.go) | `(update_id, message_id)`、`position` | 进展所引用的原消息与顺序 |

### 接口

以下路径均位于 `/api/workspaces/{workspace_id}` 下。

| 场景 | 方法与路径 |
| --- | --- |
| 创建、列表和详情 | `POST /issues`、`GET /issues`、`GET /issues/{issue_id}` |
| 绑定会话与反查 | `PUT /issues/{issue_id}/conversation`、`GET /conversations/{id}/issue` |
| 修改正文和查看历史 | `PATCH /issues/{issue_id}/body`、`GET /issues/{issue_id}/versions`、`GET /issues/{issue_id}/versions/{version}` |
| 查看来源消息与进展 | `GET /issues/{issue_id}/messages`、`GET /issues/{issue_id}/updates`、`GET /issues/{issue_id}/updates/{update_id}` |
| 发布或编辑进展 | `POST /issues/{issue_id}/updates`、`PATCH /issues/{issue_id}/updates/{update_id}` |
| 关闭、重开和删除 | `POST /issues/{issue_id}/close`、`POST /issues/{issue_id}/reopen`、`DELETE /issues/{issue_id}` |

[问题使用说明](../../server/issues/use/readme.md) · [问题与协作会话](../../server/issues.md) · [API 文档](../../server/api.md)

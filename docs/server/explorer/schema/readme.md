## 探索中的对象

| 对象 | 作用 |
| --- | --- |
| Workspace | 会话、消息和执行记录所属的工作区。 |
| Conversation | 保存对话历史，用 `id` 标识。协作会话可以有子会话。 |
| Message | 会话里的一条消息。可以包含附件，以及 Agent 或用户收件人。 |
| Run | 一次实际执行。Client 受理后才会产生 Run ID。 |
| Issue | 可独立记录目标和进展。与 Conversation 显式绑定后是一对一关系。 |

### 从消息到执行

发送时用 `to_agent_ids` 指定执行本条消息的 Agent。用户收件人用 `to_user_ids` 指定。附件通过 `attachment_ids` 引用。会话和 Run 的状态各自记录，排查执行问题时可以在会话中打开相应的 **运行详情**。

[会话的平台设计](../../../platform/conversationService/readme.md)

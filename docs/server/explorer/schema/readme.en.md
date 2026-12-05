## Objects in Explore

| Object | Purpose |
| --- | --- |
| Workspace | Owns the conversations, messages, and execution records. |
| Conversation | Stores the dialogue and has an `id`. Collaborative conversations can have child conversations. |
| Message | An entry in the conversation with optional attachments and Agent or user recipients. |
| Run | An actual execution. A Run ID is assigned after the Client accepts the work. |
| Issue | Tracks goals and progress independently. An explicit binding creates a one-to-one relationship with a conversation. |

### From message to execution

Use `to_agent_ids` for the Agents that should execute the message, `to_user_ids` for user recipients, and `attachment_ids` for attached files. Conversation and Run statuses are tracked separately. Open **Run details** in the conversation to investigate a specific execution.

[Conversation design](../../../platform/conversationService/readme.en.md)

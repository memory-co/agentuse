## issueService · Issue service

An Issue records work to deliver, including its objective, acceptance criteria, and confirmed progress. A user can write down the goal first and attach a conversation when the work needs an Agent. The coordinating Agent can summarize findings from several messages in an Update and cite those messages for review.

### Issues and conversations

An Issue and a Conversation can each be created on their own. An Issue and a Conversation in the same workspace and with the same owner can form a one-to-one binding. The nullable, unique `issues.conversation_id` stores the binding. Conversation responses look it up and expose `issue_id`. Binding the same pair again returns the existing relationship.

An Issue can be open or closed. A bound conversation must be idle or resolved before its Issue closes. While closed, the conversation still accepts notes and results already in flight. Reopen the Issue to dispatch new work. Child Issues break down the work and can each have their own bound conversation. Agent-created execution branches have their own lifecycle. Deleting either side of a binding removes both under the conversation deletion rules. Direct child Issues move to the root list. [Conversation service](../conversationService/readme.en.md)

### Body and Updates

The Issue body holds the objective and acceptance criteria. An edit supplies the current version and creates a new version when the body changes. The Server returns a conflict if a concurrent edit has advanced the version. An Update captures progress. An active root collaborative Run can publish or edit an Update and cite messages already saved in the bound conversation.

### Database tables

| Table | Key fields | Responsibility |
| --- | --- | --- |
| [`issues`](../../../server/internal/database/models/issues.go) | `issue_id`, `workspace_id`, `parent_issue_id`, `conversation_id`, `status`, `version` | Ownership, hierarchy, conversation binding, and current body version |
| [`issue_numbers`](../../../server/internal/database/models/issue_numbers.go) | `issue_id`, `workspace_id` | Issue number allocation |
| [`issue_versions`](../../../server/internal/database/models/issue_versions.go) | `(issue_id, version)`, `body`, author, source messages | Issue body history |
| [`issue_updates`](../../../server/internal/database/models/issue_updates.go) | `update_id`, `(issue_id, seq)`, `summary` | Ordered progress with publication and editing metadata |
| [`issue_update_messages`](../../../server/internal/database/models/issue_update_messages.go) | `(update_id, message_id)`, `position` | Source messages cited by Updates and their ordering |

### API

All paths are under `/api/workspaces/{workspace_id}`.

| Task | Method and path |
| --- | --- |
| Create, list, or read Issues | `POST /issues`, `GET /issues`, `GET /issues/{issue_id}` |
| Bind or find a conversation | `PUT /issues/{issue_id}/conversation`, `GET /conversations/{id}/issue` |
| Edit the body or read history | `PATCH /issues/{issue_id}/body`, `GET /issues/{issue_id}/versions`, `GET /issues/{issue_id}/versions/{version}` |
| Read source messages and Updates | `GET /issues/{issue_id}/messages`, `GET /issues/{issue_id}/updates`, `GET /issues/{issue_id}/updates/{update_id}` |
| Publish or edit an Update | `POST /issues/{issue_id}/updates`, `PATCH /issues/{issue_id}/updates/{update_id}` |
| Close, reopen, or delete | `POST /issues/{issue_id}/close`, `POST /issues/{issue_id}/reopen`, `DELETE /issues/{issue_id}` |

[How to use Issues](../../server/issues/use/readme.en.md) · [API reference](../../server/api.md)

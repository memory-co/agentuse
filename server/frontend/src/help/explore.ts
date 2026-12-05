import { BookOpen, Braces, CircleHelp, Plug } from 'lucide-react';
import type { HelpTopic } from '@/components/PageHelp';
import type { Locale } from '@/lib/i18n';

export const exploreHelp = {
  zh: [
    {
      id: 'guide',
      icon: BookOpen,
      title: '使用说明',
      summary: '开始一次探索，查看进度并继续对话',
      body: `## 开始一次探索

1. 在左上角切换到要使用的工作区，然后点 **开始探索**。
2. 选择 **单体模式** 让 Agent 在当前会话中处理问题，或选 **协作模式** 让协调 Agent 把任务交给子会话并汇总结果。
3. 选中要执行的 Agent，描述目标、约束和你希望拿到的结果。需要提供背景时，可以随消息添加附件。
4. 发送后留在会话里查看进展，或稍后从 **收件箱** 打开。Agent 提出问题时，可以在会话里回答。

### 从哪里继续

- **收件箱** 列出你在当前工作区创建或拥有的会话。
- **概况** 显示当前工作区里你自己的会话状态和已上报的 Token 活动。
- 需要跟踪长期目标时，可以把会话绑定到一个 Issue，然后从 Issue 详情切回对话。`,
    },
    {
      id: 'integration',
      icon: Plug,
      title: '对接集成',
      summary: '接入 Client、配置 Agent，或通过 API 发起探索',
      body: `## 接入一台执行设备

1. 打开 **设置 → 设备与 Harness**，创建设备并复制注册命令。
2. 在要执行任务的电脑上运行命令。Client 会连接到当前工作区，在线后会报告本机检测到的 Harness。
3. 启用所需的 Harness，再到 **Agent** 创建 Agent，选中对应设备和 Harness。回到探索就可以选择这个 Agent。

### 从自己的应用发起探索

先用工作区路径创建会话，再发消息。用可访问该工作区的账号令牌认证。将示例里的工作区、会话和 Agent ID 换成你的实际值。

- \`POST /api/workspaces/{workspace_id}/conversations\`，请求体可用 \`{"mode":"single"}\`。
- \`POST /api/workspaces/{workspace_id}/conversations/{id}/messages\`，请求体示例如下。

\`\`\`json
{
  "prompt": "梳理这份材料中尚待确认的问题",
  "to_agent_ids": ["reviewer"]
}
\`\`\`

[打开当前 Server 的 API 文档](/api/docs)`,
    },
    {
      id: 'data',
      icon: Braces,
      title: '数据结构',
      summary: '了解会话、消息、执行与 Issue 的关系',
      body: `## 探索中的对象

| 对象 | 作用 |
| --- | --- |
| Workspace | 会话、消息和执行记录所属的工作区。 |
| Conversation | 保存对话历史，用 \`id\` 标识。协作会话可以有子会话。 |
| Message | 会话里的一条消息。可以包含附件，以及 Agent 或用户收件人。 |
| Run | 一次实际执行。Client 受理后才会产生 Run ID。 |
| Issue | 可独立记录目标和进展。与 Conversation 显式绑定后是一对一关系。 |

### 从消息到执行

发送时用 \`to_agent_ids\` 指定执行本条消息的 Agent。用户收件人用 \`to_user_ids\` 指定。附件通过 \`attachment_ids\` 引用。会话和 Run 的状态各自记录，排查执行问题时可以在会话中打开相应的 **运行详情**。`,
    },
    {
      id: 'faq',
      icon: CircleHelp,
      title: '常见问题',
      summary: '排查找不到 Agent、发送后未执行等情况',
      body: `## 常见问题

### 为什么选不到 Agent？

先确认当前工作区是否正确，再到 **Agent** 检查该 Agent 是否已创建。若 Agent 已存在，检查设备是否在线、所选 Harness 是否可用且已启用。

### 为什么消息发出后没有开始执行？

看一下发送前是否选了 Agent 收件人。没有 Agent 收件人的消息会保留在会话里。若已经选择，打开运行状态或消息上的错误提示，检查是否仍在派发、设备是否离线。

### 会话在等什么？

当执行器需要人工输入时，打开会话，按待回复项提供信息。若列表里找不到会话，检查左上角的工作区是否和发起时一致。`,
    },
  ],
  en: [
    {
      id: 'guide',
      icon: BookOpen,
      title: 'Getting started',
      summary: 'Start an exploration, follow progress, and continue the conversation',
      body: `## Start an exploration

1. Use the workspace switcher in the upper left and select **Start exploring**.
2. Choose **Single** to have Agents work in the current conversation. Choose **Collaborative** when you want a coordinating Agent to delegate through child conversations and bring the results together.
3. Select the Agents that should run. Describe your goal, constraints, and expected result. Attach files if they provide useful context.
4. Follow progress in the conversation or return to it from your **Inbox**. If an Agent asks a question, reply in the conversation.

### Pick up where you left off

- **Inbox** shows conversations you started or own in the current workspace.
- **Overview** shows the status of your conversations in this workspace and the token activity reported for them.
- To track a longer-term goal, bind the conversation to an Issue. You can switch back to the conversation from the Issue detail.`,
    },
    {
      id: 'integration',
      icon: Plug,
      title: 'Integration',
      summary: 'Connect a Client, configure an Agent, or send requests through the API',
      body: `## Connect a device

1. Open **Settings → Devices & Harnesses**, add a device, and copy its registration command.
2. Run the command on the computer that will execute tasks. The Client connects to the current workspace and reports the harnesses it found.
3. Enable the harness you want, then open **Agents** and create an Agent using that device and harness. The Agent is then available in Explore.

### Start an exploration from your app

Create a conversation using the workspace-scoped API, then send a message. Authenticate with an account token that can access the workspace. Replace the workspace, conversation, and Agent IDs with your own values.

- \`POST /api/workspaces/{workspace_id}/conversations\` with a body such as \`{"mode":"single"}\`.
- \`POST /api/workspaces/{workspace_id}/conversations/{id}/messages\` with a body like this.

\`\`\`json
{
  "prompt": "List the open questions in this material",
  "to_agent_ids": ["reviewer"]
}
\`\`\`

[Open the API docs for this server](/api/docs)`,
    },
    {
      id: 'data',
      icon: Braces,
      title: 'Data structure',
      summary: 'See how conversations, messages, runs, and Issues fit together',
      body: `## Objects in Explore

| Object | Purpose |
| --- | --- |
| Workspace | Owns the conversations, messages, and execution records. |
| Conversation | Stores the dialogue and has an \`id\`. Collaborative conversations can have child conversations. |
| Message | An entry in the conversation with optional attachments and Agent or user recipients. |
| Run | An actual execution. A Run ID is assigned after the Client accepts the work. |
| Issue | Tracks goals and progress independently. An explicit binding creates a one-to-one relationship with a conversation. |

### From message to execution

Use \`to_agent_ids\` for the Agents that should execute the message, \`to_user_ids\` for user recipients, and \`attachment_ids\` for attached files. Conversation and Run statuses are tracked separately. Open **Run details** in the conversation to investigate a specific execution.`,
    },
    {
      id: 'faq',
      icon: CircleHelp,
      title: 'FAQ',
      summary: 'Troubleshoot missing Agents and messages that have yet to run',
      body: `## Frequently asked questions

### Why is an Agent missing from the picker?

Confirm the current workspace, then check **Agents** to see whether the Agent has been created. Check that its device is online and that the selected harness is available and enabled.

### Why did my message stay in the conversation without running?

Check whether you selected an Agent recipient. Messages without Agent recipients stay in the conversation. If you selected one, look at the execution status or message error to see whether the request is still being dispatched or the device is offline.

### What is my conversation waiting for?

If the harness needs a human answer, open the conversation and respond to the pending request. If you cannot find the conversation, check the workspace switcher in the upper left.`,
    },
  ],
} satisfies Record<Locale, readonly [HelpTopic, ...HelpTopic[]]>;

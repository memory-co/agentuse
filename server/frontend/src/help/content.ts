import { BookOpen, Braces, CircleHelp, Plug } from 'lucide-react';
import type { HelpTopic } from '@/components/PageHelp';
import type { Locale } from '@/lib/i18n';
import { helpTopics, type HelpSection } from '@/lib/workspace';
import { exploreHelp } from './explore';

const titles = {
  zh: ['使用说明', '对接集成', '数据结构', '常见问题'],
  en: ['Getting started', 'Integration', 'Data structure', 'FAQ'],
} as const;
const icons = [BookOpen, Plug, Braces, CircleHelp] as const;
const apiDocs = { zh: '[打开当前 Server 的 API 文档](/api/docs)', en: '[Open this server’s API docs](/api/docs)' };
type Article = readonly [summary: string, body: string];

function topics(locale: Locale, articles: readonly [Article, Article, Article, Article]): [HelpTopic, HelpTopic, HelpTopic, HelpTopic] {
  const topic = (index: 0 | 1 | 2 | 3) => ({
    id: helpTopics[index],
    icon: icons[index],
    title: titles[locale][index],
    summary: articles[index][0],
    body: articles[index][1],
  });
  return [topic(0), topic(1), topic(2), topic(3)];
}

export const featureHelp = {
  explorer: exploreHelp,
  issues: {
    zh: topics('zh', [
      ['跟踪目标、进展和对话', `## 管理事项

1. 在列表或看板中打开事项，查看目标、正文版本和 Updates。也可以从右上角创建事项。
2. 要继续讨论，绑定已有会话或新建会话，然后切换到 **对话**。在事项里发送的补充信息也会进入这个会话。
3. 用筛选和保存视图保留常用条件。个人视图仅用于自己，公共视图与工作区成员共享。`],
      ['创建事项并关联会话', `## 接入事项 API

- 用 \`POST /api/workspaces/{workspace_id}/issues\` 创建事项。
- 用 \`PUT /api/workspaces/{workspace_id}/issues/{issue_id}/conversation\` 绑定会话。传 \`conversation_id\` 选择已有会话，也可以用 \`create_conversation\` 创建并绑定。

${apiDocs.zh}`],
      ['事项、正文版本、Updates 和子事项', `## 事项的组成

**事项**有独立编号和开关状态。正文修改产生新版本，状态变化独立记录。**Update** 可以引用一条或多条原始会话消息，也可以继续修订。

每个事项可以有自己的会话，绑定关系是一对一。子事项之间的关系和执行子会话之间的关系各自独立。`],
      ['为什么无法绑定已有会话', `## 为什么绑定失败？

确认两者位于同一个工作区，且你可以操作两条记录。事项或会话一旦绑定，就只能继续使用同一对绑定。

### 为什么更新没有出现在 Updates？

用户发送的信息先成为会话消息。协调 Agent 发布关联原消息的 Update 后，才会出现在事项中。`],
    ]),
    en: topics('en', [
      ['Track objectives, progress, and conversations', `## Manage Issues

1. Open an Issue from the list or board to review its description, versions, and Updates. Use **New Issue** to start another.
2. Bind an existing conversation or create one, then switch to **Conversation** to continue discussing the work. Messages sent from the Issue also go into that conversation.
3. Save filters as personal or workspace views for later use.`],
      ['Create Issues and bind conversations', `## Use the Issues API

- Create an Issue with \`POST /api/workspaces/{workspace_id}/issues\`.
- Bind it with \`PUT /api/workspaces/{workspace_id}/issues/{issue_id}/conversation\`. Supply a \`conversation_id\` or set \`create_conversation\` to create and bind a new one.

${apiDocs.en}`],
      ['Issues, body versions, Updates, and child Issues', `## What an Issue contains

An Issue has its own number and open or closed status. Editing its description creates a body version. An Update references one or more source messages and can be revised.

Each Issue may bind one conversation. The child Issue hierarchy is separate from execution child conversations.`],
      ['Troubleshoot failed bindings and missing Updates', `## Why did binding fail?

Make sure you can access both records in the same workspace. A bound Issue or conversation can only keep its existing pairing.

### Why did my message not appear in Updates?

It appears in the conversation first. Updates are published by the coordinating Agent and reference their source messages.`],
    ]),
  },
  agents: {
    zh: topics('zh', [
      ['配置和使用一个智能体', `## 创建智能体

1. 确认工作区已有在线设备和启用的 Harness。
2. 在智能体页面新建 Agent，选择设备与 Harness，填写指令，并按需要选择固定的 Skill 版本。
3. 打开探索，在发送消息时选中这个 Agent。以后可以从详情打开历史版本，并以旧配置为基础发布新版。`],
      ['通过 API 创建并发布配置', `## 接入 Agent API

- \`POST /api/workspaces/{workspace_id}/agents\` 创建 Agent。
- \`POST /api/workspaces/{workspace_id}/agents/{id}/versions\` 发布配置版本。

${apiDocs.zh}`],
      ['Agent 身份和固定配置版本', `## Agent 与 AgentVersion

**Agent** 的 ID 用来选择收件人。**AgentVersion** 保存该版本的设备、Harness、模型配置、指令和 Skill 版本。执行记录可以追溯到派发时使用的版本。`],
      ['运行时选项为空时怎么检查', `## 为什么选不到运行时？

确认当前工作区里有你可用的设备，且 Client 已报告所需的 Harness。在 **设置 → 设备与 Harness** 启用它，再回到智能体配置。`],
    ]),
    en: topics('en', [
      ['Configure and use an Agent', `## Create an Agent

1. Make sure the workspace has an online device with an enabled harness.
2. Create an Agent, choose a device and harness, and add instructions and any required Skill versions.
3. Select that Agent when you send a message in Explore. Use version history to inspect earlier configurations or publish a new version based on one.`],
      ['Create Agents and publish configurations through the API', `## Use the Agents API

- \`POST /api/workspaces/{workspace_id}/agents\` creates an Agent.
- \`POST /api/workspaces/{workspace_id}/agents/{id}/versions\` publishes a configuration version.

${apiDocs.en}`],
      ['Agent identity and pinned configuration versions', `## Agent and AgentVersion

The Agent ID identifies a recipient. Each AgentVersion records device, harness, model configuration, instructions, and pinned Skill versions. Execution records can be traced to the version selected at dispatch.`],
      ['Find missing runtime options', `## Why is the runtime picker empty?

Check that a device you can use belongs to the current workspace. The Client must report the harness, and it must be enabled in **Settings → Devices & Harnesses**.`],
    ]),
  },
  devices: {
    zh: topics('zh', [
      ['接入电脑并启用执行器', `## 注册一台设备

1. 打开 **设置 → 设备与 Harness**，添加设备并复制注册命令。
2. 在执行任务的电脑上运行命令。设备在线后会显示 Client 版本和检测到的 Harness。
3. 打开所需 Harness 的开关，然后在智能体页面选用这台设备。`],
      ['读取设备并管理 Harness', `## 接入设备管理 API

- \`GET /api/workspaces/{workspace_id}/devices\` 读取工作区的设备列表。
- \`POST /api/workspaces/{workspace_id}/devices\` 创建设备并返回注册命令。
- \`PUT /api/workspaces/{workspace_id}/devices/{id}/harnesses/{harness}\` 管理指定 Harness。

${apiDocs.zh}`],
      ['设备、Client 和 Harness 的关系', `## 一台电脑可以接入多个工作区

**设备**是 Client 在某个工作区的登记身份。每个工作区有单独的设备登记和凭据。**Harness** 由 Client 在本机检测并上报，Server 在对应设备上记录启用状态。`],
      ['处理设备离线和待注册状态', `## 为什么设备一直离线？

确认注册命令在目标电脑执行完成，并检查 Client 后台服务能否连接 Server。若设备显示待注册，回到设备设置复制当前注册命令。重置设备凭据后，需要在该电脑重新注册。`],
    ]),
    en: topics('en', [
      ['Register a computer and enable a harness', `## Register a device

1. In **Settings → Devices & Harnesses**, add a device and copy its registration command.
2. Run it on the computer that will execute tasks. The online device reports the Client version and detected harnesses.
3. Enable the harnesses you need, then select the device when configuring an Agent.`],
      ['List devices and manage harnesses', `## Use the Devices API

- \`GET /api/workspaces/{workspace_id}/devices\` lists devices.
- \`POST /api/workspaces/{workspace_id}/devices\` creates a device and returns its registration command.
- \`PUT /api/workspaces/{workspace_id}/devices/{id}/harnesses/{harness}\` sets whether a harness is enabled.

${apiDocs.en}`],
      ['How devices, Clients, and harnesses relate', `## One Client can connect to multiple workspaces

A device is a Client registration in a single workspace. Each workspace has a separate registration and credentials. The Client reports locally detected harnesses, and the server tracks which ones are enabled on the device.`],
      ['Troubleshoot offline devices and pending registrations', `## Why is the device offline?

Check whether registration finished on the target computer and whether its background Client can reach the server. If the device is pending, copy the active registration command from settings. Run registration again after a credential reset.`],
    ]),
  },
  models: {
    zh: topics('zh', [
      ['查看执行模型、用量和失败记录', `## 查看模型使用情况

模型页按模型和 Harness 展示最近 7 天的执行情况。点选某行可查看相关 Agent、执行次数和已上报的 Token。用 **我用过的** 或失败视图缩小范围。`],
      ['读取当前工作区的模型统计', `## 接入模型用量

用 \`GET /api/workspaces/{workspace_id}/models\` 获取工作区内可见的模型执行统计。需要调整某个 Agent 使用的模型时，在该 Agent 的配置中发布新版本。

${apiDocs.zh}`],
      ['解释模型标识、Harness 和用量字段', `## 模型统计的字段

\`model\` 来自执行上报，\`harness\` 标明运行环境。\`runs\` 和 \`failures\` 记录执行和失败次数。\`usage\` 收录上报的计量字段，未上报的数值用空值表示。`],
      ['理解未上报状态和空值', `## 为什么显示未上报？

Agent 配置中能看到模型名称，但在当前统计期内还没有收到这个模型的运行报告。若列表中的 Token 为「—」，请打开对应会话的运行详情查看 Harness 实际上报了哪些字段。`],
    ]),
    en: topics('en', [
      ['Inspect model usage and failures', `## Review model activity

The Models page groups activity from the last 7 days by model and harness. Open a row to see related Agents, run counts, and reported tokens. Use the personal or failure view to narrow the results.`],
      ['Read model usage for a workspace', `## Use the Models API

Call \`GET /api/workspaces/{workspace_id}/models\` to get the model activity visible in the workspace. To change an Agent’s model, publish a new Agent configuration version.

${apiDocs.en}`],
      ['Understand model IDs, harnesses, and usage fields', `## Model usage fields

\`model\` is the reported model, and \`harness\` identifies the execution environment. \`runs\` and \`failures\` count executions and failures. \`usage\` holds the reported token metrics, with null values for unavailable counts.`],
      ['Interpret unreported activity and missing metrics', `## Why is a model listed as unreported?

An Agent configuration names the model, but no matching execution has been reported within the current reporting window. If token counts are missing, open the corresponding run details to see what the harness reported.`],
    ]),
  },
  assets: {
    zh: topics('zh', [
      ['收录 Skill、代码库和会话制品', `## 添加资产

点 **添加资产** 可以上传 Skill ZIP、登记代码库 URL，或选中会话里已有的文件。也可以从会话的文件管理器直接把文件收录为制品。

需要复用 Skill 时，在智能体配置里选择对应的 Skill 版本。`],
      ['集成资产和 Skill API', `## 接入资产管理

- 用 \`GET /api/workspaces/{workspace_id}/assets\` 列出代码库和制品引用。
- 用 \`POST /api/workspaces/{workspace_id}/assets\` 新增引用。
- 用 \`POST /api/workspaces/{workspace_id}/skills\` 上传 Skill 的首个 ZIP 版本。

${apiDocs.zh}`],
      ['区分 Skill 版本、仓库引用和制品引用', `## 资产类型

**Skill** 保存可发布的 ZIP 版本。**代码库**保存名字和仓库地址。**制品**记录原会话与附件的 ID，从资产详情可以跳回原会话。`],
      ['排查制品文件打不开的问题', `## 为什么制品无法下载？

下载仍使用原会话附件的访问权限。检查当前账号是否能打开原会话，以及附件是否仍在。删除资产里的引用只会移除这条收藏记录。`],
    ]),
    en: topics('en', [
      ['Collect Skills, repositories, and conversation artifacts', `## Add an asset

Choose **Add asset** to upload a Skill ZIP, register a repository URL, or select an existing conversation file. The conversation file manager can also add a file as an artifact.

Select a specific Skill version in the Agent configuration to reuse it.`],
      ['Integrate with the Assets and Skills APIs', `## Use the asset APIs

- \`GET /api/workspaces/{workspace_id}/assets\` lists repository and artifact references.
- \`POST /api/workspaces/{workspace_id}/assets\` adds a reference.
- \`POST /api/workspaces/{workspace_id}/skills\` uploads the first ZIP version of a Skill.

${apiDocs.en}`],
      ['Distinguish Skill versions, repository links, and artifact references', `## Asset types

A **Skill** stores publishable ZIP versions. A **repository** stores a name and URL. An **artifact** records the source conversation and attachment IDs, so you can return to the original conversation from its detail page.`],
      ['Troubleshoot artifact downloads', `## Why cannot I download an artifact?

Downloads follow access permissions on the source conversation attachment. Check that you can open the original conversation and that the attachment is still there. Removing a reference from Assets removes the saved reference only.`],
    ]),
  },
} satisfies Record<HelpSection, Record<Locale, readonly [HelpTopic, ...HelpTopic[]]>>;

import { BookOpen, Braces, CircleHelp, Plug } from 'lucide-react';
import type { HelpTopic } from '@/components/PageHelp';
import type { Locale } from '@/lib/i18n';
import { harnessHelpTopics, helpTopics, type HelpSection } from '@/lib/workspace';
import { exploreHelp } from './explore';
import assetUseZh from '../../../../docs/server/assets/use/readme.md?raw';
import assetUseEn from '../../../../docs/server/assets/use/readme.en.md?raw';
import itemUseZh from '../../../../docs/server/issues/use/readme.md?raw';
import itemUseEn from '../../../../docs/server/issues/use/readme.en.md?raw';
import deviceSchemaZh from '../../../../docs/server/devices/schema/readme.md?raw';
import deviceSchemaEn from '../../../../docs/server/devices/schema/readme.en.md?raw';
import harnessUseZh from '../../../../docs/server/harnessctl/use/readme.md?raw';
import harnessUseEn from '../../../../docs/server/harnessctl/use/readme.en.md?raw';
import harnessClaudeZh from '../../../../docs/server/harnessctl/claude-code/readme.md?raw';
import harnessClaudeEn from '../../../../docs/server/harnessctl/claude-code/readme.en.md?raw';


const titles = {
  zh: ['使用说明', '对接集成', '数据结构', '常见问题'],
  en: ['Getting started', 'Integration', 'Data structure', 'FAQ'],
} as const;
const icons = [BookOpen, Plug, Braces, CircleHelp] as const;
const apiDocs = { zh: '[打开当前 Server 的 API 文档](/api/docs)', en: '[Open this server’s API docs](/api/docs)' };
const businessApi = {
  zh: '将 `{namespace}` 替换为工作区标识，并发送 `Accept: application/vnd.agentuse.dto+json` 请求头。',
  en: 'Replace `{namespace}` with the workspace ID and send the `Accept: application/vnd.agentuse.dto+json` header.',
};
type Article = readonly [summary: string, body: string, source?: string];

function topics(locale: Locale, articles: readonly [Article, Article, Article, Article]): [HelpTopic, HelpTopic, HelpTopic, HelpTopic] {
  const topic = (index: 0 | 1 | 2 | 3) => ({
    id: helpTopics[index],
    icon: icons[index],
    title: titles[locale][index],
    summary: articles[index][0],
    body: articles[index][1],
    source: articles[index][2],
  });
  return [topic(0), topic(1), topic(2), topic(3)];
}

export const featureHelp = {
  explorer: exploreHelp,
  harnesses: {
    zh: [
      { id: harnessHelpTopics[0], icon: BookOpen, title: '什么是 harnessctl', body: harnessUseZh, source: 'server/harnessctl/use/readme.md' },
      { id: harnessHelpTopics[1], icon: Plug, title: '以 Claude Code 为例接入', body: harnessClaudeZh, source: 'server/harnessctl/claude-code/readme.md' },
    ],
    en: [
      { id: harnessHelpTopics[0], icon: BookOpen, title: 'What is harnessctl?', body: harnessUseEn, source: 'server/harnessctl/use/readme.en.md' },
      { id: harnessHelpTopics[1], icon: Plug, title: 'Integrate Claude Code', body: harnessClaudeEn, source: 'server/harnessctl/claude-code/readme.en.md' },
    ],
  },
  items: {
    zh: topics('zh', [
      ['跟踪目标、进展和对话', itemUseZh, 'server/issues/use/readme.md'],
      ['创建条目并关联会话', `## 接入条目 API

${businessApi.zh}

- 用 \`POST /apis/agentuse.net/v1/namespaces/{namespace}/items\` 创建条目，路径使用工作区的条目代码。
- 用 \`PUT /apis/agentuse.net/v1/namespaces/{namespace}/items/{item_id}/conversation\` 绑定会话。传 \`conversation_id\` 选择已有会话，也可以用 \`create_conversation\` 创建并绑定。

${apiDocs.zh}`],
      ['条目、正文版本、更新和关联', `## 条目的组成

**条目**有独立编号，状态为开放或关闭。正文修改产生新版本，状态变化独立记录。**更新**可以引用一条或多条原始会话消息，也可以继续修订。

每个条目可以有自己的会话，绑定关系是一对一。条目之间可以关联，各自维护状态和会话。`],
      ['为什么无法绑定已有会话', `## 为什么绑定失败？

确认两者位于同一个工作区，且你可以操作两条记录。条目或会话一旦绑定，就只能继续使用同一对绑定。

### 为什么条目中没有看到这条更新？

用户发送的信息先成为会话消息。协调智能体发布更新并关联原消息后，这条更新才会出现在条目中。`],
    ]),
    en: topics('en', [
      ['Track objectives, progress, and conversations', itemUseEn, 'server/issues/use/readme.en.md'],
      ['Create items and bind conversations', `## Use the item API

${businessApi.en}

- Create an item with \`POST /apis/agentuse.net/v1/namespaces/{namespace}/items\` using the workspace item code.
- Bind it with \`PUT /apis/agentuse.net/v1/namespaces/{namespace}/items/{item_id}/conversation\`. Supply a \`conversation_id\` or set \`create_conversation\` to create and bind a new one.

${apiDocs.en}`],
      ['Items, body versions, Updates, and relations', `## What an item contains

An item has its own number and open or closed status. Editing its description creates a body version. An Update references one or more source messages and can be revised.

Each item can bind one conversation. Related items keep their own status and conversations.`],
      ['Troubleshoot failed bindings and missing Updates', `## Why did binding fail?

Make sure you can access both records in the same workspace. A bound item or conversation can only keep its existing pairing.

### Why did my message not appear in Updates?

It appears in the conversation first. Updates are published by the coordinating Agent and reference their source messages.`],
    ]),
  },
  agents: {
    zh: topics('zh', [
      ['配置和使用一个智能体', `## 创建智能体

1. 确认当前空间有你可以使用的执行器。
2. 在「智能体」页点击 **新建智能体**，选择设备与执行器，填写指令，并按需选择资产版本。
3. 打开探索，在发送消息时选中这个智能体。点击列表中的智能体可以直接编辑设置，查看历史版本或发布新版。

管理者和每个执行者都能单独设置模型。选好设备和执行器后，打开模型框选择或搜索模型，也可以直接输入自定义端点的模型 ID。设备离线时仍可查看上次上报的模型。清空输入框即可使用该 CLI 的默认模型。

在 **共享设置** 中给指定成员或整个空间授权。仅查看能看到基本信息，可使用能调用智能体，可编辑还能读取配置和发布版本。

## 筛选与保存视图

按创建人、使用范围或执行器添加条件。同一组内的条件需全部满足，不同组之间用「或」连接。执行器只匹配你有权限查看的配置。

修改条件后，点击左侧的 **保存视图**。首次保存时选择个人或工作区共享。修改自己已保存的视图会直接更新原条件，分享链接保持不变。可通过视图旁的菜单复制视图。`],
      ['通过 API 创建并发布配置', `## 接入智能体 API

${businessApi.zh}

- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/agents\` 创建智能体。
- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/agents/{id}/versions\` 发布配置版本。

${apiDocs.zh}`],
      ['智能体身份和固定配置版本', `## 智能体与配置版本

智能体 ID 用来选择收件人。配置版本（**AgentVersion**）保存该版本的设备、执行器、模型配置、指令和资产版本。执行记录可以追溯到派发时使用的版本。`],
      ['运行时选项为空时怎么检查', `## 为什么选不到运行时？

确认 Client 已检测到所需执行器。在其他成员的设备上运行时，请让登记人在 **设备** 详情中将该执行器设为「空间内公开」。`],
    ]),
    en: topics('en', [
      ['Configure and use an Agent', `## Create an Agent

1. Check that you have access to a harness in this namespace.
2. Create an Agent, choose a device and harness, and add instructions and any required asset versions.
3. Select that Agent when you send a message in Explore. Select an Agent in the list to edit its settings, review history or publish a new version.

Choose a model separately for the manager and each executor. After selecting a device and harness, search the model list or type the model ID used by your custom endpoint. The last reported list remains available offline. Clear the field to use the CLI default.

Open **Sharing settings** to grant view, use or edit access to members or the namespace. Users can invoke the Agent. Editors can also read configuration and publish versions.

## Filters and saved views

Filter by creator, sharing or harness. All conditions in a group must match. Use **Or** to add another group. Harness filters only match configurations you can read.

After changing filters, click **Save view** on the left. Choose personal or workspace visibility on the first save. Saving changes to your own view replaces the filters and keeps the link. Use the menu next to a view to copy it.`],
      ['Create Agents and publish configurations through the API', `## Use the Agents API

${businessApi.en}

- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/agents\` creates an Agent.
- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/agents/{id}/versions\` publishes a configuration version.

${apiDocs.en}`],
      ['Agent identity and pinned configuration versions', `## Agent and AgentVersion

The Agent ID identifies a recipient. Each AgentVersion records device, harness, model configuration, instructions, and pinned asset versions. Execution records can be traced to the version selected at dispatch.`],
      ['Find missing runtime options', `## Why is the runtime picker empty?

Check that the Client has detected the harness. For another member’s device, ask its owner to select **Everyone in this namespace** for that harness.`],
    ]),
  },
  node: {
    zh: topics('zh', [
      ['登记 Client 并绑定节点', `## 从节点开始

1. 在 **节点** 页面，已有节点直接打开详情并点击 **注册 Client**。新机器点击 **添加 Client**，首次连接后按 SN 自动创建节点。
2. 在目标主机运行复制的注册命令。若详情提示设置 AGENTUSE_NODE_SN，请先按提示设置环境变量。
3. 在同一详情页查看连接、负载和端口，并为执行框架设置使用范围。

节点可以先创建，再绑定 Client。主机和容器都在节点列表中，按类型、提供方或管理方式筛选后，可将条件保存为个人或公共视图。`],
      ['读取节点并管理 Client', `## 节点和 Client API

${businessApi.zh}

- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/nodes\` 读取节点列表。
- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/devices\` 读取工作区的 Client 列表。
- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/devices\` 创建 Client 并返回注册命令。
- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/devices/runtimes\` 读取可用于智能体的 Client 及执行器。
- \`PUT /apis/agentuse.net/v1/namespaces/{namespace}/devices/{id}/harnesses/{harness}\` 设置指定执行器的使用范围，取值为 \`private\` 或 \`namespace\`。

${apiDocs.zh}`],
      ['节点、Client 和执行器的关系', deviceSchemaZh, 'server/devices/schema/readme.md'],
      ['处理 Client 离线和待注册状态', `## 为什么 Client 一直离线？

确认注册命令在目标电脑执行完成，并检查 Client 后台服务能否连接 Server。若 Client 显示待注册，打开节点详情查看或重新生成注册命令。重置 Client 凭据后，需要在该电脑重新注册。`],
    ]),
    en: topics('en', [
      ['Enroll a Client and link a node', `## Start with a node

1. Open **Nodes**. For an existing node, select **Register client** in its details. For a new machine, choose **Add client** to create a node by serial on first connection.
2. Set AGENTUSE_NODE_SN if prompted, then run the copied command on the target.
3. Check connectivity, metrics and ports and set harness access in node details.

Nodes can exist before enrollment. Filter the node list by type, provider or management mode and save a personal or shared view.`],
      ['List nodes and manage Clients', `## Node and Client APIs

${businessApi.en}

- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/nodes\` lists nodes.
- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/devices\` lists Client registrations.
- \`POST /apis/agentuse.net/v1/namespaces/{namespace}/devices\` creates a Client registration and returns its registration command.
- \`GET /apis/agentuse.net/v1/namespaces/{namespace}/devices/runtimes\` lists the runtimes you can select for agents.
- \`PUT /apis/agentuse.net/v1/namespaces/{namespace}/devices/{id}/harnesses/{harness}\` sets the harness scope to \`private\` or \`namespace\`.

${apiDocs.en}`],
      ['Nodes, Clients and harnesses', deviceSchemaEn, 'server/devices/schema/readme.en.md'],
      ['Troubleshoot offline Clients and pending registrations', `## Why is the Client offline?

Check whether registration finished on the target computer and whether its background Client can reach the server. If the Client is pending, open its details to find or regenerate the registration command. Run registration again after a credential reset.`],
    ]),
  },
  models: {
    zh: topics('zh', [
      ['查看执行模型、用量和失败记录', `## 查看模型使用情况

模型页按模型和 Harness 展示最近 7 天的执行情况。点选某行可查看相关 Agent、执行次数和已上报的 Token。用 **我用过的** 或失败视图缩小范围。`],
      ['读取当前工作区的模型统计', `## 接入模型用量

${businessApi.zh}

用 \`GET /apis/agentuse.net/v1/namespaces/{namespace}/models\` 获取工作区内可见的模型执行统计。需要调整某个 Agent 使用的模型时，在该 Agent 的配置中发布新版本。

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

${businessApi.en}

Call \`GET /apis/agentuse.net/v1/namespaces/{namespace}/models\` to get the model activity visible in the workspace. To change an Agent’s model, publish a new Agent configuration version.

${apiDocs.en}`],
      ['Understand model IDs, harnesses, and usage fields', `## Model usage fields

\`model\` is the reported model, and \`harness\` identifies the execution environment. \`runs\` and \`failures\` count executions and failures. \`usage\` holds the reported token metrics, with null values for unavailable counts.`],
      ['Interpret unreported activity and missing metrics', `## Why is a model listed as unreported?

An Agent configuration names the model, but no matching execution has been reported within the current reporting window. If token counts are missing, open the corresponding run details to see what the harness reported.`],
    ]),
  },
  assets: {
    zh: topics('zh', [
      ['添加资产并发布版本', assetUseZh, 'server/assets/use/readme.md'],
      ['接入资产和版本 API', `## 接入资产

使用 [资产服务文档](../../../platform/assetService/readme.md) 查看上传、收录、发布和下载的接口。

${apiDocs.zh}`, 'server/assets/use/readme.md'],
      ['资产与文件版本', `## 资产与版本

资产记录名称、所有者和来源。每次发布都会生成一个可独立下载的文件版本。会话中的文件后来有更新时，已收录的版本仍保留。`],
      ['资产的访问权限', `## 为什么看不到收录的资产？

从会话收录的资产沿用来源会话的权限。直接上传的资产默认仅所有者可用。在 **共享设置** 中选择「可使用」允许读取内容，「可编辑」还允许发布版本。只有所有者和空间管理员可以共享或删除。`],
    ]),
    en: topics('en', [
      ['Add assets and publish versions', assetUseEn, 'server/assets/use/readme.en.md'],
      ['Integrate with the asset and version APIs', `## Use the asset API

See the [Asset service design](../../../platform/assetService/readme.en.md) for upload, collection, publication, and download endpoints.

${apiDocs.en}`, 'server/assets/use/readme.en.md'],
      ['Assets and file revisions', `## Assets and versions

An asset has a name, owner, and optional source. Each publication creates an individually downloadable file version. Later changes to a conversation file leave the collected version available.`],
      ['Asset permissions', `## Why can’t I see a collected asset?

Assets collected from a conversation follow that conversation's permissions. Direct uploads start with owner access. Open **Sharing settings** to grant access. Users can read content and editors can publish versions. Only owners and namespace admins can share or delete assets.`],
    ]),
  },
} satisfies Record<HelpSection, Record<Locale, readonly [HelpTopic, ...HelpTopic[]]>>;

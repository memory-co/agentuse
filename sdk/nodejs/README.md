# agentuse(Node.js)

agentuse 的 Node.js 客户端，用 Node 18+ 自带的 `fetch`,没有依赖，带 TypeScript 类型。总体说明见 [sdk](../README.md)。

```bash
# 使用仓库中的完整 SDK 目录，包含生成的方法和类型文件
npm install /path/to/agentuse/sdk/nodejs
```

```js
import { Client, AgentuseError } from "agentuse";

const agentuse = new Client({ baseUrl: "http://agentuse.internal:8080", token: process.env.AGENTUSE_TOKEN }); // admin 令牌，全局一个

const uid = "u_10086"; // 已加入当前空间的 AgentUse 用户 ID

// 连接我的电脑：仅向设备所属用户展示 d.setup_command，供复制到目标电脑执行
const d = await agentuse.createDevice(uid, "my-laptop");

// 电脑上线后，确认可选的执行器。登记人默认可用。
const devices = await agentuse.listRuntimeDevices(uid);

// 建一个 agent,运行时是这台电脑上的 claude;以后 publishAgentVersion 发布完整新配置，agent 身份不变
const runtime = { device_id: d.id, harness: "claude" };
const agent = await agentuse.createAgent(uid, { id: "code-helper", name: "写代码", manager: runtime, executors: [runtime] });

// 用这个 agent 发起任务，等它回完
const { conversation } = await agentuse.createConversation(uid, { to_agent_ids: [agent.id], prompt: "修一下 README 的错别字" });
const detail = await agentuse.waitConversation(uid, conversation.id, { interval: 2000, timeout: 600_000 });
console.log(detail.messages.at(-1).content);

// 接着回复；适配器 accepted 决定加入当前 run 或产生新 run
const r = await agentuse.sendMessage(uid, conversation.id, { prompt: "再把 CHANGELOG 也改一下", to_agent_ids: [agent.id] });
console.log(r.run_inputs); // accepted 前 runs 和 run_inputs 都为空
```

返回值都是接口里的 JSON 对象，字段见 [apis](../../docs/server/conversations.md) 和 `index.d.ts`。需要自定义请求时可以传 `fetch`。

## 生成的 HTTP 接口

`client.api()` 使用令牌持有人的身份。每个方法接收一个参数对象，字段保持 OpenAPI 中的名称。TypeScript 类型和目标版本 `VERSION` 由包入口导出。

```js
const client = new Client({ baseUrl: "http://agentuse.internal:8080", token: process.env.AGENTUSE_TOKEN, namespace: "default" });
const api = client.api();
const inbox = await api.listInbox();
const views = await api.listViews({ kind: "issue" });
await api.markInboxRead({ id: conversationId, body: { message_seq: lastSeenSeq } });
const part = await api.previewAttachmentPdf({
  id: conversationId, attachment_id: attachmentId, range: "bytes=0-4095",
});
const data = await part.arrayBuffer();
```

上传表单用 `file: { filename, stream }`。下载和 PDF 预览返回原生 `Response`，可以从 `body` 流式读取。页面渲染按 `format` 返回 JSON 或 `Response`。

## 附件

```js
import { createReadStream } from 'node:fs';
const { conversation } = await c.createConversation(user, {});
const file = await c.uploadAttachment(user, conversation.id, 'input.csv', createReadStream('./input.csv'));
await c.sendMessage(user, conversation.id, { prompt: '分析附件' });
const response = await c.downloadAttachment(user, conversation.id, file.id);
// response 是 fetch Response，使用 response.body 流式读取，完成后关闭或取消流。
```

还支持 `listAttachments(user, conversationId, {limit, cursor})`、`getAttachment`、`deleteAttachment`；列表返回 `{attachments, next_cursor}`。上传接受异步字节流、ReadableStream 或 Blob，不预读整个文件。完整约定见 [attachments API](../../docs/server/conversations.md)。

## 多 agent

```js
const {conversation} = await c.createConversation(user, {});
const reply = await c.sendMessage(user, conversation.id, {
  prompt: '分别看看实现与风险', to_agent_ids: ['coder', 'reviewer'],
});
const detail = await c.waitMessageRuns(user, conversation.id, reply.message.id, {interval: 500, timeout: 600000});
```

支持 getRun、waitRun、cancelRun、replyRunRequest。reply.run_inputs 表示已受理输入，消息创建时为空；waitMessageRuns 按消息目标、受理输入和 run 终态等待，明确拒绝见消息 agent_errors；新模式 waitConversation 默认等待全部终态，可设置 returnOnWaiting。

执行状态以 client 的公共事件为准：running/waiting/completed/failed/cancelled。发送消息先返回输入分配，不预创建 run；断线、取消入队不代表执行终态。harness 列表来自设备上报，仅供读取。

消息使用 `to_agent_ids` 和 `to_user_ids`，可同时指定；返回值始终包含这两组数组。只接受新字段，不保留旧字段别名。

```js
// 只发给已有会话读取权限的用户，不启动 Agent。
await agentuse.sendMessage(uid, conversation.id, {
  prompt: '请查看结果', to_user_ids: [uid],
});
```

逐条消息通过 `attachment_ids` 选择本次文件；未提供则没有附件。Message 返回 `attachments` 元数据快照，Attachment 的 `relative_path` 是当前 conversation 内的路径，用户上传归入 `user_input/`。文件树与接口见 [对话文件](../../docs/server/conversation-files.md)。

## 模式与子对话

创建时 mode 为 single（默认）或 collaborative，创建后不可改。两种模式均支持多个 Agent。子对话由协作 Agent 通过 context conversation create 创建，固定 single；parent_agent_id 由实际来源决定，人类请求不能代填父对话创建。

```js
const r = await c.createConversation(uid, {mode: "collaborative", prompt: "拆分任务并汇总", to_agent_ids: ["planner"]});
const children = await c.listChildren(uid, r.conversation.id);
await c.deleteConversationTree(uid, r.conversation.id);
```

设备工具使用 Source/source 携带实际 conversation_id、agent_id、session_id、run_id，由 Server 验证；不另申请工作令牌。向父反馈和最终回复的回传规则见 [Conversation 文档](../../docs/server/conversations.md#模式与嵌套)。

## 子会话轮次

Server 在子会话所有输入和执行结束后，自动生成 `author_role: "child_conversation"` 通知；用 `author_conversation_id` 和 `author_round_seq` 读取对应结果：`client.getConversationRound(user, childId, 1)`。这返回该轮消息及执行范围，详情包含 `rounds`；创建/发送 Agent 输入时返回 `round`。Agent 结果只在子会话保存，Client 无主动向父发消息入口。更多边界见 [Conversation](../../docs/server/conversations.md#模式与嵌套)。

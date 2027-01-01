# 平台设计 · Platform design

了解各服务的设计背景，可以先读 [AgentUse 的定位 · 从调用本地 CLI 到开源智能体基础设施](positioning.md)。

这些文档面向平台设计者和维护者。应用内入口是 **设置 → 平台 → 设计文档**。功能帮助说明怎样使用产品，平台文档说明它为何这样组织、哪些规则由服务端保证。

These documents describe the platform’s design and invariants. Open them under **Settings → Platform → Design docs**.

数据库 v2 的物理表名统一使用 `v2_` 前缀。下文各服务使用逻辑表名。[表名对照](../../server/internal/database/models/tables.go) · [跨版本迁移](../server/database.md#结构版本)

The service documents use logical names. Database v2 prefixes each physical table with `v2_`.

| 主题 | 简体中文 | English |
| --- | --- | --- |
| `agentuse` | [统一程序与级联部署（设计草案）](agentuse/readme.md) | [Unified CLI and cascading deployments (proposal)](agentuse/readme.en.md) |
| `cloudNativeControlPlane` | [云原生操作平面](cloudNativeControlPlane/readme.md) | [Cloud-native control plane](cloudNativeControlPlane/readme.en.md) |
| `permissionService` | [资源权限](permissionService/readme.md) | [Resource permissions](permissionService/readme.en.md) |
| `routerService` | [路由与分类](routerService/readme.md) | [Routes and categories](routerService/readme.en.md) |
| `viewService` | [视图服务](viewService/readme.md) | [View service](viewService/readme.en.md) |
| `conversationService` | [会话服务](conversationService/readme.md) | [Conversation service](conversationService/readme.en.md) |
| `channelService` | [聊天渠道服务](channelService/readme.md) | [Chat channel service](channelService/readme.en.md) |
| `decisionService` | [决策服务](decisionService/readme.md) | [Decision service](decisionService/readme.en.md) |
| `inboxService` | [收件箱服务](inboxService/readme.md) | [Inbox service](inboxService/readme.en.md) |
| `itemService` | [条目服务](itemService/readme.md) | [Item service](itemService/readme.en.md) |
| `fileService` | [文件服务](fileService/readme.md) | [File service](fileService/readme.en.md) |
| `exportService` | [导出服务](exportService/readme.md) | [Export service](exportService/readme.en.md) |
| `assetService` | [资产服务](assetService/readme.md) | [Asset service](assetService/readme.en.md) |
| `runService` | [执行服务](runService/readme.md) | [Execution service](runService/readme.en.md) |
| `pageService` | [页面服务](pageService/readme.md) | [Page service](pageService/readme.en.md) |
| `metricService` | [指标服务](metricService/readme.md) | [Metric service](metricService/readme.en.md) |
| `clientService` | [客户端服务](clientService/readme.md) | [Client service](clientService/readme.en.md) |
| `operationService` | [操作服务](operationService/readme.md) | [Operation service](operationService/readme.en.md) |
| `providerService` | [供应商服务](providerService/readme.md) | [Provider service](providerService/readme.en.md) |
| `infractl` | [基础设施适配器](infractl/readme.md) | [Infrastructure adapters](infractl/readme.en.md) |
| `nodeService` | [节点服务](nodeService/readme.md) | [Node service](nodeService/readme.en.md) |
| `ingressService` | [入口服务（设计草案）](ingressService/readme.md) | [Ingress service (proposal)](ingressService/readme.en.md) |
| `harnessService` | [执行框架服务](harnessService/readme.md) | [Harness service](harnessService/readme.en.md) |
| `harnessctl` | [执行器协议](harnessctl/readme.md) | [Harness protocol](harnessctl/readme.en.md) |
| `agentuse-proxy` | [设备端口代理](agentuse-proxy/readme.md) | [Device port proxy](agentuse-proxy/readme.en.md) |
| `workspaceService` | [工作空间服务](workspaceService/readme.md) | [Workspace service](workspaceService/readme.en.md) |
| `settingService` | [配置服务](settingService/readme.md) | [Configuration service](settingService/readme.en.md) |
| `agentService` | [智能体服务](agentService/readme.md) | [Agent service](agentService/readme.en.md) |

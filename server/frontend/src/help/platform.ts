import { Radio, Route, History, Network, Server, MonitorSmartphone, FileArchive, CircleHelp, ShieldCheck, ChartLine, Cloud, Activity, Box, Building2, Files, Inbox, LayoutGrid, ListChecks, MessagesSquare, Settings2, Terminal, UserRound } from 'lucide-react';
import type { DocumentTopic } from '@/components/DocumentTopics';
import type { Locale } from '@/lib/i18n';
import { AgentIcon } from '@/lib/navigation';
import architectureZh from '../../../../docs/platform/agentuse/readme.md?raw';
import architectureEn from '../../../../docs/platform/agentuse/readme.en.md?raw';
import cloudZh from '../../../../docs/platform/cloudNativeControlPlane/readme.md?raw';
import cloudEn from '../../../../docs/platform/cloudNativeControlPlane/readme.en.md?raw';
import permissionZh from '../../../../docs/platform/permissionService/readme.md?raw';
import permissionEn from '../../../../docs/platform/permissionService/readme.en.md?raw';
import routerZh from '../../../../docs/platform/routerService/readme.md?raw';
import routerEn from '../../../../docs/platform/routerService/readme.en.md?raw';
import viewZh from '../../../../docs/platform/viewService/readme.md?raw';
import viewEn from '../../../../docs/platform/viewService/readme.en.md?raw';
import channelZh from '../../../../docs/platform/channelService/readme.md?raw';
import channelEn from '../../../../docs/platform/channelService/readme.en.md?raw';
import decisionZh from '../../../../docs/platform/decisionService/readme.md?raw';
import decisionEn from '../../../../docs/platform/decisionService/readme.en.md?raw';
import inboxZh from '../../../../docs/platform/inboxService/readme.md?raw';
import inboxEn from '../../../../docs/platform/inboxService/readme.en.md?raw';
import conversationZh from '../../../../docs/platform/conversationService/readme.md?raw';
import conversationEn from '../../../../docs/platform/conversationService/readme.en.md?raw';
import topologyZh from '../../../../docs/platform/conversationService/topology.svg?url';
import topologyEn from '../../../../docs/platform/conversationService/topology.en.svg?url';
import nestingZh from '../../../../docs/platform/conversationService/nesting.svg?url';
import nestingEn from '../../../../docs/platform/conversationService/nesting.en.svg?url';
import runZh from '../../../../docs/platform/runService/readme.md?raw';
import runEn from '../../../../docs/platform/runService/readme.en.md?raw';
import executionZh from '../../../../docs/platform/runService/execution.svg?url';
import executionEn from '../../../../docs/platform/runService/execution.en.svg?url';
import pageZh from '../../../../docs/platform/pageService/readme.md?raw';
import pageEn from '../../../../docs/platform/pageService/readme.en.md?raw';
import pageArchitecture from '../../../../docs/platform/pageService/architecture.svg?url';
import exportZh from '../../../../docs/platform/exportService/readme.md?raw';
import exportEn from '../../../../docs/platform/exportService/readme.en.md?raw';
import metricZh from '../../../../docs/platform/metricService/readme.md?raw';
import metricEn from '../../../../docs/platform/metricService/readme.en.md?raw';
import deviceZh from '../../../../docs/platform/clientService/readme.md?raw';
import deviceEn from '../../../../docs/platform/clientService/readme.en.md?raw';
import operationZh from '../../../../docs/platform/operationService/readme.md?raw';
import operationEn from '../../../../docs/platform/operationService/readme.en.md?raw';
import infraZh from '../../../../docs/platform/infractl/readme.md?raw';
import infraEn from '../../../../docs/platform/infractl/readme.en.md?raw';
import providerZh from '../../../../docs/platform/providerService/readme.md?raw';
import providerEn from '../../../../docs/platform/providerService/readme.en.md?raw';
import nodeZh from '../../../../docs/platform/nodeService/readme.md?raw';
import nodeEn from '../../../../docs/platform/nodeService/readme.en.md?raw';
import nodeArchitecture from '../../../../docs/platform/nodeService/architecture.svg?url';
import connectionsZh from '../../../../docs/platform/clientService/connections.svg?url';
import connectionsEn from '../../../../docs/platform/clientService/connections.en.svg?url';
import ingressZh from '../../../../docs/platform/ingressService/readme.md?raw';
import ingressEn from '../../../../docs/platform/ingressService/readme.en.md?raw';
import ingressRoutes from '../../../../docs/platform/ingressService/routes.svg?url';
import workspaceZh from '../../../../docs/platform/workspaceService/readme.md?raw';
import workspaceEn from '../../../../docs/platform/workspaceService/readme.en.md?raw';
import workspaceTopologyZh from '../../../../docs/platform/workspaceService/topology.svg?url';
import workspaceTopologyEn from '../../../../docs/platform/workspaceService/topology.en.svg?url';
import userZh from '../../../../docs/platform/userService/readme.md?raw';
import userEn from '../../../../docs/platform/userService/readme.en.md?raw';
import settingZh from '../../../../docs/platform/settingService/readme.md?raw';
import settingEn from '../../../../docs/platform/settingService/readme.en.md?raw';

import itemZh from '../../../../docs/platform/itemService/readme.md?raw';
import itemEn from '../../../../docs/platform/itemService/readme.en.md?raw';
import fileZh from '../../../../docs/platform/fileService/readme.md?raw';
import fileEn from '../../../../docs/platform/fileService/readme.en.md?raw';
import assetZh from '../../../../docs/platform/assetService/readme.md?raw';
import assetEn from '../../../../docs/platform/assetService/readme.en.md?raw';
import agentZh from '../../../../docs/platform/agentService/readme.md?raw';
import agentEn from '../../../../docs/platform/agentService/readme.en.md?raw';
import proxyZh from '../../../../docs/platform/agentuse-proxy/readme.md?raw';
import proxyEn from '../../../../docs/platform/agentuse-proxy/readme.en.md?raw';
import harnessZh from '../../../../docs/platform/harnessctl/readme.md?raw';
import harnessEn from '../../../../docs/platform/harnessctl/readme.en.md?raw';
import harnessServiceZh from '../../../../docs/platform/harnessService/readme.md?raw';
import harnessServiceEn from '../../../../docs/platform/harnessService/readme.en.md?raw';
import harnessDistributionZh from '../../../../docs/platform/harnessService/distribution.svg?url';
import harnessDistributionEn from '../../../../docs/platform/harnessService/distribution.en.svg?url';

export const platformDocs = {
  zh: [
    { id: 'control-plane', icon: Cloud, title: '云原生操作平面', body: cloudZh, source: 'platform/cloudNativeControlPlane/readme.md' },
    { id: 'architecture', icon: Network, title: '统一程序与级联部署（设计草案）', body: architectureZh, source: 'platform/agentuse/readme.md' },
    { id: 'permission', icon: ShieldCheck, title: '资源权限', body: permissionZh, source: 'platform/permissionService/readme.md' },
    { id: 'router', icon: Route, title: '路由与分类', body: routerZh, source: 'platform/routerService/readme.md' },
    { id: 'view', icon: LayoutGrid, title: '视图服务', body: viewZh, source: 'platform/viewService/readme.md' },
    { id: 'conversation', icon: MessagesSquare, title: '会话服务', body: conversationZh, source: 'platform/conversationService/readme.md',
      images: new Map([['./topology.svg', topologyZh], ['./nesting.svg', nestingZh]]) },
    { id: 'channel', icon: Radio, title: '聊天渠道服务', body: channelZh, source: 'platform/channelService/readme.md' },
    { id: 'decision', icon: CircleHelp, title: '决策服务', body: decisionZh, source: 'platform/decisionService/readme.md' },
    { id: 'inbox', icon: Inbox, title: '收件箱服务', body: inboxZh, source: 'platform/inboxService/readme.md' },
    { id: 'item', icon: ListChecks, title: '条目服务', body: itemZh, source: 'platform/itemService/readme.md' },
    { id: 'file', icon: Files, title: '文件服务', body: fileZh, source: 'platform/fileService/readme.md' },
    { id: 'asset', icon: Box, title: '资产服务', body: assetZh, source: 'platform/assetService/readme.md' },
    { id: 'run', icon: Activity, title: '执行服务', body: runZh, source: 'platform/runService/readme.md',
      images: new Map([['./execution.svg', executionZh]]) },
    { id: 'page', icon: LayoutGrid, title: '页面服务', body: pageZh, source: 'platform/pageService/readme.md',
      images: new Map([['./architecture.svg', pageArchitecture]]) },
    { id: 'metric', icon: ChartLine, title: '指标服务', body: metricZh, source: 'platform/metricService/readme.md' },
    { id: 'export', icon: FileArchive, title: '导出服务', body: exportZh, source: 'platform/exportService/readme.md' },
    { id: 'client', icon: MonitorSmartphone, title: '客户端服务', body: deviceZh, source: 'platform/clientService/readme.md',
      images: new Map([['./connections.svg', connectionsZh]]) },
    { id: 'operation', icon: History, title: '操作服务', body: operationZh, source: 'platform/operationService/readme.md' },
    { id: 'provider', icon: Cloud, title: '供应商服务', body: providerZh, source: 'platform/providerService/readme.md' },
    { id: 'infractl', icon: Terminal, title: '基础设施适配器', body: infraZh, source: 'platform/infractl/readme.md' },
    { id: 'node', icon: Server, title: '节点服务', body: nodeZh, source: 'platform/nodeService/readme.md',
      images: new Map([['./architecture.svg', nodeArchitecture]]) },
    { id: 'ingress', icon: Network, title: '入口服务（设计草案）', body: ingressZh, source: 'platform/ingressService/readme.md',
      images: new Map([['./routes.svg', ingressRoutes]]) },
    { id: 'harness', icon: Terminal, title: '执行框架服务', body: harnessServiceZh, source: 'platform/harnessService/readme.md',
      images: new Map([['./distribution.svg', harnessDistributionZh]]) },
    { id: 'harnessctl', icon: Terminal, title: 'harnessctl', body: harnessZh, source: 'platform/harnessctl/readme.md' },
    { id: 'proxy', icon: Terminal, title: '设备端口代理', body: proxyZh, source: 'platform/agentuse-proxy/readme.md' },
    { id: 'workspace', icon: Building2, title: '工作空间服务', body: workspaceZh, source: 'platform/workspaceService/readme.md',
      images: new Map([['./topology.svg', workspaceTopologyZh]]) },
    { id: 'user', icon: UserRound, title: '用户服务', body: userZh, source: 'platform/userService/readme.md' },
    { id: 'setting', icon: Settings2, title: '配置服务', body: settingZh, source: 'platform/settingService/readme.md' },
    { id: 'agent', icon: AgentIcon, title: '智能体服务', body: agentZh, source: 'platform/agentService/readme.md' },
  ],
  en: [
    { id: 'control-plane', icon: Cloud, title: 'Cloud-native control plane', body: cloudEn, source: 'platform/cloudNativeControlPlane/readme.en.md' },
    { id: 'architecture', icon: Network, title: 'Unified CLI and cascading deployments (proposal)', body: architectureEn, source: 'platform/agentuse/readme.en.md' },
    { id: 'permission', icon: ShieldCheck, title: 'Resource permissions', body: permissionEn, source: 'platform/permissionService/readme.en.md' },
    { id: 'router', icon: Route, title: 'Routes and categories', body: routerEn, source: 'platform/routerService/readme.en.md' },
    { id: 'view', icon: LayoutGrid, title: 'View service', body: viewEn, source: 'platform/viewService/readme.en.md' },
    { id: 'conversation', icon: MessagesSquare, title: 'Conversation service', body: conversationEn, source: 'platform/conversationService/readme.en.md',
      images: new Map([['./topology.en.svg', topologyEn], ['./nesting.en.svg', nestingEn]]) },
    { id: 'channel', icon: Radio, title: 'Chat channel service', body: channelEn, source: 'platform/channelService/readme.en.md' },
    { id: 'decision', icon: CircleHelp, title: 'Decision service', body: decisionEn, source: 'platform/decisionService/readme.en.md' },
    { id: 'inbox', icon: Inbox, title: 'Inbox service', body: inboxEn, source: 'platform/inboxService/readme.en.md' },
    { id: 'item', icon: ListChecks, title: 'Item service', body: itemEn, source: 'platform/itemService/readme.en.md' },
    { id: 'file', icon: Files, title: 'File service', body: fileEn, source: 'platform/fileService/readme.en.md' },
    { id: 'asset', icon: Box, title: 'Asset service', body: assetEn, source: 'platform/assetService/readme.en.md' },
    { id: 'run', icon: Activity, title: 'Execution service', body: runEn, source: 'platform/runService/readme.en.md',
      images: new Map([['./execution.en.svg', executionEn]]) },
    { id: 'page', icon: LayoutGrid, title: 'Page service', body: pageEn, source: 'platform/pageService/readme.en.md',
      images: new Map([['./architecture.svg', pageArchitecture]]) },
    { id: 'metric', icon: ChartLine, title: 'Metric service', body: metricEn, source: 'platform/metricService/readme.en.md' },
    { id: 'export', icon: FileArchive, title: 'Export service', body: exportEn, source: 'platform/exportService/readme.en.md' },
    { id: 'client', icon: MonitorSmartphone, title: 'Client service', body: deviceEn, source: 'platform/clientService/readme.en.md',
      images: new Map([['./connections.en.svg', connectionsEn]]) },
    { id: 'operation', icon: History, title: 'Operation service', body: operationEn, source: 'platform/operationService/readme.md' },
    { id: 'provider', icon: Cloud, title: 'Provider service', body: providerEn, source: 'platform/providerService/readme.en.md' },
    { id: 'infractl', icon: Terminal, title: 'Infrastructure adapters', body: infraEn, source: 'platform/infractl/readme.en.md' },
    { id: 'node', icon: Server, title: 'Node service', body: nodeEn, source: 'platform/nodeService/readme.en.md',
      images: new Map([['./architecture.svg', nodeArchitecture]]) },
    { id: 'ingress', icon: Network, title: 'Ingress service (proposal)', body: ingressEn, source: 'platform/ingressService/readme.en.md',
      images: new Map([['./routes.svg', ingressRoutes]]) },
    { id: 'harness', icon: Terminal, title: 'Harness service', body: harnessServiceEn, source: 'platform/harnessService/readme.en.md',
      images: new Map([['./distribution.en.svg', harnessDistributionEn]]) },
    { id: 'harnessctl', icon: Terminal, title: 'harnessctl', body: harnessEn, source: 'platform/harnessctl/readme.en.md' },
    { id: 'proxy', icon: Terminal, title: 'Device port proxy', body: proxyEn, source: 'platform/agentuse-proxy/readme.en.md' },
    { id: 'workspace', icon: Building2, title: 'Workspace service', body: workspaceEn, source: 'platform/workspaceService/readme.en.md',
      images: new Map([['./topology.en.svg', workspaceTopologyEn]]) },
    { id: 'user', icon: UserRound, title: 'User service', body: userEn, source: 'platform/userService/readme.en.md' },
    { id: 'setting', icon: Settings2, title: 'Configuration service', body: settingEn, source: 'platform/settingService/readme.en.md' },
    { id: 'agent', icon: AgentIcon, title: 'Agent service', body: agentEn, source: 'platform/agentService/readme.en.md' },
  ],
} satisfies Record<Locale, readonly [DocumentTopic, ...DocumentTopic[]]>;

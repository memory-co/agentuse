import { Activity, Building2, LayoutGrid, MessagesSquare, MonitorSmartphone, UserRound } from 'lucide-react';
import type { DocumentTopic } from '@/components/DocumentTopics';
import type { Locale } from '@/lib/i18n';
import viewZh from '../../../../docs/platform/viewService/readme.md?raw';
import viewEn from '../../../../docs/platform/viewService/readme.en.md?raw';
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
import deviceZh from '../../../../docs/platform/deviceService/readme.md?raw';
import deviceEn from '../../../../docs/platform/deviceService/readme.en.md?raw';
import deviceTopologyZh from '../../../../docs/platform/deviceService/topology.svg?url';
import deviceTopologyEn from '../../../../docs/platform/deviceService/topology.en.svg?url';
import workspaceZh from '../../../../docs/platform/workspaceService/readme.md?raw';
import workspaceEn from '../../../../docs/platform/workspaceService/readme.en.md?raw';
import workspaceTopologyZh from '../../../../docs/platform/workspaceService/topology.svg?url';
import workspaceTopologyEn from '../../../../docs/platform/workspaceService/topology.en.svg?url';
import userZh from '../../../../docs/platform/userService/readme.md?raw';
import userEn from '../../../../docs/platform/userService/readme.en.md?raw';

export const platformDocs = {
  zh: [
    { id: 'view', icon: LayoutGrid, title: '视图服务', summary: '内置预设、保存条件与共享权限', body: viewZh, source: 'platform/viewService/readme.md' },
    { id: 'conversation', icon: MessagesSquare, title: '会话服务', summary: '消息、轮次与父子会话', body: conversationZh, source: 'platform/conversationService/readme.md',
      images: new Map([['./topology.svg', topologyZh], ['./nesting.svg', nestingZh]]) },
    { id: 'run', icon: Activity, title: '执行服务', summary: '派发、受理、执行事件与结果', body: runZh, source: 'platform/runService/readme.md',
      images: new Map([['./execution.svg', executionZh]]) },
    { id: 'device', icon: MonitorSmartphone, title: '设备服务', summary: '设备身份、多工作区接入与 Harness', body: deviceZh, source: 'platform/deviceService/readme.md',
      images: new Map([['./topology.svg', deviceTopologyZh]]) },
    { id: 'workspace', icon: Building2, title: '工作空间服务', summary: '成员角色、资源归属与工作空间切换', body: workspaceZh, source: 'platform/workspaceService/readme.md',
      images: new Map([['./topology.svg', workspaceTopologyZh]]) },
    { id: 'user', icon: UserRound, title: '用户服务', summary: '账号身份、登录令牌和工作空间角色', body: userZh, source: 'platform/userService/readme.md' },
  ],
  en: [
    { id: 'view', icon: LayoutGrid, title: 'View service', summary: 'Presets, saved filters, and sharing', body: viewEn, source: 'platform/viewService/readme.en.md' },
    { id: 'conversation', icon: MessagesSquare, title: 'Conversation service', summary: 'Messages, rounds, and child conversations', body: conversationEn, source: 'platform/conversationService/readme.en.md',
      images: new Map([['./topology.en.svg', topologyEn], ['./nesting.en.svg', nestingEn]]) },
    { id: 'run', icon: Activity, title: 'Execution service', summary: 'Dispatch, acceptance, events, and results', body: runEn, source: 'platform/runService/readme.en.md',
      images: new Map([['./execution.en.svg', executionEn]]) },
    { id: 'device', icon: MonitorSmartphone, title: 'Device service', summary: 'Device identity, workspace connections, and harnesses', body: deviceEn, source: 'platform/deviceService/readme.en.md',
      images: new Map([['./topology.en.svg', deviceTopologyEn]]) },
    { id: 'workspace', icon: Building2, title: 'Workspace service', summary: 'Membership, resource ownership, and workspace switching', body: workspaceEn, source: 'platform/workspaceService/readme.en.md',
      images: new Map([['./topology.en.svg', workspaceTopologyEn]]) },
    { id: 'user', icon: UserRound, title: 'User service', summary: 'Accounts, login credentials, and workspace roles', body: userEn, source: 'platform/userService/readme.en.md' },
  ],
} satisfies Record<Locale, readonly [DocumentTopic, ...DocumentTopic[]]>;

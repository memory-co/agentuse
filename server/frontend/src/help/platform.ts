import { Activity, LayoutGrid, MessagesSquare, MonitorSmartphone } from 'lucide-react';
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

export const platformDocs = {
  zh: [
    { id: 'view', icon: LayoutGrid, title: '视图服务', summary: '内置预设、保存条件与共享权限', body: viewZh, source: 'platform/viewService/readme.md' },
    { id: 'conversation', icon: MessagesSquare, title: '会话服务', summary: '消息、轮次与父子会话', body: conversationZh, source: 'platform/conversationService/readme.md',
      images: new Map([['./topology.svg', topologyZh], ['./nesting.svg', nestingZh]]) },
    { id: 'run', icon: Activity, title: '执行服务', summary: '派发、受理、执行事件与结果', body: runZh, source: 'platform/runService/readme.md',
      images: new Map([['./execution.svg', executionZh]]) },
    { id: 'device', icon: MonitorSmartphone, title: '设备服务', summary: '设备身份、多工作区接入与 Harness', body: deviceZh, source: 'platform/deviceService/readme.md',
      images: new Map([['./topology.svg', deviceTopologyZh]]) },
  ],
  en: [
    { id: 'view', icon: LayoutGrid, title: 'View service', summary: 'Presets, saved filters, and sharing', body: viewEn, source: 'platform/viewService/readme.en.md' },
    { id: 'conversation', icon: MessagesSquare, title: 'Conversation service', summary: 'Messages, rounds, and child conversations', body: conversationEn, source: 'platform/conversationService/readme.en.md',
      images: new Map([['./topology.en.svg', topologyEn], ['./nesting.en.svg', nestingEn]]) },
    { id: 'run', icon: Activity, title: 'Execution service', summary: 'Dispatch, acceptance, events, and results', body: runEn, source: 'platform/runService/readme.en.md',
      images: new Map([['./execution.en.svg', executionEn]]) },
    { id: 'device', icon: MonitorSmartphone, title: 'Device service', summary: 'Device identity, workspace connections, and harnesses', body: deviceEn, source: 'platform/deviceService/readme.en.md',
      images: new Map([['./topology.en.svg', deviceTopologyEn]]) },
  ],
} satisfies Record<Locale, readonly [DocumentTopic, ...DocumentTopic[]]>;

import { LayoutGrid, MessagesSquare, MonitorSmartphone } from 'lucide-react';
import type { DocumentTopic } from '@/components/DocumentTopics';
import type { Locale } from '@/lib/i18n';
import viewZh from '../../../../docs/platform/view/readme.md?raw';
import viewEn from '../../../../docs/platform/view/readme.en.md?raw';
import conversationZh from '../../../../docs/platform/conversation/readme.md?raw';
import conversationEn from '../../../../docs/platform/conversation/readme.en.md?raw';
import topologyZh from '../../../../docs/platform/conversation/topology.svg?url';
import topologyEn from '../../../../docs/platform/conversation/topology.en.svg?url';
import executionZh from '../../../../docs/platform/conversation/execution.svg?url';
import executionEn from '../../../../docs/platform/conversation/execution.en.svg?url';
import nestingZh from '../../../../docs/platform/conversation/nesting.svg?url';
import nestingEn from '../../../../docs/platform/conversation/nesting.en.svg?url';
import deviceZh from '../../../../docs/platform/device/readme.md?raw';
import deviceEn from '../../../../docs/platform/device/readme.en.md?raw';
import deviceTopologyZh from '../../../../docs/platform/device/topology.svg?url';
import deviceTopologyEn from '../../../../docs/platform/device/topology.en.svg?url';

export const platformDocs = {
  zh: [
    { id: 'view', icon: LayoutGrid, title: '视图', summary: '内置预设、保存条件与共享权限', body: viewZh, source: 'platform/view/readme.md' },
    { id: 'conversation', icon: MessagesSquare, title: '会话', summary: '拓扑、消息、执行与数据接口', body: conversationZh, source: 'platform/conversation/readme.md',
      images: new Map([['./topology.svg', topologyZh], ['./execution.svg', executionZh], ['./nesting.svg', nestingZh]]) },
    { id: 'device', icon: MonitorSmartphone, title: '设备', summary: '设备身份、多工作区接入与 Harness', body: deviceZh, source: 'platform/device/readme.md',
      images: new Map([['./topology.svg', deviceTopologyZh]]) },
  ],
  en: [
    { id: 'view', icon: LayoutGrid, title: 'Views', summary: 'Built-in presets, saved filters, and access boundaries', body: viewEn, source: 'platform/view/readme.en.md' },
    { id: 'conversation', icon: MessagesSquare, title: 'Conversations', summary: 'Topology, messages, execution, and APIs', body: conversationEn, source: 'platform/conversation/readme.en.md',
      images: new Map([['./topology.en.svg', topologyEn], ['./execution.en.svg', executionEn], ['./nesting.en.svg', nestingEn]]) },
    { id: 'device', icon: MonitorSmartphone, title: 'Devices', summary: 'Device identity, workspace connections, and harnesses', body: deviceEn, source: 'platform/device/readme.en.md',
      images: new Map([['./topology.en.svg', deviceTopologyEn]]) },
  ],
} satisfies Record<Locale, readonly [DocumentTopic, ...DocumentTopic[]]>;

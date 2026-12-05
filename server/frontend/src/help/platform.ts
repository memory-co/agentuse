import { LayoutGrid, MessagesSquare } from 'lucide-react';
import type { DocumentTopic } from '@/components/DocumentTopics';
import type { Locale } from '@/lib/i18n';
import viewZh from '../../../../docs/platform/view/readme.md?raw';
import viewEn from '../../../../docs/platform/view/readme.en.md?raw';
import conversationZh from '../../../../docs/platform/conversation/readme.md?raw';
import conversationEn from '../../../../docs/platform/conversation/readme.en.md?raw';

export const platformDocs = {
  zh: [
    { id: 'view', icon: LayoutGrid, title: '视图', summary: '内置预设、保存条件与共享权限', body: viewZh, source: 'platform/view/readme.md' },
    { id: 'conversation', icon: MessagesSquare, title: '会话', summary: '消息、轮次、执行与事项绑定', body: conversationZh, source: 'platform/conversation/readme.md' },
  ],
  en: [
    { id: 'view', icon: LayoutGrid, title: 'Views', summary: 'Built-in presets, saved filters, and access boundaries', body: viewEn, source: 'platform/view/readme.en.md' },
    { id: 'conversation', icon: MessagesSquare, title: 'Conversations', summary: 'Messages, rounds, execution, and Issue binding', body: conversationEn, source: 'platform/conversation/readme.en.md' },
  ],
} satisfies Record<Locale, readonly [DocumentTopic, ...DocumentTopic[]]>;

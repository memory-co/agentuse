import { BookOpen, Braces, CircleHelp, Plug } from 'lucide-react';
import type { HelpTopic } from '@/components/PageHelp';
import type { Locale } from '@/lib/i18n';
import useZh from '../../../../docs/server/explorer/use/readme.md?raw';
import apiZh from '../../../../docs/server/explorer/api/readme.md?raw';
import schemaZh from '../../../../docs/server/explorer/schema/readme.md?raw';
import faqZh from '../../../../docs/server/explorer/faq/readme.md?raw';
import useEn from '../../../../docs/server/explorer/use/readme.en.md?raw';
import apiEn from '../../../../docs/server/explorer/api/readme.en.md?raw';
import schemaEn from '../../../../docs/server/explorer/schema/readme.en.md?raw';
import faqEn from '../../../../docs/server/explorer/faq/readme.en.md?raw';

export const exploreHelp = {
  zh: [
    {
      id: 'use',
      icon: BookOpen,
      title: '使用说明',
      summary: '开始一次探索，查看进度并继续对话',
      body: useZh,
      source: 'server/explorer/use/readme.md',
    },
    {
      id: 'api',
      icon: Plug,
      title: '对接集成',
      summary: '接入 Client、配置 Agent，或通过 API 发起探索',
      body: apiZh,
      source: 'server/explorer/api/readme.md',
    },
    {
      id: 'schema',
      icon: Braces,
      title: '数据结构',
      summary: '了解会话、消息、执行与 Issue 的关系',
      body: schemaZh,
      source: 'server/explorer/schema/readme.md',
    },
    {
      id: 'faq',
      icon: CircleHelp,
      title: '常见问题',
      summary: '排查找不到 Agent、发送后未执行等情况',
      body: faqZh,
      source: 'server/explorer/faq/readme.md',
    },
  ],
  en: [
    {
      id: 'use',
      icon: BookOpen,
      title: 'Getting started',
      summary: 'Start an exploration, follow progress, and continue the conversation',
      body: useEn,
      source: 'server/explorer/use/readme.en.md',
    },
    {
      id: 'api',
      icon: Plug,
      title: 'Integration',
      summary: 'Connect a Client, configure an Agent, or send requests through the API',
      body: apiEn,
      source: 'server/explorer/api/readme.en.md',
    },
    {
      id: 'schema',
      icon: Braces,
      title: 'Data structure',
      summary: 'See how conversations, messages, runs, and Issues fit together',
      body: schemaEn,
      source: 'server/explorer/schema/readme.en.md',
    },
    {
      id: 'faq',
      icon: CircleHelp,
      title: 'FAQ',
      summary: 'Troubleshoot missing Agents and messages that have yet to run',
      body: faqEn,
      source: 'server/explorer/faq/readme.en.md',
    },
  ],
} satisfies Record<Locale, readonly [HelpTopic, ...HelpTopic[]]>;

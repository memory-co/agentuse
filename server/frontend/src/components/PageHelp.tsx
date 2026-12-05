import { useEffect, useRef } from 'react';
import { ArrowLeft, type LucideIcon } from 'lucide-react';
import { Markdown } from '@/components/Markdown';
import { buttonVariants } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useT } from '@/lib/i18n';

export type HelpTopic = {
  id: string;
  icon: LucideIcon;
  title: string;
  summary: string;
  body: string;
};

export function PageHelp({ page, backHref, topics }: {
  page: string; backHref: string; topics: readonly [HelpTopic, ...HelpTopic[]];
}) {
  const t = useT();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  return <section className="flex min-h-0 min-w-0 flex-1 flex-col">
    <header className="workspace-pane-header">
      <a href={backHref} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'text-muted-foreground' })}>
        <ArrowLeft />{t('help.back', { page })}
      </a>
      <h1 ref={heading} tabIndex={-1} className="text-sm font-semibold outline-none">{t('help.title', { page })}</h1>
    </header>
    <Tabs defaultValue={topics[0].id} className="mx-auto min-h-0 w-full max-w-6xl flex-1 gap-3 px-4 py-4 sm:gap-5 sm:px-6 sm:py-6">
      <TabsList aria-label={t('help.topics')} className="grid w-full shrink-0 auto-cols-fr grid-cols-2 gap-2 bg-transparent p-0 group-data-horizontal/tabs:h-auto md:grid-flow-col md:grid-cols-none">
        {topics.map(({ id, icon: Icon, title, summary }) => <TabsTrigger key={id} value={id}
          className="h-full min-w-0 flex-col items-start justify-start gap-1 rounded-lg border-border bg-panel px-3 py-2 text-left whitespace-normal text-foreground hover:border-input data-active:border-ring data-active:bg-muted sm:gap-2 sm:p-4">
          <span className="flex items-center gap-2 font-semibold"><Icon className="size-4 text-muted-foreground" />{title}</span>
          <span className="hidden text-xs leading-relaxed font-normal text-muted-foreground sm:block">{summary}</span>
        </TabsTrigger>)}
      </TabsList>
      {topics.map(topic => <TabsContent key={topic.id} value={topic.id}
        className="min-h-0 overflow-auto rounded-lg border bg-background focus-visible:ring-2 focus-visible:ring-ring/50">
        <Markdown className="mx-auto max-w-3xl px-4 py-4 sm:px-8 sm:py-8">{topic.body}</Markdown>
      </TabsContent>)}
    </Tabs>
  </section>;
}

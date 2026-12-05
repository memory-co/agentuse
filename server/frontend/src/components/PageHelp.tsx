import { useEffect, useRef } from 'react';
import { ArrowLeft, CircleHelp, type LucideIcon } from 'lucide-react';
import { Markdown } from '@/components/Markdown';
import { buttonVariants } from '@/components/ui/button';
import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { workspaceHref, type HelpSection, type HelpTopicID } from '@/lib/workspace';

export type HelpTopic = {
  id: HelpTopicID;
  icon: LucideIcon;
  title: string;
  summary: string;
  body: string;
};

export function HelpLink({ section, className }: { section: HelpSection; className?: string }) {
  const t = useT();
  return <a href={workspaceHref(`/${section}/help/use`)}
    className={buttonVariants({ variant: 'ghost', size: 'sm', className: cn('ml-auto shrink-0 text-muted-foreground', className) })}>
    <CircleHelp />{t('help.label')}
  </a>;
}

export function PageHelp({ page, backHref, section, topicID, topics }: {
  page: string; backHref: string; section: HelpSection; topicID: HelpTopicID; topics: readonly [HelpTopic, ...HelpTopic[]];
}) {
  const t = useT();
  const heading = useRef<HTMLHeadingElement>(null);
  const active = topics.find(topic => topic.id === topicID) ?? topics[0];
  useEffect(() => { heading.current?.focus(); }, []);
  return <section className="flex min-h-0 min-w-0 flex-1 flex-col">
    <header className="workspace-pane-header">
      <a href={backHref} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'text-muted-foreground' })}>
        <ArrowLeft />{t('help.back', { page })}
      </a>
      <h1 ref={heading} tabIndex={-1} className="text-sm font-semibold outline-none">{t('help.title', { page })}</h1>
    </header>
    <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col gap-3 px-4 py-4 sm:gap-5 sm:px-6 sm:py-6">
      <nav aria-label={t('help.topics')} className="grid w-full shrink-0 auto-cols-fr grid-cols-2 gap-2 md:grid-flow-col md:grid-cols-none">
        {topics.map(({ id, icon: Icon, title, summary }) => <a key={id} href={workspaceHref(`/${section}/help/${id}`)}
          aria-current={id === active.id ? 'page' : undefined}
          className="flex min-w-0 flex-col items-start gap-1 rounded-lg border bg-panel px-3 py-2 text-sm transition-colors hover:border-input focus-visible:outline-ring aria-[current=page]:border-ring aria-[current=page]:bg-muted aria-[current=page]:shadow-sm sm:gap-2 sm:p-4">
          <span className="flex items-center gap-2 font-semibold"><Icon className="size-4 text-muted-foreground" />{title}</span>
          <span className="hidden text-xs leading-relaxed font-normal text-muted-foreground sm:block">{summary}</span>
        </a>)}
      </nav>
      <article key={active.id} aria-label={active.title} tabIndex={0}
        className="min-h-0 flex-1 overflow-auto rounded-lg border bg-background focus-visible:ring-2 focus-visible:ring-ring/50">
        <Markdown className="w-full px-4 py-4 sm:px-8 sm:py-8">{active.body}</Markdown>
      </article>
    </div>
  </section>;
}

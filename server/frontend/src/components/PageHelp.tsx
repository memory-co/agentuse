import { useEffect, useRef } from 'react';
import { ArrowLeft, CircleHelp } from 'lucide-react';
import { DocumentTopics, type DocumentTopic } from '@/components/DocumentTopics';
import { buttonVariants } from '@/components/ui/button';
import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { workspaceHref, type HelpSection, type HelpTopicID } from '@/lib/workspace';

export type HelpTopic = DocumentTopic<HelpTopicID>;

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
  useEffect(() => { heading.current?.focus(); }, []);
  return <section className="flex min-h-0 min-w-0 flex-1 flex-col">
    <header className="workspace-pane-header">
      <a href={backHref} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'text-muted-foreground' })}>
        <ArrowLeft />{t('help.back', { page })}
      </a>
      <h1 ref={heading} tabIndex={-1} className="text-sm font-semibold outline-none">{t('help.title', { page })}</h1>
    </header>
    <DocumentTopics label={t('help.topics')} topics={topics} topicID={topicID} hrefFor={id => workspaceHref(`/${section}/help/${id}`)} />
  </section>;
}

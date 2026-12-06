import { useEffect, useRef } from 'react';
import { ArrowLeft, CircleHelp } from 'lucide-react';
import { DocumentArticle, type DocumentTopic } from '@/components/DocumentTopics';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { buttonVariants } from '@/components/ui/button';
import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { workspaceHref, type HelpSection, type HelpTopicID } from '@/lib/workspace';

export type HelpTopic = DocumentTopic<HelpTopicID>;

export function HelpLink({ section, className, iconOnly, onClick }: {
  section: HelpSection; className?: string; iconOnly?: boolean; onClick?: () => void;
}) {
  const t = useT();
  return <a href={workspaceHref(`/${section}/help/use`)} onClick={onClick}
    aria-label={iconOnly ? t('help.label') : undefined} title={iconOnly ? t('help.label') : undefined}
    className={buttonVariants({ variant: 'ghost', size: iconOnly ? 'icon-sm' : 'sm', className: cn('ml-auto shrink-0 text-muted-foreground', className) })}>
    <CircleHelp />{!iconOnly && t('help.label')}
  </a>;
}

export function PageHelp({ page, backHref, section, topicID, topics }: {
  page: string; backHref: string; section: HelpSection; topicID: HelpTopicID; topics: readonly [HelpTopic, ...HelpTopic[]];
}) {
  const t = useT();
  const heading = useRef<HTMLHeadingElement>(null);
  const active = topics.find(topic => topic.id === topicID) ?? topics[0];
  useEffect(() => { heading.current?.focus(); }, []);
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <WorkspaceSidebar slot="help" className="p-3 pt-4">{close =>
      <nav aria-label={t('help.topics')} className="space-y-0.5">
        <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{t('help.topics')}</h2>
        {topics.map(({ id, icon: Icon, title, summary }) => <a key={id}
          href={workspaceHref(`/${section}/help/${id}`)} onClick={close} title={summary}
          aria-current={id === active.id ? 'page' : undefined}
          className={buttonVariants({ variant: id === active.id ? 'secondary' : 'ghost', size: 'sm', className: 'w-full justify-start max-sm:min-h-9' })}>
          <Icon strokeWidth={1.75} />{title}
        </a>)}
      </nav>
    }</WorkspaceSidebar>
    <section className="flex min-h-0 min-w-0 flex-1 flex-col">
      <header className="workspace-pane-header">
        <a href={backHref} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'text-muted-foreground' })}>
          <ArrowLeft />{t('help.back', { page })}
        </a>
        <h1 ref={heading} tabIndex={-1} className="text-sm font-semibold outline-none">{t('help.title', { page })}</h1>
      </header>
      <DocumentArticle key={active.id} topic={active} />
    </section>
  </div>;
}

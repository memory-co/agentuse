import type { LucideIcon } from 'lucide-react';
import { Markdown } from '@/components/Markdown';
import { documentLink } from '@/lib/document-links';
import { cn } from '@/lib/utils';

export type DocumentTopic<ID extends string = string> = {
  id: ID;
  icon: LucideIcon;
  title: string;
  summary?: string;
  body: string;
  source?: string;
  images?: ReadonlyMap<string, string>;
};

export function DocumentTopics<ID extends string>({ label, topicID, topics, hrefFor }: {
  label: string;
  topicID?: ID;
  topics: readonly [DocumentTopic<ID>, ...DocumentTopic<ID>[]];
  hrefFor: (id: ID) => string;
}) {
  const active = topics.find(topic => topic.id === topicID) ?? topics[0];
  const { source, images } = active;
  const compact = topics.every(topic => !topic.summary);
  return <div className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col gap-3 px-4 py-4 sm:gap-5 sm:px-6 sm:py-6">
    <nav aria-label={label} className={cn('grid w-full shrink-0 gap-2', compact
      ? 'max-h-[35dvh] grid-cols-[repeat(auto-fit,minmax(min(100%,8rem),1fr))] overflow-y-auto'
      : 'auto-cols-fr grid-cols-2 md:grid-flow-col md:grid-cols-none')}>
      {topics.map(({ id, icon: Icon, title, summary }) => <a key={id} href={hrefFor(id)}
        aria-current={id === active.id ? 'page' : undefined}
        className={cn('flex min-w-0 flex-col items-start gap-1 rounded-lg border bg-panel px-3 py-2 text-sm transition-colors hover:border-input focus-visible:outline-ring focus-visible:-outline-offset-2 aria-[current=page]:border-ring aria-[current=page]:bg-muted aria-[current=page]:shadow-sm',
          compact ? 'min-h-10 justify-center' : 'sm:gap-2 sm:p-4')}>
        <span className="flex items-center gap-2 font-semibold"><Icon className="size-4 text-muted-foreground" />{title}</span>
        {summary && <span className="hidden text-xs leading-relaxed font-normal text-muted-foreground sm:block">{summary}</span>}
      </a>)}
    </nav>
    <article key={active.id} aria-label={active.title} tabIndex={0}
      className="min-h-0 flex-1 overflow-auto rounded-lg border bg-background focus-visible:ring-2 focus-visible:ring-ring/50">
      <Markdown className="w-full px-4 py-4 sm:px-8 sm:py-8" images={images} rewriteLink={source ? href => {
        const image = images?.get(href);
        return image ? { href: image } : documentLink(source, href);
      } : undefined}>
        {active.body}
      </Markdown>
    </article>
  </div>;
}

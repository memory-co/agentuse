import type { LucideIcon } from 'lucide-react';
import { Markdown } from '@/components/Markdown';
import { buttonVariants } from '@/components/ui/button';
import { documentLink } from '@/lib/document-links';

export type DocumentTopic<ID extends string = string> = {
  id: ID;
  icon: LucideIcon;
  title: string;
  summary?: string;
  body: string;
  source?: string;
  images?: ReadonlyMap<string, string>;
};

export function DocumentTopicLinks<ID extends string>({ label, activeID, topics, hrefFor, onSelect }: {
  label: string;
  activeID: ID;
  topics: readonly DocumentTopic<ID>[];
  hrefFor: (id: ID) => string;
  onSelect?: () => void;
}) {
  return <nav aria-label={label} className="space-y-0.5">
    <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{label}</h2>
    {topics.map(({ id, icon: Icon, title, summary }) => <a key={id}
      href={hrefFor(id)} onClick={onSelect} title={summary}
      aria-current={id === activeID ? 'page' : undefined}
      className={buttonVariants({ variant: id === activeID ? 'secondary' : 'ghost', size: 'sm', className: 'w-full justify-start max-sm:min-h-9' })}>
      <Icon strokeWidth={1.75} /><span className="truncate">{title}</span>
    </a>)}
  </nav>;
}

export function DocumentArticle({ topic }: { topic: DocumentTopic }) {
  const { title, body, source, images } = topic;
  return <article aria-label={title} tabIndex={0}
    className="min-h-0 flex-1 overflow-auto bg-background focus-visible:ring-2 focus-visible:ring-ring/50">
    <Markdown className="w-full px-4 py-4 sm:px-8 sm:py-8" images={images} rewriteLink={source ? href => {
      const image = images?.get(href);
      return image ? { href: image } : documentLink(source, href);
    } : undefined}>
      {body}
    </Markdown>
  </article>;
}

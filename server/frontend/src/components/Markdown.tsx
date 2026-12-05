import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { cn } from '@/lib/utils';

export function Markdown({ children, className, density = 'document', rewriteLink, images }: {
  children: string; className?: string; density?: 'document' | 'compact';
  rewriteLink?: (href: string) => { href: string; target?: string } | undefined;
  images?: ReadonlyMap<string, string>;
}) {
  return <div className={cn('markdown min-w-0 [overflow-wrap:anywhere]', className)} data-markdown data-density={density}>
    <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml components={{
      a: ({ node: _node, href, ...props }) => <a {...props} href={href} target="_blank" rel="noopener noreferrer" {...(href ? rewriteLink?.(href) : undefined)} />,
      img: ({ node: _node, src, ...props }) => <img {...props} src={src ? images?.get(src) ?? src : undefined} />,
      table: ({ node: _node, ...props }) => <div className="markdown-table"><table {...props} /></div>,
    }}>{children}</ReactMarkdown>
  </div>;
}

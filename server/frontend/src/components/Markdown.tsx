import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { cn } from '@/lib/utils';

export function Markdown({ children, className, density = 'document' }: { children: string; className?: string; density?: 'document' | 'compact' }) {
  return <div className={cn('markdown min-w-0 [overflow-wrap:anywhere]', className)} data-markdown data-density={density}>
    <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml components={{
      a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noopener noreferrer" />,
      table: ({ node: _node, ...props }) => <div className="markdown-table"><table {...props} /></div>,
    }}>{children}</ReactMarkdown>
  </div>;
}

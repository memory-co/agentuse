import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';

export function PaneProgress() {
  const t = useT();
  return <div role="progressbar" aria-label={t('common.loading')}
    className="pane-loading pointer-events-none absolute inset-x-0 top-0 z-10 h-0.5 overflow-hidden">
    <div className="pane-progress-segment h-full w-[28%] rounded-full bg-sky-600 dark:bg-sky-400 forced-colors:bg-[Highlight]" />
  </div>;
}

export function PaneSkeleton({ variant }: { variant: 'conversation' | 'list' | 'detail' }) {
  if (variant === 'list') return <div aria-hidden="true" className="pane-loading">
    {[0, 1, 2, 3].map(row => <div key={row} className="flex h-14 items-center gap-3 border-b px-4">
      <div className="size-3 shrink-0 rounded-full bg-muted" />
      <div className="h-2.5 w-10 shrink-0 rounded-full bg-muted" />
      <div className={row % 2 ? 'h-2.5 w-2/5 rounded-full bg-muted' : 'h-2.5 w-1/2 rounded-full bg-muted'} />
    </div>)}
  </div>;

  return <div aria-hidden="true" className={cn('pane-loading conversation-column space-y-4 py-6 sm:py-8', variant === 'conversation' && 'max-w-none')}>
    {variant === 'conversation'
      ? <div className="mb-7 ml-auto h-11 w-1/3 rounded-2xl bg-muted/80" />
      : <div className="mb-6 h-5 w-1/3 rounded-full bg-muted" />}
    <div className="h-2.5 w-3/5 rounded-full bg-muted" />
    <div className="h-2.5 w-2/5 rounded-full bg-muted" />
  </div>;
}

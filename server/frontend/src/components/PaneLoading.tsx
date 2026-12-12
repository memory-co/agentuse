import { createContext, useCallback, useContext, useLayoutEffect, useState, type ReactNode } from 'react';
import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';

const LoadingContext = createContext<(() => () => void) | null>(null);

// Place inside the positioned frame, outside its scrolling content.
export function LoadingScope({ children }: { children: ReactNode }) {
  const [pending, setPending] = useState(0);
  const begin = useCallback(() => {
    setPending(count => count + 1);
    return () => setPending(count => count - 1);
  }, []);

  return <LoadingContext.Provider value={begin}>
    {pending > 0 && <PaneProgress />}
    {children}
  </LoadingContext.Provider>;
}

type SkeletonVariant = 'conversation' | 'list' | 'detail';

export function Loading({ variant }: { variant?: SkeletonVariant }) {
  const begin = useContext(LoadingContext);
  useLayoutEffect(() => begin?.(), [begin]);
  if (!begin) return <StandaloneLoading />;
  return variant ? <SkeletonRows variant={variant} /> : null;
}

function StandaloneLoading() {
  const t = useT();
  return <div role="status" className="pane-loading grid place-items-center py-6 text-sky-600 dark:text-sky-400">
    <LoadingBars className="size-7" />
    <span className="sr-only">{t('common.loading')}</span>
  </div>;
}

export function LoadingBars({ className }: { className?: string }) {
  return <span aria-hidden="true" className={cn('loading-bars inline-flex size-4 shrink-0 items-center justify-evenly', className)}>
    <span /><span /><span />
  </span>;
}

function PaneProgress() {
  const t = useT();
  return <div role="progressbar" aria-label={t('common.loading')}
    className="pane-loading pointer-events-none absolute inset-x-0 top-0 z-10 h-0.5 overflow-hidden">
    <div className="pane-progress-segment h-full w-[28%] rounded-full bg-sky-600 dark:bg-sky-400 forced-colors:bg-[Highlight]" />
  </div>;
}

function SkeletonRows({ variant }: { variant: SkeletonVariant }) {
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

import { createContext, useCallback, useContext, useId, useLayoutEffect, useState, type ReactNode } from 'react';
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
  return <div role="status" className="pane-loading grid place-items-center py-6 text-muted-foreground">
    <LoadingDots standalone />
    <span className="sr-only">{t('common.loading')}</span>
  </div>;
}

export function LoadingDots({ standalone = false, className }: { standalone?: boolean; className?: string }) {
  const filterId = useId();
  return <svg aria-hidden="true" viewBox="0 0 80 24" fill="currentColor"
    className={cn('loading-dots shrink-0', standalone ? 'h-6 w-20' : 'size-4', className)}>
    {/* Merge nearby dots at full size. Keep small button icons sharp. */}
    {standalone && <defs>
      <filter id={filterId} colorInterpolationFilters="sRGB">
        <feGaussianBlur stdDeviation="1.7" />
        <feComponentTransfer>
          <feFuncA type="linear" slope="10" intercept="-3.5" />
        </feComponentTransfer>
      </filter>
    </defs>}
    <g filter={standalone ? `url(#${filterId})` : undefined}>
      <g opacity={standalone ? 1 : 0.55} fill={standalone ? 'color-mix(in srgb, currentColor 65%, var(--background))' : undefined}>
        {[10, 30, 50, 70].map(x => <circle key={x} cx={x} cy="12" r="4.5" />)}
      </g>
      <ellipse cx="10" cy="12" rx="6" ry="5.5" />
    </g>
  </svg>;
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

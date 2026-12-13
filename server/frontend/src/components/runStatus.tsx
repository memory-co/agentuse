import type { ComponentType } from 'react';
import { CircleAlert, CircleCheck, CircleHelp, CircleMinus, Orbit } from 'lucide-react';
import type { Run } from '@/lib/types';
import { cn } from '@/lib/utils';

function RunningIcon({ className }: { className?: string }) {
  return <Orbit aria-hidden="true" className={cn('shrink-0 motion-safe:animate-[spin_2s_linear_infinite]', className)} />;
}

export const runSummaryStyles = {
  running: { Icon: RunningIcon, className: 'bg-running text-running-foreground hover:bg-running-hover' },
  waiting: { Icon: CircleHelp, className: 'bg-amber-500/10 text-amber-800 dark:text-amber-300' },
  completed: { Icon: CircleCheck, className: 'text-muted-foreground' },
  failed: { Icon: CircleAlert, className: 'bg-destructive/10 text-destructive' },
  cancelled: { Icon: CircleMinus, className: 'text-muted-foreground' },
} satisfies Record<Run['status'], { Icon: ComponentType<{ className?: string }>; className: string }>;

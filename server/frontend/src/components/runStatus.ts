import type { ComponentType } from 'react';
import { CircleAlert, CircleCheck, CircleHelp, CircleMinus } from 'lucide-react';
import { LoadingDots } from '@/components/PaneLoading';
import type { Run } from '@/lib/types';

export const runSummaryStyles = {
  running: { Icon: LoadingDots, className: 'bg-sky-500/10 text-sky-800 dark:text-sky-300' },
  waiting: { Icon: CircleHelp, className: 'bg-amber-500/10 text-amber-800 dark:text-amber-300' },
  completed: { Icon: CircleCheck, className: 'text-muted-foreground' },
  failed: { Icon: CircleAlert, className: 'bg-destructive/10 text-destructive' },
  cancelled: { Icon: CircleMinus, className: 'text-muted-foreground' },
} satisfies Record<Run['status'], { Icon: ComponentType<{ className?: string }>; className: string }>;

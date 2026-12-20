import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';

export function TypeChoice({ icon: Icon, selected, onClick, disabled, children }: {
  icon: LucideIcon; selected: boolean; onClick: () => void; disabled?: boolean; children: ReactNode;
}) {
  return <button type="button" aria-pressed={selected} onClick={onClick} disabled={disabled}
    className="flex min-w-0 flex-col items-center justify-center gap-1.5 rounded-lg border px-1 py-3 text-muted-foreground enabled:hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring aria-pressed:border-foreground aria-pressed:bg-muted aria-pressed:text-foreground disabled:opacity-50">
    <Icon className="size-5" />{children}
  </button>;
}

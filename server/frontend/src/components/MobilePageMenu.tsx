import { createContext, useContext, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { AlignLeft } from 'lucide-react';
import { WorkspaceOptions } from '@/components/WorkspacePicker';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';
import { useNavigationSurface } from '@/lib/navigation';
import { cn } from '@/lib/utils';
import type { Workspace } from '@/services/workspaces';

const PageMenuContext = createContext<{
  target: HTMLDivElement | null;
  setTarget: (target: HTMLDivElement | null) => void;
  open: boolean;
  setOpen: (value: boolean) => void;
} | null>(null);

export function PageMenuScope({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<HTMLDivElement | null>(null);
  const [open, setOpen] = useState(false);
  return <PageMenuContext.Provider value={{ target, setTarget, open, setOpen }}>{children}</PageMenuContext.Provider>;
}

export function MobilePageMenu({ workspace, workspaces, canCreate, showPageLinks }: {
  workspace: Workspace; workspaces: Workspace[]; canCreate: boolean; showPageLinks: boolean;
}) {
  const t = useT();
  const menu = useContext(PageMenuContext)!;
  return <Popover open={menu.open} onOpenChange={menu.setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="outline" className="size-11 rounded-full"
      aria-label={t('nav.openNav')} title={t('nav.openNav')} />}>
      <AlignLeft className="size-5" strokeWidth={1.9} />
    </PopoverTrigger>
    <PopoverContent align="start" sideOffset={8} className="max-h-[min(72dvh,32rem)] w-72 max-w-[calc(100vw-1.5rem)] gap-1 overflow-y-auto rounded-2xl p-2">
      <PopoverTitle className="px-2 py-1.5 text-xs text-muted-foreground">{t('workspace.switch')}</PopoverTitle>
      <WorkspaceOptions active={workspace} workspaces={workspaces} canCreate={canCreate} onPick={() => menu.setOpen(false)} />
      {showPageLinks && <div ref={menu.setTarget} className="mt-1 border-t pt-2 empty:hidden" />}
    </PopoverContent>
  </Popover>;
}

export function WorkspaceSidebar({ children, className }: {
  children: (onSelect?: () => void) => ReactNode; className?: string;
}) {
  const mobile = useNavigationSurface() === 'mobile';
  const menu = useContext(PageMenuContext);
  if (!mobile) return <aside className={cn('workspace-subnav', className)}>{children()}</aside>;
  if (!menu?.open || !menu.target) return null;
  return createPortal(children(() => menu.setOpen(false)), menu.target);
}

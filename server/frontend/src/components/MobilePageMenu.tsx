import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { AlignLeft } from 'lucide-react';
import { LoadingScope } from '@/components/PaneLoading';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';
import { useNavigationSurface } from '@/lib/navigation';
import { cn } from '@/lib/utils';

type SidebarSlot = 'page' | 'help';

const PageMenuContext = createContext<{
  activeSidebar: SidebarSlot;
  target: HTMLDivElement | null;
  setTarget: (target: HTMLDivElement | null) => void;
  open: boolean;
  setOpen: (value: boolean) => void;
} | null>(null);

export function PageMenuScope({ children, activeSidebar }: { children: ReactNode; activeSidebar: SidebarSlot }) {
  const [target, setTarget] = useState<HTMLDivElement | null>(null);
  const [open, setOpen] = useState(false);
  return <PageMenuContext.Provider value={{ activeSidebar, target, setTarget, open, setOpen }}>{children}</PageMenuContext.Provider>;
}

export function MobilePageMenu({ showPageLinks }: { showPageLinks: boolean }) {
  const t = useT();
  const { open, setOpen, setTarget } = useContext(PageMenuContext)!;
  useEffect(() => {
    if (!showPageLinks) setOpen(false);
  }, [setOpen, showPageLinks]);
  if (!showPageLinks) return null;
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="outline" className="size-11 rounded-full"
      aria-label={t('nav.openNav')} title={t('nav.openNav')} />}>
      <AlignLeft className="size-5" strokeWidth={1.9} />
    </PopoverTrigger>
    <PopoverContent align="start" sideOffset={8} className="max-h-[min(72dvh,32rem)] w-72 max-w-[calc(100vw-1.5rem)] gap-1 overflow-y-auto rounded-2xl p-2">
      <PopoverTitle className="sr-only">{t('nav.openNav')}</PopoverTitle>
      <div ref={setTarget} />
    </PopoverContent>
  </Popover>;
}

export function WorkspaceSidebar({ children, className, slot = 'page' }: {
  children: (onSelect?: () => void) => ReactNode; className?: string; slot?: SidebarSlot;
}) {
  const mobile = useNavigationSurface() === 'mobile';
  const menu = useContext(PageMenuContext);
  if (!mobile) return <aside className="workspace-subnav relative overflow-hidden">
    <LoadingScope>
      <div className={cn('h-full overflow-auto', className)}>{children()}</div>
    </LoadingScope>
  </aside>;
  if (!menu?.open || !menu.target || slot !== menu.activeSidebar) return null;
  return createPortal(<LoadingScope>{children(() => menu.setOpen(false))}</LoadingScope>, menu.target);
}

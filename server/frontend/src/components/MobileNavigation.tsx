import { useState } from 'react';
import { LayoutGrid, Pin, PinOff } from 'lucide-react';
import { ErrorState } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet';
import { useT } from '@/lib/i18n';
import { destinations } from '@/lib/navigation';
import { cn } from '@/lib/utils';
import { workspaceHref } from '@/lib/workspace';
import { useNavigationView } from '@/services/views';

export function MobileNavigation({ section }: { section: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { entries, view, save, canEdit } = useNavigationView('mobile');
  const pinned = entries.map(item => item.id);
  const moreActive = destinations.some(item => item.id === section) && !entries.some(item => item.id === section);

  return <nav aria-label={t('nav.main')} className="flex shrink-0 items-stretch gap-1 border-t bg-canvas px-1.5 pt-1 pb-[max(.25rem,env(safe-area-inset-bottom))]">
    {entries.length > 0 && <div className="flex min-w-0 flex-1 gap-1 overflow-x-auto [scrollbar-width:none]">
      {entries.map(({ id, icon: Icon, label }) => <a key={id} href={workspaceHref('/' + id)}
        aria-current={section === id ? 'page' : undefined} title={t(label)}
        className="flex min-h-12 min-w-11 flex-1 flex-col items-center justify-center gap-0.5 rounded-xl px-0.5 text-[10px] font-medium text-muted-foreground hover:bg-accent focus-visible:outline-ring focus-visible:-outline-offset-2 aria-[current=page]:bg-nav-active aria-[current=page]:text-foreground">
        <Icon className="size-5" strokeWidth={1.75} /><span className="max-w-full truncate">{t(label)}</span>
      </a>)}
    </div>}
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger render={<Button variant="ghost" className={cn(
        'ml-auto grid h-auto min-h-12 min-w-12 shrink-0 justify-items-center gap-0.5 rounded-xl px-2 py-1 text-[10px] text-muted-foreground [&_svg]:size-5',
        moreActive && 'bg-nav-active text-foreground',
      )} />}>
        <LayoutGrid strokeWidth={1.75} />{t('navigation.more')}
      </SheetTrigger>
      <SheetContent side="bottom" className="max-h-[85dvh] gap-0 overflow-y-auto rounded-t-2xl pb-[env(safe-area-inset-bottom)]">
        <SheetHeader className="pr-12">
          <SheetTitle>{t('navigation.more')}</SheetTitle>
          <SheetDescription>{t('navigation.moreDescription')}</SheetDescription>
        </SheetHeader>
        <div className="grid grid-cols-2 gap-2 px-4">
          {destinations.map(({ id, icon: Icon, label }) => {
            const fixed = pinned.includes(id);
            const pinLabel = t(fixed ? 'navigation.unpin' : 'navigation.pin', { name: t(label) });
            return <div key={id} className={cn('flex min-w-0 items-center gap-1 rounded-xl border p-1', section === id && 'bg-panel')}>
              <a href={workspaceHref('/' + id)} onClick={() => setOpen(false)} aria-current={section === id ? 'page' : undefined}
                className="flex min-h-14 min-w-0 flex-1 flex-col justify-center gap-1 rounded-lg px-2 text-sm font-medium hover:bg-accent focus-visible:outline-ring">
                <Icon className="size-[18px] text-muted-foreground" strokeWidth={1.75} /><span className="truncate">{t(label)}</span>
              </a>
              <Button variant="ghost" size="icon" className="size-11 shrink-0 text-muted-foreground" aria-label={pinLabel} title={pinLabel}
                disabled={!canEdit} onClick={() => save.mutate(fixed ? pinned.filter(item => item !== id) : [...pinned, id])}>
                {fixed ? <PinOff /> : <Pin />}
              </Button>
            </div>;
          })}
        </div>
        {(save.isError || view.isError) && <div role="alert" className="px-4 pt-3"><ErrorState error={save.error ?? view.error} /></div>}
        <Button variant="ghost" nativeButton={false} render={<a href={workspaceHref('/settings/navigation')} />}
          className="m-3 self-start" onClick={() => setOpen(false)}>{t('navigation.manage')}</Button>
      </SheetContent>
    </Sheet>
  </nav>;
}

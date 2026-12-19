import { useState } from 'react';
import { LayoutGrid, Pin, PinOff, Search } from 'lucide-react';
import { ErrorState } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { useMenuLinks } from '@/lib/navigation';
import { categoryHref, workspaceHref } from '@/lib/workspace';
import { useNavigationView } from '@/services/views';
import { InboxIndicator } from '@/components/InboxIndicator';

export function MobileNavigation({ section }: { section: string }) {
  const t = useT();
  const { entries, available } = useNavigationView('mobile');
  const moreActive = section === 'more' || (available.some(item => item.id === section) && !entries.some(item => item.id === section));
  const itemClass = 'grid min-h-11 min-w-14 flex-1 shrink-0 content-center justify-items-center gap-0.5 rounded-full px-0.5 text-muted-foreground hover:bg-accent focus-visible:outline-ring focus-visible:-outline-offset-2 aria-[current=page]:bg-nav-active aria-[current=page]:text-foreground';
  return <nav aria-label={t('nav.main')}
    className="absolute inset-x-3 bottom-[calc(.5rem+env(safe-area-inset-bottom))] z-10 flex items-stretch rounded-full border bg-background/95 p-1 text-nav shadow-(--floating-shadow) backdrop-blur-xl">
    {entries.length > 0 && <div className="flex min-w-0 flex-1 overflow-x-auto rounded-full [scrollbar-width:none]">
      {entries.map(({ id, icon: Icon, label }) => <a key={id} href={workspaceHref('/' + id)}
        aria-current={section === id ? 'page' : undefined} title={t(label)} className={cn('relative', itemClass)}>
        <Icon className="size-5" strokeWidth={1.75} /><span className="max-w-full truncate">{t(label)}</span>
        {id === 'explore' && <InboxIndicator />}
      </a>)}
    </div>}
    <a href={workspaceHref('/more')} aria-current={section === 'more' ? 'page' : undefined}
      style={{ flexBasis: `${100 / (entries.length + 1)}%` }}
      className={cn(itemClass, 'ml-auto max-w-28 flex-none', moreActive && 'bg-nav-active text-foreground')}>
      <LayoutGrid className="size-5" strokeWidth={1.75} />{t('navigation.more')}
    </a>
  </nav>;
}

export function MorePage() {
  const t = useT();
  const [search, setSearch] = useState('');
  const { entries, available, view, save, canEdit } = useNavigationView('mobile');
  const pinned = entries.map(item => item.id);
  const term = search.trim().toLocaleLowerCase();
  const visible = useMenuLinks(available).filter(({ id, label, route }) => (route?.name || t(label)).toLocaleLowerCase().includes(term) || id.includes(term));

  return <section className="mx-auto flex min-h-0 w-full max-w-xl flex-1 flex-col">
    <div className="min-h-0 flex-1 overflow-y-auto px-4 pt-2 pb-4">
      <header className="mb-4 flex items-center justify-between gap-2">
        <h1>{t('navigation.more')}</h1>
        <Button variant="ghost" size="sm" nativeButton={false} render={<a href={workspaceHref('/settings/navigation')} />}>
          {t('navigation.manage')}
        </Button>
      </header>
      <div className="grid grid-cols-2 gap-3">
        {visible.map(({ id, key, route, icon: Icon, label }) => {
          const fixed = pinned.includes(id);
          const pinLabel = t(fixed ? 'navigation.unpin' : 'navigation.pin', { name: t(label) });
          return <div key={key} className="relative min-w-0 rounded-2xl border bg-card shadow-xs">
            <a href={route ? categoryHref(route.module, route.category!) : workspaceHref('/' + id)} className="flex min-h-26 flex-col justify-between gap-2 rounded-2xl px-3.5 py-3.5 pr-11 hover:bg-accent/70 focus-visible:outline-ring">
              <span className="break-words">{route?.name || t(label)}</span>
              <span className="grid size-9 place-items-center rounded-xl bg-muted text-foreground"><Icon className="size-5" strokeWidth={1.75} /></span>
            </a>
            {!route && <Button variant="ghost" size="icon" className={cn('absolute top-1 right-1 size-10 rounded-full text-muted-foreground', fixed && 'text-foreground')}
              aria-label={pinLabel} title={pinLabel} disabled={!canEdit}
              onClick={() => save.mutate(fixed ? pinned.filter(item => item !== id) : [...pinned, id])}>
              {fixed ? <PinOff /> : <Pin />}
            </Button>}
          </div>;
        })}
      </div>
      {!visible.length && <p className="py-4 text-center text-muted-foreground" role="status">{t('navigation.noMatches')}</p>}
      {(save.isError || view.isError) && <div role="alert" className="pt-3"><ErrorState error={save.error ?? view.error} /></div>}
    </div>
    <div className="relative mx-4 mb-2 shrink-0">
      <Search className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input type="search" value={search} onChange={event => setSearch(event.target.value)}
        aria-label={t('navigation.search')} placeholder={t('navigation.search')}
        className="h-11 rounded-full bg-background pl-10 shadow-xs" />
    </div>
  </section>;
}

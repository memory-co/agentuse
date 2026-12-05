import { useState } from 'react';
import { ArrowDown, ArrowUp, Pin, PinOff } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { useT } from '@/lib/i18n';
import { destinations, useNavigationSurface, type NavigationSurface } from '@/lib/navigation';
import { useNavigationView } from '@/services/views';

export function NavigationSettings() {
  const t = useT();
  const currentSurface = useNavigationSurface();
  const [surface, setSurface] = useState(currentSurface);
  return <div className="grid max-w-lg gap-4">
    <div role="group" aria-label={t('navigation.manage')} className="flex w-fit gap-1 rounded-lg border p-0.5">
      {(['mobile', 'desktop'] as const).map(item => <Button key={item} variant={surface === item ? 'secondary' : 'ghost'}
        size="sm" aria-pressed={surface === item} onClick={() => setSurface(item)}>{t(`navigation.${item}`)}</Button>)}
    </div>
    <NavigationOrder key={surface} surface={surface} />
  </div>;
}

function NavigationOrder({ surface }: { surface: NavigationSurface }) {
  const t = useT();
  const { entries, view, save, canEdit } = useNavigationView(surface);
  if (view.isPending) return <Loading />;
  if (!view.data) return <ErrorState error={view.error} />;

  const ids = entries.map(item => item.id);
  const unpinned = surface === 'mobile' ? destinations.filter(item => !ids.includes(item.id)) : [];
  const move = (from: number, to: number) => {
    const next = [...ids];
    const [entry] = next.splice(from, 1);
    next.splice(to, 0, entry);
    save.mutate(next);
  };

  return <>
    <p className="text-sm text-muted-foreground">{t(surface === 'mobile' ? 'navigation.mobileDescription' : 'navigation.desktopDescription')}</p>
    {save.isError && <div role="alert"><ErrorState error={save.error} /></div>}
    {entries.length > 0 && <ol className="divide-y rounded-xl border">
      {entries.map(({ id, icon: Icon, label }, index) => {
        const up = t('navigation.moveUp', { name: t(label) });
        const down = t('navigation.moveDown', { name: t(label) });
        const unpin = t('navigation.unpin', { name: t(label) });
        return <li key={id} className="flex min-h-12 items-center gap-1 px-2 py-1 text-sm">
          <Icon className="mx-1 size-4 text-muted-foreground" strokeWidth={1.75} /><span className="min-w-0 flex-1 truncate">{t(label)}</span>
          <Button variant="ghost" size="icon" className="size-10" aria-label={up} title={up}
            disabled={!canEdit || index === 0} onClick={() => move(index, index - 1)}><ArrowUp /></Button>
          <Button variant="ghost" size="icon" className="size-10" aria-label={down} title={down}
            disabled={!canEdit || index === entries.length - 1} onClick={() => move(index, index + 1)}><ArrowDown /></Button>
          {surface === 'mobile' && <Button variant="ghost" size="icon" className="size-10" aria-label={unpin} title={unpin}
            disabled={!canEdit} onClick={() => save.mutate(ids.filter(item => item !== id))}><PinOff /></Button>}
        </li>;
      })}
    </ol>}
    {unpinned.length > 0 && <section className="grid gap-2">
      <h2 className="text-sm font-medium">{t('navigation.notPinned')}</h2>
      <ul className="divide-y rounded-xl border">
        {unpinned.map(({ id, icon: Icon, label }) => {
          const pin = t('navigation.pin', { name: t(label) });
          return <li key={id} className="flex min-h-12 items-center gap-1 px-2 py-1 text-sm">
            <Icon className="mx-1 size-4 text-muted-foreground" strokeWidth={1.75} /><span className="min-w-0 flex-1 truncate">{t(label)}</span>
            <Button variant="ghost" size="icon" className="size-10" aria-label={pin} title={pin}
              disabled={!canEdit} onClick={() => save.mutate([...ids, id])}><Pin /></Button>
          </li>;
        })}
      </ul>
    </section>}
  </>;
}

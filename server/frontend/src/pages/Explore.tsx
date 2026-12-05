import { useState, type ReactNode } from 'react';
import { PanelLeft, Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetTrigger } from '@/components/ui/sheet';
import { HelpLink } from '@/components/PageHelp';
import { ErrorState, Loading } from '@/components/Shared';
import { NewConversation, statusLabel } from '@/pages/Conversations';
import { useExploreOverview } from '@/services/catalog';
import { useActiveUserId } from '@/services/session';
import { useConversations } from '@/services/conversations';
import { useNavigationSurface } from '@/lib/navigation';
import { workspaceHref } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import { useLocale, useT } from '@/lib/i18n';
import type { Conversation, ConversationStatus } from '@/lib/types';

const statuses: ConversationStatus[] = ['idle', 'pending', 'running', 'waiting', 'resolved'];

export function Explore({ children, conversationHeader, active, onCreated }: {
  children?: ReactNode; conversationHeader?: ReactNode; active?: string; onCreated: (id: string) => void;
}) {
  const t = useT();
  const mobile = useNavigationSurface() === 'mobile';
  const [menuOpen, setMenuOpen] = useState(false);
  const [overview, setOverview] = useState(false);
  const inbox = useConversations();
  const user = useActiveUserId();
  const conversations = inbox.data?.filter(item => item.user_id === user || item.created_by === user) ?? [];
  const current = inbox.data?.find(item => item.id === active);
  const entries = current && !conversations.some(item => item.id === current.id) ? [current, ...conversations] : conversations;
  const showOverview = overview && !children;
  const sidebar = <>
    <div className="mb-4 flex gap-1">
      <Button render={<a href={workspaceHref('/explore')} />} nativeButton={false} variant={!overview && !children ? 'secondary' : 'ghost'} size="sm"
        onClick={() => { setOverview(false); setMenuOpen(false); }}><Plus />{t('v4.start')}</Button>
      <Button render={<a href={workspaceHref('/explore')} />} nativeButton={false} variant={showOverview ? 'secondary' : 'ghost'} size="sm"
        onClick={() => { setOverview(true); setMenuOpen(false); }}>{t('v4.overview')}</Button>
    </div>
    <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{t('v4.inbox')}</h2>
    {inbox.isPending && <Loading />}
    {inbox.isError && <ErrorState error={inbox.error} />}
    <ul className="space-y-0.5">
      {entries.map(conversation => <li key={conversation.id}>
        <a className={cn('flex min-h-9 items-center gap-2 rounded-md px-2 py-1.5 text-sm hover:bg-accent', active === conversation.id && 'bg-accent font-medium')}
          href={workspaceHref('/explore/conversations/' + encodeURIComponent(conversation.id))} onClick={() => setMenuOpen(false)} aria-current={active === conversation.id ? 'page' : undefined}>
          <span className="min-w-0 flex-1 truncate">{conversation.title || t('nav.new')}</span>
          {conversation.status !== 'idle' && conversation.status !== 'resolved' && <span title={statusLabel(conversation.status)} className="size-1.5 rounded-full bg-primary" />}
        </a>
      </li>)}
    </ul>
  </>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden sm:flex-row">
    {!mobile && <aside className="workspace-subnav p-3 pt-4">{sidebar}</aside>}
    <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <header className="workspace-pane-header flex-nowrap">
        {mobile && <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
          <SheetTrigger render={<Button variant="ghost" size="icon" className="-ml-2.5 size-10 shrink-0" aria-label={t('navigation.exploreMenu')} />}>
            <PanelLeft />
          </SheetTrigger>
          <SheetContent side="left" className="gap-0 overflow-hidden pt-[env(safe-area-inset-top)]">
            <SheetHeader className="border-b pr-12">
              <SheetTitle>{t('nav.explore')}</SheetTitle>
            </SheetHeader>
            <div className="flex-1 overflow-y-auto p-3 pb-[max(.75rem,env(safe-area-inset-bottom))]">{sidebar}</div>
          </SheetContent>
        </Sheet>}
        {conversationHeader ?? <span className="text-sm font-semibold">{t('nav.explore')}</span>}
        <HelpLink section="explorer" />
      </header>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-auto">
        {children ?? (showOverview ? <Overview conversations={conversations} /> : <NewConversation onCreated={onCreated} />)}
      </div>
    </div>
  </div>;
}

function Overview({ conversations: inbox }: { conversations: Conversation[] }) {
  const t = useT();
  const locale = useLocale();
  const overview = useExploreOverview(true);
  const [period, setPeriod] = useState<'daily' | 'weekly' | 'total'>('daily');
  if (overview.isPending) return <Loading />;
  if (overview.isError) return <ErrorState error={overview.error} />;
  const { conversations, activity } = overview.data;
  const total = Object.values(conversations).reduce((sum, count) => sum + count, 0);
  const amount = (day: (typeof activity)[number]) => (day.input_tokens ?? 0) + (day.output_tokens ?? 0);
  const weeks = Array.from({ length: Math.ceil(activity.length / 7) }, (_, index) => {
    const days = activity.slice(index * 7, index * 7 + 7);
    return { start: days[0].day, count: days.reduce((sum, day) => sum + amount(day), 0) };
  });
  const maxDaily = Math.max(1, ...activity.map(amount));
  const maxWeekly = Math.max(1, ...weeks.map(week => week.count));
  const date = new Intl.DateTimeFormat(locale, { timeZone: 'UTC', month: 'short', day: 'numeric' });
  const hasUsage = activity.some(day => day.input_tokens !== null || day.output_tokens !== null);
  const attention = inbox.filter(item => item.status === 'waiting' || item.status === 'running');
  return <section className="mx-auto grid w-full max-w-4xl gap-5 p-5 sm:p-8">
    <h1 className="text-2xl font-semibold">{t('v4.myOverview')}</h1>
    <dl aria-label={t('v4.overviewCounts')} className="grid grid-cols-2 gap-2 sm:grid-cols-3">
      <div className="rounded-lg border p-4"><dt className="text-xs text-muted-foreground">{t('v4.all')}</dt><dd className="text-2xl tabular-nums">{total}</dd></div>
      {statuses.map(status => <div key={status} className="rounded-lg border p-4">
        <dt className="text-xs text-muted-foreground">{statusLabel(status)}</dt><dd className="text-2xl tabular-nums">{conversations[status] ?? 0}</dd>
      </div>)}
    </dl>
    <section className="min-w-0 rounded-lg border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('v4.tokenActivity')} <span className="ml-2 text-xs font-normal text-muted-foreground">{t('v4.weeks')} · UTC</span></h2>
        <div className="flex flex-wrap gap-1">
          {(['daily', 'weekly', 'total'] as const).map(view => <Button key={view} size="sm"
            variant={view === period ? 'secondary' : 'ghost'} aria-pressed={view === period} onClick={() => setPeriod(view)}>{t(`v4.${view}`)}</Button>)}
        </div>
      </div>
      {!hasUsage ? <p className="mt-3 text-sm text-muted-foreground">{t('v4.noUsage')}</p>
        : period === 'total' ? <dl className="mt-3 flex flex-wrap gap-4 text-sm">
          <div><dt>{t('run.tokenInput')}</dt><dd className="font-semibold tabular-nums">{activity.some(day => day.input_tokens !== null)
            ? activity.reduce((sum, day) => sum + (day.input_tokens ?? 0), 0).toLocaleString(locale) : '—'}</dd></div>
          <div><dt>{t('run.tokenOutput')}</dt><dd className="font-semibold tabular-nums">{activity.some(day => day.output_tokens !== null)
            ? activity.reduce((sum, day) => sum + (day.output_tokens ?? 0), 0).toLocaleString(locale) : '—'}</dd></div>
        </dl> : period === 'weekly' ? <div className="mt-4 flex h-24 items-end gap-1" aria-label={t('v4.weekly')}>
          {weeks.map(week => <div key={week.start} role="img" aria-label={date.format(week.start * 1000) + ' · ' + week.count.toLocaleString(locale)}
            title={date.format(week.start * 1000) + ' · ' + week.count.toLocaleString(locale)}
            className="min-w-0 flex-1 rounded-t-sm bg-primary/65" style={{ height: Math.max(2, week.count / maxWeekly * 100) + '%' }} />)}
        </div> : <div className="mt-4 overflow-x-auto">
          <div className="grid min-w-[19rem] grid-flow-col grid-rows-7 gap-1" style={{ gridTemplateColumns: 'repeat(' + weeks.length + ', minmax(0, 1fr))' }}>
            {activity.map(day => {
              const measured = day.input_tokens !== null || day.output_tokens !== null;
              const caption = date.format(day.day * 1000) + ' · ' + (measured ? amount(day).toLocaleString(locale) : '—');
              return <span key={day.day} role="img" aria-label={caption} title={caption}
                className={cn('aspect-square rounded-xs', measured ? 'bg-primary' : 'bg-muted')}
                style={measured ? { opacity: 0.2 + 0.8 * amount(day) / maxDaily } : undefined} />;
            })}
          </div>
        </div>}
    </section>
    {attention.length > 0 && <section className="rounded-lg border p-4">
      <h2 className="mb-2 text-sm font-semibold">{t('v4.attention')}</h2>
      <ul className="divide-y">{attention.map(item => <li key={item.id}>
        <a className="flex items-center justify-between gap-2 py-2 text-sm hover:underline" href={workspaceHref('/explore/conversations/' + encodeURIComponent(item.id))}>
          <span>{item.title || t('nav.new')}</span><span className="text-xs text-muted-foreground">{statusLabel(item.status)}</span>
        </a>
      </li>)}</ul>
    </section>}
  </section>;
}

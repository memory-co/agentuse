import { useState, type ReactNode } from 'react';
import { ChartNoAxesColumnIncreasing, Plus, Radio } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { HelpLink } from '@/components/PageHelp';
import { UnreadDot } from '@/components/InboxIndicator';
import { LoadingScope } from '@/components/PaneLoading';
import { ErrorState, Loading } from '@/components/Shared';
import { NewConversation, statusLabel } from '@/pages/Conversations';
import { useExploreOverview } from '@/services/catalog';
import { useItemInbox, useReadItemInbox } from '@/services/items';
import { useInbox } from '@/services/conversations';
import { workspaceHref } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import { useLocale, useT } from '@/lib/i18n';
import type { Conversation, ConversationStatus } from '@/lib/types';

const statuses: ConversationStatus[] = ['idle', 'pending', 'running', 'waiting', 'resolved'];

export function Explore({ children, active, onCreated }: {
  children?: ReactNode; active?: string; onCreated: (id: string) => void;
}) {
  const t = useT();
  const [overview, setOverview] = useState(false);
  const inbox = useInbox();
  const entries = inbox.data ?? [];
  const itemInbox = useItemInbox();
  const readItem = useReadItemInbox();
  const showOverview = overview && !children;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden sm:flex-row">
    <WorkspaceSidebar className="p-3 pt-4">{close => <>
        <div className="mb-4 flex items-center gap-1">
          <Button render={<a href={workspaceHref('/explore')} />} nativeButton={false} variant={!overview && !children ? 'secondary' : 'ghost'} size="sm"
            className="h-auto min-h-7 shrink py-0.5 text-left whitespace-normal"
            onClick={() => { setOverview(false); close?.(); }}><Plus />{t('v4.start')}</Button>
          <HelpLink section="explorer" iconOnly onClick={close} />
          <Button render={<a href={workspaceHref('/explore')} />} nativeButton={false} variant={showOverview ? 'secondary' : 'ghost'} size="icon-sm"
            aria-label={t('v4.usage')} title={t('v4.usage')} aria-current={showOverview ? 'page' : undefined}
            onClick={() => { setOverview(true); close?.(); }}><ChartNoAxesColumnIncreasing /></Button>
        </div>
        <h2 className="mb-1 px-2 text-muted-foreground">{t('v4.inbox')}</h2>
        {(inbox.isPending || itemInbox.isPending) && <Loading />}
        {inbox.isError && <ErrorState error={inbox.error} />}
        <ul className="space-y-0.5">
          {entries.map(({ conversation, unread, unread_count, decision_count }) => <li key={conversation.id}>
            <a className={cn('flex min-h-9 items-center gap-2 rounded-md px-2 py-1.5 hover:bg-accent', active === conversation.id && 'bg-accent')}
              href={workspaceHref('/explore/conversations/' + encodeURIComponent(conversation.id))} onClick={() => close?.()} aria-current={active === conversation.id ? 'page' : undefined}>
              {conversation.channel_id && <Radio className="size-4 shrink-0 text-muted-foreground" aria-label={t('channels.group')} />}
              <span className="min-w-0 flex-1 truncate">{conversation.title || t('nav.new')}</span>
              {decision_count > 0 && <span className="shrink-0 rounded-md bg-amber-500/10 px-1.5 py-0.5 text-xs font-medium text-amber-800 dark:text-amber-300">{t('decision.pending')} · {decision_count}</span>}
              {unread && <UnreadDot label={`${t('conversation.unread')} · ${unread_count}`} />}
              {!unread && conversation.status !== 'idle' && conversation.status !== 'resolved' && <span title={statusLabel(conversation.status)} className="size-1.5 shrink-0 rounded-full bg-muted-foreground" />}
            </a>
          </li>)}
        </ul>
        {itemInbox.isError && <ErrorState error={itemInbox.error} />}
        {readItem.isError && <ErrorState error={readItem.error} />}
        {!!itemInbox.data?.length && <section className="mt-4">
          <h2 className="mb-1 px-2 text-muted-foreground">{t('item.followedActivity')}</h2>
          <ul className="space-y-0.5">
            {itemInbox.data.map(item => <li key={item.item_id + ":" + item.kind}>
              <a className="flex min-h-9 items-center gap-2 rounded-md px-2 py-1.5 hover:bg-accent"
                href={workspaceHref(item.conversation_id ? '/explore/conversations/' + encodeURIComponent(item.conversation_id) : '/items/' + item.item_id)}
                onClick={() => { if (item.unread) readItem.mutate({ id: item.item_id, seq: item.activity_seq, kind: item.kind }); close?.(); }}>
                <div className="min-w-0 flex-1">
                  <div className="truncate">{item.title}</div>
                  <div className="text-muted-foreground">{t(item.kind === 'updates' ? 'item.updateActivity' : 'item.conversationActivity')}</div>
                </div>
                {item.unread && <span title={t('conversation.unread')} className="size-2 shrink-0 rounded-full bg-primary">
                  <span className="sr-only">{t('conversation.unread')}</span>
                </span>}
              </a>
            </li>)}
          </ul>
        </section>}
    </>}</WorkspaceSidebar>
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <LoadingScope>
        {children ?? <>
          <header className="workspace-pane-header flex-nowrap"><span className="font-semibold">{t('nav.explore')}</span></header>
          {showOverview ? <Overview conversations={entries.map(entry => entry.conversation)} />
            : <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-auto"><NewConversation onCreated={onCreated} /></div>}
        </>}
      </LoadingScope>
    </div>
  </div>;
}

function Overview({ conversations: inbox }: { conversations: Conversation[] }) {
  const t = useT();
  const locale = useLocale();
  const overview = useExploreOverview(true);
  const [period, setPeriod] = useState<'daily' | 'weekly' | 'total'>('daily');
  if (overview.isPending) return <Loading variant="detail" />;
  if (overview.isError) return <div className="p-5"><ErrorState error={overview.error} /></div>;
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
  return <div className="min-h-0 flex-1 overflow-auto"><section className="mx-auto grid w-full max-w-4xl gap-5 p-5 sm:p-8">
    <h1>{t('v4.myOverview')}</h1>
    <dl aria-label={t('v4.overviewCounts')} className="grid grid-cols-2 gap-2 sm:grid-cols-3">
      <div className="rounded-lg border p-4"><dt className="text-muted-foreground">{t('v4.all')}</dt><dd className="tabular-nums">{total}</dd></div>
      {statuses.map(status => <div key={status} className="rounded-lg border p-4">
        <dt className="text-muted-foreground">{statusLabel(status)}</dt><dd className="tabular-nums">{conversations[status] ?? 0}</dd>
      </div>)}
    </dl>
    <section className="min-w-0 rounded-lg border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2>{t('v4.tokenActivity')} <span className="ml-2 font-normal text-muted-foreground">{t('v4.weeks')} · UTC</span></h2>
        <div className="flex flex-wrap gap-1">
          {(['daily', 'weekly', 'total'] as const).map(view => <Button key={view} size="sm"
            variant={view === period ? 'secondary' : 'ghost'} aria-pressed={view === period} onClick={() => setPeriod(view)}>{t(`v4.${view}`)}</Button>)}
        </div>
      </div>
      {!hasUsage ? <p className="mt-3 text-muted-foreground">{t('v4.noUsage')}</p>
        : period === 'total' ? <dl className="mt-3 flex flex-wrap gap-4">
          <div><dt>{t('run.tokenInput')}</dt><dd className="tabular-nums">{activity.some(day => day.input_tokens !== null)
            ? activity.reduce((sum, day) => sum + (day.input_tokens ?? 0), 0).toLocaleString(locale) : '—'}</dd></div>
          <div><dt>{t('run.tokenOutput')}</dt><dd className="tabular-nums">{activity.some(day => day.output_tokens !== null)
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
      <h2 className="mb-2">{t('v4.attention')}</h2>
      <ul className="divide-y">{attention.map(item => <li key={item.id}>
        <a className="flex items-center justify-between gap-2 rounded-md py-2 hover:bg-muted" href={workspaceHref('/explore/conversations/' + encodeURIComponent(item.id))}>
          <span>{item.title || t('nav.new')}</span><span className="text-muted-foreground">{statusLabel(item.status)}</span>
        </a>
      </li>)}</ul>
    </section>}
  </section></div>;
}

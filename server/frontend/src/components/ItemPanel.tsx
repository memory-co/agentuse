import { canUseInNamespace, canUse } from '@/services/permissions';
import { itemHref, workspaceHref } from '@/lib/workspace';
import { useRef, useState, type ReactNode } from 'react';
import { AgentAvatar } from '@/components/AgentAvatar';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { ChevronDown, GitBranch, History, MessageSquare, Users } from 'lucide-react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { MarkdownEditor } from '@/components/MarkdownEditor';
import { ErrorState, Loading } from '@/components/Shared';
import { MentionComposer } from '@/components/MentionComposer';
import { useAgents } from '@/services/agents';
import { useCurrentUser } from '@/services/session';
import { ItemTags } from '@/components/ItemTags';
import { ItemFollowers } from '@/components/ItemFollowers';
import { Markdown } from '@/components/Markdown';
import { ItemLabel, ItemLinks } from '@/pages/Items';
import { itemStatuses, useCreateItemComment, useEditItemBody, useItemRelations, useChangeItemRelation, useItemUpdates, useItemUpdate, useItemVersion, useItemVersions, useItemFollowers, type Item, type ItemDetail, type ItemUpdate } from '@/services/items';
import { cn, fmtTime } from '@/lib/utils';
import { useT } from '@/lib/i18n';

function UpdateItem({ item, itemId, conversation }: { item: ItemUpdate; itemId: number; conversation?: string }) {
  const t = useT();
  return <article className="grid min-w-0 gap-2 rounded-lg border bg-card px-4 py-3">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground">
      <span>{item.published_by}</span>
      <time>{fmtTime(item.published_at)}</time>
      {item.updated_at !== item.published_at && <span>{t('item.updatedAt')} {fmtTime(item.updated_at)}</span>}
      <a href={itemHref({ id: itemId, update: item.update_id })} className="ml-auto ui-link">{t('item.updateLink')}</a>
    </div>
    <Markdown density="compact">{item.summary}</Markdown>
    <ul className="grid gap-1">{item.sources.map(source => <li key={source.message_id}>
      <a className="block truncate ui-link" href={conversation ? workspaceHref(`/explore/conversations/${encodeURIComponent(conversation)}?message=${encodeURIComponent(source.message_id)}`) : undefined}>
        {source.author_name ? `${source.author_name} · ` : ''}{source.preview || t('item.sourceMessage')}
      </a>
    </li>)}</ul>
  </article>;
}

export type ItemConversationView = 'item' | 'conversation';

export function ItemViewSwitch({ view, onChange }: {
  view: ItemConversationView; onChange: (view: ItemConversationView) => void;
}) {
  const t = useT();
  const labels = { item: t('item.detailsView'), conversation: t('item.conversationView') };
  return <div role="group" aria-label={t('item.views')} className="inline-flex shrink-0 gap-0.5 rounded-lg bg-muted p-1">
    {(['item', 'conversation'] as const).map(item => <button key={item} type="button" aria-pressed={item === view} onClick={() => onChange(item)} title={labels[item]}
      className={cn('max-w-24 truncate rounded-md px-3 py-1.5 leading-5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring sm:max-w-40',
        item === view ? 'bg-card text-foreground shadow-xs ring-1 ring-border' : 'text-muted-foreground hover:text-foreground')}>
      {labels[item]}
    </button>)}
  </div>;
}

type ItemPropertiesProps = {
  item: Item;
  canManageTags: boolean;
  mode: string;
  onSetClosed?: (closed: boolean) => void;
  statusPending?: boolean;
  canClose?: boolean;
  executionStatus?: ReactNode;
};

function ItemBodyVersions({ item }: { item: Item }) {
  const t = useT();
  const [picked, setPicked] = useState<number>();
  const version = picked ?? item.version;
  const versions = useItemVersions(item.item_id);
  const body = useItemVersion(item.item_id, version);
  const selected = body.data;
  // The properties pane already loads these people. Opening history only needs the cached names.
  const people = useItemFollowers(item.item_id, false).data;
  const author = selected?.author_agent_id ? `@${selected.author_agent_id}`
    : (people && [people.creator, ...people.followers, ...people.candidates].find(person => person.user_id === selected?.author_user_id)?.name)
      || selected?.author_user_id;
  return <>
    <PopoverTitle className="flex items-center gap-2 font-semibold"><History className="size-4" />{t('item.versions')}</PopoverTitle>
    {versions.isPending ? <Loading /> : versions.isError ? <ErrorState error={versions.error} /> :
      <div className="flex max-h-32 shrink-0 flex-wrap gap-1.5 overflow-auto">
        {versions.data.pages.flatMap(page => page.items).map(v => <Button key={v.version} type="button" size="sm"
          aria-pressed={v.version === version} variant={v.version === version ? 'default' : 'outline'} onClick={() => setPicked(v.version)}>v{v.version}</Button>)}
        {versions.hasNextPage && <Button type="button" variant="ghost" size="sm" disabled={versions.isFetchingNextPage}
          onClick={() => void versions.fetchNextPage()}>{t('item.more')}</Button>}
      </div>}
    {body.isPending ? <Loading /> : body.isError ? <ErrorState error={body.error} /> : selected &&
      <div className="grid min-h-0 min-w-0 gap-2 overflow-auto border-t pt-2" key={selected.version}>
        <p className="break-words text-muted-foreground">{[`v${selected.version}`, author, fmtTime(selected.created_at)].filter(Boolean).join(' · ')}</p>
        {selected.body ? <Markdown>{selected.body}</Markdown> : <p className="text-muted-foreground">{t('item.bodyPlaceholder')}</p>}
      </div>}
  </>;
}

function ItemProperties({ item, canManageTags, mode, onSetClosed, statusPending, canClose = true, executionStatus }: ItemPropertiesProps) {
  const t = useT();
  const statuses = itemStatuses.map(value => ({ value, label: t(`item.${value}`) }));
  return <>
    <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] items-baseline gap-x-3 gap-y-3.5 leading-5 [&>dd]:min-w-0 [&>dd]:wrap-break-word [&>dt]:text-muted-foreground">
      <dt>{t('item.number')}</dt>
      <dd className="tabular-nums">#{item.item_id}</dd>
      <dt>{t('item.status')}</dt>
      <dd>
        {onSetClosed ? <Select value={item.status} items={statuses} disabled={statusPending} onValueChange={value => {
          if (value && value !== item.status) onSetClosed(value === 'closed');
        }}>
          <SelectTrigger size="sm" className="w-full bg-background" aria-label={t('item.status')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent align="end" alignItemWithTrigger={false} className="min-w-24 p-1">
            {statuses.map(({ value, label }) => <SelectItem key={value} value={value} disabled={!canClose && value === 'closed'}>{label}</SelectItem>)}
          </SelectContent>
        </Select> : <ItemLabel item={item} />}
      </dd>
      {executionStatus && <><dt>{t('item.execution')}</dt><dd>{executionStatus}</dd></>}
      <dt>{t('nest.mode')}</dt>
      <dd>{mode}</dd>
      <dt>{t('item.bodyVersion')}</dt>
      <dd>
        <Popover>
          <PopoverTrigger render={<Button type="button" size="sm" variant="outline" className="w-full justify-between bg-background tabular-nums" />}
            aria-label={`${t('item.versions')} · v${item.version}`}>
            v{item.version}<ChevronDown className="text-muted-foreground" />
          </PopoverTrigger>
          <PopoverContent align="end" className="max-h-[min(70dvh,var(--available-height))] w-[min(28rem,calc(100vw-2rem))] overflow-auto p-3">
            <ItemBodyVersions key={item.item_id} item={item} />
          </PopoverContent>
        </Popover>
      </dd>
      <dt>{t('item.createdAt')}</dt>
      <dd><time dateTime={new Date(item.created_at * 1000).toISOString()}>{fmtTime(item.created_at)}</time></dd>
      <dt>{t('item.updatedAt')}</dt>
      <dd><time dateTime={new Date(item.updated_at * 1000).toISOString()}>{fmtTime(item.updated_at)}</time></dd>
    </dl>
    <ItemTags key={item.item_id} itemID={item.item_id} tags={item.tags} canManage={canManageTags} />
    <section className="mt-5 grid min-w-0 gap-3 border-t pt-4" aria-label={t('item.followers')}>
      <h3 className="flex items-center gap-2"><Users className="size-4 text-muted-foreground" />{t('item.followers')}</h3>
      <ItemFollowers key={item.item_id} id={item.item_id} />
    </section>
  </>;
}

export function ItemPropertiesPane(props: ItemPropertiesProps) {
  const t = useT();
  return <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-5">
    <h2 className="mb-5">{t('item.properties')}</h2>
    <ItemProperties {...props} />
  </div>;
}

export function ItemPanel({ detail, selectedUpdate, children, readOnly = false }: { detail: ItemDetail; selectedUpdate?: string; children?: ReactNode; readOnly?: boolean }) {
  const t = useT();
  const { item, body } = detail;
  const id = item.item_id;
  const creator = useItemFollowers(id).data?.creator;
  const [editing, setEditing] = useState<{ body: string; base: number } | null>(null);
  const edit = useEditItemBody(id);
  return <div className="grid min-w-0 gap-8">
    <section className="grid min-w-0 gap-4">
      <header className="flex flex-wrap items-start gap-x-4 gap-y-1">
        <h1 className="min-w-0 flex-1 basis-64 leading-tight [overflow-wrap:anywhere]">{item.title || `#${id}`}</h1>
        <div className="flex shrink-0 items-center gap-1 text-muted-foreground">
          {!readOnly && !editing && <Button size="sm" variant="ghost" onClick={() => { edit.reset(); setEditing({ body: body.body, base: body.version }); }}>{t('item.editBody')}</Button>}
        </div>
      </header>
      <div className="flex min-w-0 flex-wrap gap-x-2 text-muted-foreground">
        <span>{t('item.creator')}</span><span className="break-all text-foreground">{creator?.name || item.created_by}</span>
      </div>
      {children}
      {!readOnly && editing ? <form className="grid gap-2" onSubmit={event => {
        event.preventDefault();
        edit.mutate({ body: editing.body, base_version: editing.base }, { onSuccess: () => setEditing(null) });
      }}>
        <MarkdownEditor label={t('item.body')} placeholder={t('item.bodyPlaceholder')} value={editing.body}
          disabled={edit.isPending} onChange={body => setEditing({ ...editing, body })} />
        {edit.isError && <ErrorState error={edit.error} />}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" type="button" onClick={() => setEditing(null)}>{t('common.cancel')}</Button>
          <Button type="submit" disabled={edit.isPending}>{t('item.saveBody')}</Button>
        </div>
      </form> : body.body ? <Markdown>{body.body}</Markdown> : <p className="text-muted-foreground">{t('item.bodyPlaceholder')}</p>}
    </section>
    <Tabs key={selectedUpdate ?? 'all'} defaultValue="updates" className="min-w-0">
      <TabsList variant="line" activateOnFocus className="w-full justify-start gap-3 border-b px-0">
        <TabsTrigger value="updates" className="flex-none px-2 after:bg-primary data-active:text-primary">
          <MessageSquare className="size-4" />{t('item.updates')}
        </TabsTrigger>
        <TabsTrigger value="related" className="flex-none px-2 after:bg-primary data-active:text-primary">
          <GitBranch className="size-4" />{t('item.related')}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="updates">
        <ItemActivity key={item.item_id} item={item} selectedUpdate={selectedUpdate} />
      </TabsContent>
      <TabsContent value="related">
        <RelatedItems item={item} readOnly={readOnly} />
      </TabsContent>
    </Tabs>
  </div>;
}

function RelatedItems({ item, readOnly }: { item: Item; readOnly: boolean }) {
  const t = useT();
  const related = useItemRelations(item.item_id);
  const change = useChangeItemRelation(item.item_id);
  const [value, setValue] = useState('');
  const valid = /^[1-9]\d{7}$/.test(value.trim()) && Number(value) !== item.item_id;
  return <div className="grid min-w-0 gap-3">
    {!readOnly && <form className="flex flex-wrap items-center gap-2" onSubmit={event => {
      event.preventDefault();
      if (valid && !change.isPending) change.mutate({ relatedID: Number(value), link: true }, { onSuccess: () => setValue('') });
    }}>
      <Input className="w-40" aria-label={t('item.number')} placeholder={t('item.number')} inputMode="numeric"
        value={value} onChange={event => setValue(event.target.value)} maxLength={8} />
      <Button size="sm" variant="outline" type="submit" disabled={!valid || change.isPending}>{t('item.addRelation')}</Button>
    </form>}
    {change.isError && <ErrorState error={change.error} />}
    {related.isPending ? <Loading /> : related.isError ? <ErrorState error={related.error} /> : related.data.length
      ? <ItemLinks items={related.data} disabled={change.isPending} onUnlink={readOnly ? undefined : relatedID => change.mutate({ relatedID, link: false })} />
      : <p className="text-muted-foreground">{t('item.noRelations')}</p>}
  </div>;
}

function ItemActivity({ item, selectedUpdate }: { item: Item; selectedUpdate?: string }) {
  const t = useT();
  const user = useCurrentUser().data;
  const allowAgents = !!item.conversation_id && item.status !== 'closed';
  const agents = useAgents().data ?? [];
  const avatars = new Map(agents.map(agent => [agent.id, agent.avatar]));
  const choices = agents.filter(agent => canUseInNamespace(agent) || (canUse(agent) && user?.id === item.created_by));
  const create = useCreateItemComment(item.item_id);
  const draft = useRef<{ id: string; payload: string }>();
  const updates = useItemUpdates(item.item_id, !selectedUpdate);
  const update = useItemUpdate(item.item_id, selectedUpdate);
  const timeline = selectedUpdate ? update.data ? [update.data] : [] : updates.data?.pages.flatMap(p => p.items).reverse() ?? [];
  const timelineQuery = selectedUpdate ? update : updates;
  return <div className="grid min-w-0 gap-3">
    {selectedUpdate && <a className="justify-self-end ui-link" href={itemHref({ id: item.item_id })}>{t('item.allUpdates')}</a>}
    {!selectedUpdate && updates.hasNextPage && <Button variant="outline" size="sm" className="justify-self-center" disabled={updates.isFetchingNextPage} onClick={() => void updates.fetchNextPage()}>{t('item.earlierActivity')}</Button>}
    {timelineQuery.isPending ? <Loading /> : timelineQuery.isError ? <ErrorState error={timelineQuery.error} /> : timeline.length
      ? timeline.map(entry => entry.kind === 'comment'
        ? <CommentItem key={entry.update_id} item={entry} avatars={avatars} conversation={item.conversation_id} />
        : <UpdateItem key={entry.update_id} item={entry} itemId={item.item_id} conversation={item.conversation_id} />)
      : <p className="text-muted-foreground">{t('item.noUpdates')}</p>}
    {create.isError && <ErrorState error={create.error} />}
    <MentionComposer comment agents={choices} allowAgents={allowAgents} placeholder={t(allowAgents ? 'item.mentionPlaceholder' : 'item.commentPlaceholder')}
      busy={create.isPending} onSend={async (body, targets) => {
        const payload = JSON.stringify([body, targets]);
        if (draft.current?.payload !== payload) draft.current = { payload, id: commentID() };
        await create.mutateAsync({ id: draft.current.id, body, to_agent_ids: targets });
        draft.current = undefined;
      }}>
      {!item.conversation_id && <span className="px-2 text-muted-foreground">{t('item.bindToMention')}</span>}
    </MentionComposer>
  </div>;
}

function commentID() {
  if (crypto.randomUUID) return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

function CommentItem({ item, conversation, avatars }: { item: ItemUpdate; conversation?: string; avatars: Map<string, string | undefined> }) {
  const t = useT();
  const replies = item.replies ?? [];
  const conversationLink = (message: string) => workspaceHref(`/explore/conversations/${encodeURIComponent(conversation ?? '')}?message=${encodeURIComponent(message)}`);
  return <article className="min-w-0 rounded-xl border bg-card" aria-label={t('item.comment')}>
    <div className="grid min-w-0 gap-2 px-4 py-3">
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-muted-foreground">
        <span className="font-semibold text-foreground">{item.author_name || item.published_by}</span>
        <time>{fmtTime(item.published_at)}</time>
        {conversation && item.conversation_message_id && <a className="ml-auto ui-link" href={conversationLink(item.conversation_message_id)}>{t('item.viewConversationMessage')}</a>}
      </div>
      <Markdown density="compact">{item.summary}</Markdown>
    </div>
    {replies.map(reply => <div key={reply.agent_id} className="grid min-w-0 gap-2 border-t px-4 py-3">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-muted-foreground">
        <AgentAvatar avatar={avatars.get(reply.agent_id)} /><span className="font-semibold text-foreground">{reply.agent_name || reply.agent_id}</span>
        {reply.status !== 'completed' && <span>{t(`item.commentRun.${reply.status}`)}</span>}
        {reply.created_at && <time>{fmtTime(reply.created_at)}</time>}
        {conversation && reply.message_id && <a className="ml-auto ui-link" href={conversationLink(reply.message_id)}>{t('item.viewConversationMessage')}</a>}
      </div>
      {(reply.body || reply.error) && <Markdown density="compact">{reply.body || reply.error || ''}</Markdown>}
    </div>)}
  </article>;
}

export function CompactItemProperties(props: ItemPropertiesProps) {
  const t = useT();
  return <details className="group rounded-lg border bg-panel lg:hidden">
    <summary className="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-3 py-2.5 [&::-webkit-details-marker]:hidden">
      {t('item.properties')}
      <span className="ml-auto group-open:invisible"><ItemLabel item={props.item} /></span>
      <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" />
    </summary>
    <div className="border-t px-3 py-4"><ItemProperties {...props} /></div>
  </details>;
}

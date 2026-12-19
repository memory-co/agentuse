import { itemHref, navigate } from '@/lib/workspace';
import { useState, type FormEvent } from 'react';
import { Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { ItemTagChips } from '@/components/ItemTags';
import { SavedViewPage, useListView } from '@/components/SavedViewPage';
import { useFilterPeople } from '@/services/users';
import { CompactItemProperties, ItemPanel, ItemPropertiesPane, ItemViewSwitch, type ItemConversationView } from '@/components/ItemPanel';
import { ItemBinding } from '@/components/ItemBinding';
import { ConversationView, STATUS_TONE, statusLabel } from '@/pages/Conversations';
import { itemStatuses, useCreateItem, useDeleteItem, useItem, useItems, useItemTags, useItemState, type Item } from '@/services/items';
import { fmtTime, cn } from '@/lib/utils';
import { useT } from '@/lib/i18n';
import type { User } from '@/lib/types';

export function ItemLabel({ item }: { item: Item }) {
  const t = useT();
  return <StatusBadge tone={item.status === 'closed' ? 'muted' : 'ok'}>{t(`item.${item.status}`)}</StatusBadge>;
}

export function ItemLinks({ items, onUnlink, disabled }: {
  items: Item[]; onUnlink?: (id: number) => void; disabled: boolean;
}) {
  const t = useT();
  return <ul className="divide-y divide-border overflow-hidden rounded-xl bg-card ring-1 ring-border">
    {items.map(item => <li key={item.item_id} className="flex items-center gap-1 pr-2">
      <a href={itemHref({ id: item.item_id })} className="flex min-h-12 flex-wrap items-center gap-2 px-3.5 py-2.5 transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
        <span className="shrink-0 tabular-nums text-muted-foreground">#{item.item_id}</span>
        <span className="min-w-0 flex-1 break-words">{item.title || `#${item.item_id}`}</span>
        <ItemLabel item={item} />
      </a>
      {onUnlink && <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onUnlink(item.item_id)}>{t('item.removeRelation')}</Button>}
    </li>)}
  </ul>;
}

function CreateItemForm({ onClose }: { onClose: () => void }) {
  const t = useT();
  const create = useCreateItem();
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate({ title, body }, { onSuccess: ({ item }) => {
      onClose();
      navigate(itemHref({ id: item.item_id }));
    } });
  }
  return <form onSubmit={submit} className="grid gap-3 rounded-lg border p-4">
    <label className="grid gap-2"><span>{t('item.title')}</span>
      <Input value={title} onChange={e => setTitle(e.target.value)} required autoFocus />
    </label>
    <label className="grid gap-2"><span>{t('item.body')}</span>
      <Textarea rows={5} value={body} onChange={e => setBody(e.target.value)} placeholder={t('item.bodyPlaceholder')} />
    </label>
    {create.isError && <ErrorState error={create.error} />}
    <div className="flex justify-end gap-2">
      <Button type="button" variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
      <Button type="submit" disabled={create.isPending || !title.trim()}>{t('item.create')}</Button>
    </div>
  </form>;
}

export function Items({ me, id, viewKey, initialView, update }: {
  me: User; id?: number; viewKey: string; initialView: ItemConversationView; update?: string;
}) {
  const t = useT();
  const [selection, setSelection] = useState({ id, initialView, view: initialView });
  const detailView = selection.id === id && selection.initialView === initialView ? selection.view : initialView;
  if (selection.id !== id || selection.initialView !== initialView) setSelection({ id, initialView, view: initialView });
  const [adding, setAdding] = useState(false);
  const state = useListView('item', viewKey);
  const { layout, filters, unresolved } = state;
  const people = useFilterPeople(me);
  const tags = useItemTags();
  const list = useItems(filters, !unresolved, { category: state.category });
  const detail = useItem(unresolved ? 0 : id ?? 0);
  const canManage = me.role === 'admin' || me.id === detail.data?.item.created_by;
  const rows = list.data?.pages.flatMap(page => page.items) ?? [];
  const exit = () => navigate(itemHref({ viewKey }));
  const execution = (item: Item) => item.execution
    ? <StatusBadge tone={STATUS_TONE[item.execution]}>{statusLabel(item.execution)}</StatusBadge>
    : <span className="text-muted-foreground">—</span>;
  const row = (item: Item) => <a key={item.item_id} href={itemHref({ id: item.item_id })}
    aria-current={id === item.item_id ? 'page' : undefined}
    className={cn('grid min-h-16 gap-1 border-b px-4 py-2.5 hover:bg-accent/60', id === item.item_id && 'bg-accent')}>
    <span className="min-w-0 break-words">{item.title || '#' + item.item_id}</span>
    <span className="flex flex-wrap items-center gap-2 text-muted-foreground">
      <span>#{item.item_id}</span><ItemLabel item={item} />
      {item.execution && execution(item)}
      <time>{fmtTime(item.created_at)}</time>
      <ItemTagChips tags={item.tags} />
    </span>
  </a>;
  return <SavedViewPage state={state} userID={me.id}
    fields={[
      { value: 'created_by', label: t('item.creator'), choices: people.names },
      { value: 'follower', label: t('item.followers'), choices: people.names },
      { value: 'status', label: t('item.status'), choices: new Map(itemStatuses.map(value => [value, t(`item.${value}`)])) },
      { value: 'tag', label: t('item.tag'), choices: new Map(tags.data?.map(tag => [tag.id, tag.name])) },
    ]}
    actions={<Button size="sm" aria-expanded={adding} onClick={() => setAdding(value => !value)}><Plus />{t('item.create')}</Button>}
    results={!list.isPending && !list.isError && <span className="tabular-nums">{t('v4.results', { count: rows.length })}{list.hasNextPage ? '+' : ''}</span>}
    resource={detail.data && { id: String(id), category: detail.data.item.category, editable: canManage }}
    detailLabel={detail.data?.item.title || (id ? '#' + id : undefined)} onClose={exit}
    detailNavigation={<ItemViewSwitch view={detailView} onChange={view => setSelection({ id, initialView, view })} />}
    detail={id ? detail.isPending ? <Loading variant="detail" /> : detail.isError ? <ErrorState error={detail.error} />
        : detail.data.item.conversation_id ? <ConversationView id={detail.data.item.conversation_id} key={detail.data.item.conversation_id}
          itemDetail={detail.data} view={detailView} selectedUpdate={update} onDeleted={exit} />
        : detailView === 'conversation' ? canManage ? <ItemBinding key={id} itemId={id} />
          : <p className="p-4 text-muted-foreground">{t('item.noConversationAccess')}</p>
        : <UnboundItem key={id} detail={detail.data} update={update} onDeleted={exit} canManage={canManage} /> : undefined}>
    {people.error && <ErrorState error={people.error} />}
    {tags.isError && <ErrorState error={tags.error} />}
    {adding && <div className="p-3"><CreateItemForm onClose={() => setAdding(false)} /></div>}
    {list.isPending ? <Loading variant="list" /> : list.isError ? <ErrorState error={list.error} /> : rows.length === 0
      ? <p className="p-4 text-muted-foreground">{t('item.empty')}</p>
      : layout === 'list' ? id ? rows.map(row) : <Table className="workspace-table">
        <TableHeader><TableRow>
          <TableHead>{t('item.title')}</TableHead><TableHead>{t('item.status')}</TableHead>
          <TableHead className="hidden md:table-cell">{t('item.execution')}</TableHead>
          <TableHead className="hidden md:table-cell">{t('users.createdAt')}</TableHead>
        </TableRow></TableHeader>
        <TableBody>{rows.map(item => <TableRow key={item.item_id} className="cursor-pointer"
          onClick={event => { if (!(event.target as HTMLElement).closest('a')) navigate(itemHref({ id: item.item_id })); }}>
          <TableCell className="whitespace-normal"><a href={itemHref({ id: item.item_id })} className="flex min-h-7 flex-wrap items-center gap-x-2 gap-y-1 focus-visible:outline-ring">
            <span className="font-normal tabular-nums text-muted-foreground">#{item.item_id}</span>
            <span className="break-words">{item.title || '#' + item.item_id}</span>
            <ItemTagChips tags={item.tags} />
          </a></TableCell>
          <TableCell><ItemLabel item={item} /></TableCell>
          <TableCell className="hidden md:table-cell">{execution(item)}</TableCell>
          <TableCell className="hidden tabular-nums text-muted-foreground md:table-cell">{fmtTime(item.created_at)}</TableCell>
        </TableRow>)}</TableBody>
      </Table>
      : <div className={cn('grid gap-3 p-3', !id && 'md:grid-cols-2')}>{itemStatuses.map(column =>
        <section key={column} className="overflow-hidden rounded-lg border"><h2 className="border-b bg-muted p-2">{t(`item.${column}`)}</h2>
          {rows.filter(item => item.status === column).map(row)}
        </section>)}</div>}
    {list.hasNextPage && <Button variant="outline" className="m-3 justify-self-center" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>{t('item.more')}</Button>}
  </SavedViewPage>;
}

function UnboundItem({ detail, update, onDeleted, canManage }: { detail: NonNullable<ReturnType<typeof useItem>['data']>; update?: string; onDeleted: () => void; canManage: boolean }) {
  const t = useT();
  const state = useItemState(detail.item.item_id);
  const remove = useDeleteItem(detail.item.item_id);
  const properties = {
    item: detail.item,
    canManageTags: canManage,
    mode: '—',
    onSetClosed: canManage ? state.mutate : undefined,
    statusPending: state.isPending,
  };
  return <div className="flex min-h-0 flex-1 overflow-hidden">
    <div className="min-h-0 min-w-0 flex-1 overflow-auto p-4 sm:p-6">
      {canManage && <div className="mb-4 flex flex-wrap items-center gap-2">
        <Confirm title={t('v4.deleteItem')} description={t('v4.deleteItemText')} action={t('common.delete')}
          onConfirm={() => remove.mutate(undefined, { onSuccess: onDeleted })}><Button size="sm" variant="ghost">{t('common.delete')}</Button></Confirm>
        <span className="text-muted-foreground">{t('v4.unbound')}</span>
      </div>}
      {(state.isError || remove.isError) && <ErrorState error={state.error ?? remove.error} />}
      <ItemPanel detail={detail} selectedUpdate={update} readOnly={!canManage}>
        <CompactItemProperties {...properties} />
      </ItemPanel>
    </div>
    <aside className="hidden min-h-0 w-64 shrink-0 flex-col border-l bg-panel/70 lg:flex xl:w-72 2xl:w-80" aria-label={t('item.properties')}>
      <ItemPropertiesPane {...properties} />
    </aside>
  </div>;
}

import { issueHref, navigate } from '@/lib/workspace';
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
import { CompactIssueProperties, IssuePanel, IssuePropertiesPane, IssueViewSwitch, type IssueConversationView } from '@/components/IssuePanel';
import { IssueBinding } from '@/components/IssueBinding';
import { ConversationView, STATUS_TONE, statusLabel } from '@/pages/Conversations';
import { useCreateIssue, useDeleteIssue, useIssue, useIssues, useItemTags, useIssueState, type Issue } from '@/services/issues';
import { fmtTime, cn } from '@/lib/utils';
import { useT } from '@/lib/i18n';
import type { User } from '@/lib/types';

export function IssueLabel({ issue }: { issue: Issue }) {
  const t = useT();
  return <StatusBadge tone={issue.status === 'closed' ? 'muted' : 'ok'}>{t(issue.status === 'closed' ? 'issue.closed' : 'issue.open')}</StatusBadge>;
}

export function IssueLinks({ issues, onUnlink, disabled }: {
  issues: Issue[]; onUnlink?: (id: number) => void; disabled: boolean;
}) {
  const t = useT();
  return <ul className="divide-y divide-border overflow-hidden rounded-xl bg-card ring-1 ring-border">
    {issues.map(issue => <li key={issue.issue_id} className="flex items-center gap-1 pr-2">
      <a href={issueHref({ id: issue.issue_id })} className="flex min-h-12 flex-wrap items-center gap-2 px-3.5 py-2.5 transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
        <span className="shrink-0 text-xs tabular-nums text-muted-foreground">#{issue.issue_id}</span>
        <span className="min-w-0 flex-1 break-words text-sm font-medium">{issue.title || `#${issue.issue_id}`}</span>
        <IssueLabel issue={issue} />
      </a>
      {onUnlink && <Button variant="ghost" size="sm" disabled={disabled} onClick={() => onUnlink(issue.issue_id)}>{t('issue.removeRelation')}</Button>}
    </li>)}
  </ul>;
}

function CreateIssueForm({ onClose }: { onClose: () => void }) {
  const t = useT();
  const create = useCreateIssue();
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate({ title, body }, { onSuccess: ({ issue }) => {
      onClose();
      navigate(issueHref({ id: issue.issue_id }));
    } });
  }
  return <form onSubmit={submit} className="grid gap-3 rounded-lg border p-4">
    <label className="grid gap-2"><span className="text-sm font-medium">{t('issue.title')}</span>
      <Input value={title} onChange={e => setTitle(e.target.value)} required autoFocus />
    </label>
    <label className="grid gap-2"><span className="text-sm font-medium">{t('issue.body')}</span>
      <Textarea rows={5} value={body} onChange={e => setBody(e.target.value)} placeholder={t('issue.bodyPlaceholder')} />
    </label>
    {create.isError && <ErrorState error={create.error} />}
    <div className="flex justify-end gap-2">
      <Button type="button" variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
      <Button type="submit" disabled={create.isPending || !title.trim()}>{t('issue.create')}</Button>
    </div>
  </form>;
}

export function Issues({ me, id, viewKey, initialView, update }: {
  me: User; id?: number; viewKey: string; initialView: IssueConversationView; update?: string;
}) {
  const t = useT();
  const [selection, setSelection] = useState({ id, initialView, view: initialView });
  const detailView = selection.id === id && selection.initialView === initialView ? selection.view : initialView;
  if (selection.id !== id || selection.initialView !== initialView) setSelection({ id, initialView, view: initialView });
  const [adding, setAdding] = useState(false);
  const state = useListView('issue', viewKey);
  const { layout, filters, unresolved } = state;
  const people = useFilterPeople(me);
  const tags = useItemTags();
  const list = useIssues(filters, !unresolved);
  const detail = useIssue(unresolved ? 0 : id ?? 0);
  const canManage = me.role === 'admin' || me.id === detail.data?.issue.created_by;
  const rows = list.data?.pages.flatMap(page => page.items) ?? [];
  const exit = () => navigate(issueHref({ viewKey }));
  const execution = (issue: Issue) => issue.execution
    ? <StatusBadge tone={STATUS_TONE[issue.execution]}>{statusLabel(issue.execution)}</StatusBadge>
    : <span className="text-muted-foreground">—</span>;
  const row = (issue: Issue) => <a key={issue.issue_id} href={issueHref({ id: issue.issue_id })}
    aria-current={id === issue.issue_id ? 'page' : undefined}
    className={cn('grid min-h-16 gap-1 border-b px-4 py-2.5 text-sm hover:bg-accent/60', id === issue.issue_id && 'bg-accent')}>
    <span className="min-w-0 break-words font-medium">{issue.title || '#' + issue.issue_id}</span>
    <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>#{issue.issue_id}</span><IssueLabel issue={issue} />
      {issue.execution && execution(issue)}
      <time>{fmtTime(issue.created_at)}</time>
      <ItemTagChips tags={issue.tags} />
    </span>
  </a>;
  return <SavedViewPage state={state} userID={me.id}
    fields={[
      { value: 'created_by', label: t('item.creator'), choices: people.names },
      { value: 'follower', label: t('item.followers'), choices: people.names },
      { value: 'status', label: t('issue.status'), choices: new Map([['open', t('issue.open')], ['closed', t('issue.closed')]]) },
      { value: 'tag', label: t('item.tag'), choices: new Map(tags.data?.map(tag => [tag.id, tag.name])) },
    ]}
    actions={<Button size="sm" aria-expanded={adding} onClick={() => setAdding(value => !value)}><Plus />{t('issue.create')}</Button>}
    results={!list.isPending && !list.isError && <span className="tabular-nums">{t('v4.results', { count: rows.length })}{list.hasNextPage ? '+' : ''}</span>}
    detailLabel={detail.data?.issue.title || (id ? '#' + id : undefined)} onClose={exit}
    detailNavigation={<IssueViewSwitch view={detailView} onChange={view => setSelection({ id, initialView, view })} />}
    detail={id ? detail.isPending ? <Loading variant="detail" /> : detail.isError ? <ErrorState error={detail.error} />
        : detail.data.issue.conversation_id ? <ConversationView id={detail.data.issue.conversation_id} key={detail.data.issue.conversation_id}
          issueDetail={detail.data} view={detailView} selectedUpdate={update} onDeleted={exit} />
        : detailView === 'conversation' ? canManage ? <IssueBinding key={id} issueId={id} />
          : <p className="p-4 text-sm text-muted-foreground">{t('item.noConversationAccess')}</p>
        : <UnboundIssue key={id} detail={detail.data} update={update} onDeleted={exit} canManage={canManage} /> : undefined}>
    {people.error && <ErrorState error={people.error} />}
    {tags.isError && <ErrorState error={tags.error} />}
    {adding && <div className="p-3"><CreateIssueForm onClose={() => setAdding(false)} /></div>}
    {list.isPending ? <Loading variant="list" /> : list.isError ? <ErrorState error={list.error} /> : rows.length === 0
      ? <p className="p-4 text-sm text-muted-foreground">{t('issue.empty')}</p>
      : layout === 'list' ? id ? rows.map(row) : <Table className="workspace-table">
        <TableHeader><TableRow>
          <TableHead>{t('issue.title')}</TableHead><TableHead>{t('issue.status')}</TableHead>
          <TableHead className="hidden md:table-cell">{t('issue.execution')}</TableHead>
          <TableHead className="hidden md:table-cell">{t('users.createdAt')}</TableHead>
        </TableRow></TableHeader>
        <TableBody>{rows.map(issue => <TableRow key={issue.issue_id}>
          <TableCell className="whitespace-normal"><a href={issueHref({ id: issue.issue_id })} className="flex min-h-7 flex-wrap items-center gap-x-2 gap-y-1 font-medium hover:underline focus-visible:outline-ring">
            <span className="text-xs font-normal tabular-nums text-muted-foreground">#{issue.issue_id}</span>
            <span className="break-words">{issue.title || '#' + issue.issue_id}</span>
            <ItemTagChips tags={issue.tags} />
          </a></TableCell>
          <TableCell><IssueLabel issue={issue} /></TableCell>
          <TableCell className="hidden md:table-cell">{execution(issue)}</TableCell>
          <TableCell className="hidden text-xs tabular-nums text-muted-foreground md:table-cell">{fmtTime(issue.created_at)}</TableCell>
        </TableRow>)}</TableBody>
      </Table>
      : <div className={cn('grid gap-3 p-3', !id && 'md:grid-cols-2')}>{(['open', 'closed'] as const).map(column =>
        <section key={column} className="overflow-hidden rounded-lg border"><h2 className="border-b bg-muted p-2 text-sm font-medium">{t(column === 'open' ? 'issue.open' : 'issue.closed')}</h2>
          {rows.filter(issue => issue.status === column).map(row)}
        </section>)}</div>}
    {list.hasNextPage && <Button variant="outline" className="m-3 justify-self-center" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>{t('issue.more')}</Button>}
  </SavedViewPage>;
}

function UnboundIssue({ detail, update, onDeleted, canManage }: { detail: NonNullable<ReturnType<typeof useIssue>['data']>; update?: string; onDeleted: () => void; canManage: boolean }) {
  const t = useT();
  const state = useIssueState(detail.issue.issue_id);
  const remove = useDeleteIssue(detail.issue.issue_id);
  const closed = detail.issue.status === 'closed';
  const properties = {
    issue: detail.issue,
    canManageTags: canManage,
    mode: '—',
    statusAction: canManage && <Button size="sm" variant="ghost" disabled={state.isPending} onClick={() => state.mutate(!closed)}>{t(closed ? 'issue.reopen' : 'issue.close')}</Button>,
  };
  return <div className="flex min-h-0 flex-1 overflow-hidden">
    <div className="min-h-0 min-w-0 flex-1 overflow-auto p-4 sm:p-6">
      {canManage && <div className="mb-4 flex flex-wrap items-center gap-2">
        <Confirm title={t('v4.deleteIssue')} description={t('v4.deleteIssueText')} action={t('common.delete')}
          onConfirm={() => remove.mutate(undefined, { onSuccess: onDeleted })}><Button size="sm" variant="ghost">{t('common.delete')}</Button></Confirm>
        <span className="text-xs text-muted-foreground">{t('v4.unbound')}</span>
      </div>}
      {(state.isError || remove.isError) && <ErrorState error={state.error ?? remove.error} />}
      <IssuePanel detail={detail} selectedUpdate={update} readOnly={!canManage}>
        <CompactIssueProperties {...properties} />
      </IssuePanel>
    </div>
    <aside className="hidden min-h-0 w-64 shrink-0 flex-col border-l bg-panel/70 lg:flex xl:w-72 2xl:w-80" aria-label={t('issue.properties')}>
      <IssuePropertiesPane {...properties} />
    </aside>
  </div>;
}

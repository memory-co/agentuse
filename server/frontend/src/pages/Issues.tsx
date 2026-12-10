import { navigate, useWorkspaceID, workspaceHref } from '@/lib/workspace';
import { useState, type FormEvent } from 'react';
import { Filter, Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { useCreateIssue, useIssues, type Issue } from '@/services/issues';
import { Confirm } from '@/components/Shared';
import { PageViews, SplitContent, type CatalogView } from '@/components/Catalog';
import { HelpLink } from '@/components/PageHelp';
import { CompactIssueProperties, IssuePanel, IssueViewSwitch, type IssueConversationView } from '@/components/IssuePanel';
import { IssueBinding } from '@/components/IssueBinding';
import { ConversationView, STATUS_TONE, statusLabel } from '@/pages/Conversations';
import { useCurrentUser } from '@/services/session';
import { useWorkspaces } from '@/services/workspaces';
import { useSavedIssueViews, useSaveIssueView, type SavedIssueView } from '@/services/views';
import { useDeleteIssue, useIssue, useIssueState } from '@/services/issues';
import { fmtTime, cn } from '@/lib/utils';
import { useT } from '@/lib/i18n';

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
      <a href={workspaceHref(`/issues/${issue.issue_id}`)} className="flex min-h-12 flex-wrap items-center gap-2 px-3.5 py-2.5 transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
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
      navigate(workspaceHref(`/issues/${issue.issue_id}`));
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

type IssueView = Pick<SavedIssueView, 'id' | 'name' | 'public' | 'scope' | 'status' | 'layout'> & { execution?: 'waiting' };

export function Issues({ id, initialView, update }: { id?: number; initialView: IssueConversationView; update?: string }) {
  const t = useT();
  const [selection, setSelection] = useState({ id, initialView, view: initialView });
  const detailView = selection.id === id && selection.initialView === initialView ? selection.view : initialView;
  if (selection.id !== id || selection.initialView !== initialView) setSelection({ id, initialView, view: initialView });
  const [adding, setAdding] = useState(false);
  const [selected, setSelected] = useState('mine');
  const [layout, setLayout] = useState<IssueView['layout']>('list');
  const [status, setStatus] = useState<IssueView['status']>();
  const [saving, setSaving] = useState(false);
  const [name, setName] = useState('');
  const [sharedView, setSharedView] = useState(false);
  const saved = useSavedIssueViews();
  const save = useSaveIssueView();
  const views: IssueView[] = [
    { id: 'mine', name: t('v4.mine'), public: false, scope: 'mine', status: 'all', layout: 'list' },
    { id: 'participating', name: t('v4.participating'), public: false, scope: 'participating', status: 'all', layout: 'list' },
    { id: 'all', name: t('v4.all'), public: true, scope: 'all', status: 'all', layout: 'list' },
    { id: 'open', name: t('issue.open'), public: true, scope: 'all', status: 'open', layout: 'list' },
    { id: 'waiting', name: t('v4.waiting'), public: true, scope: 'all', status: 'all', execution: 'waiting', layout: 'list' },
    { id: 'closed', name: t('issue.closed'), public: true, scope: 'all', status: 'closed', layout: 'list' },
    ...(saved.data ?? []),
  ];
  const view = views.find(view => view.id === selected) ?? views[0];
  const statusOptions = { all: t('v4.all'), open: t('issue.open'), closed: t('issue.closed') };
  const issueStatus = status ?? view.status;
  const list = useIssues({ scope: view.scope, status: issueStatus, execution: view.execution });
  const detail = useIssue(id ?? 0);
  const user = useCurrentUser().data;
  const workspaceID = useWorkspaceID();
  const workspace = useWorkspaces(false).data?.find(item => item.workspace_id === workspaceID);
  const canManage = workspace?.role === 'admin' || (!!user && user.id === detail.data?.issue.created_by);
  const rows = list.data?.pages.flatMap(page => page.items) ?? [];
  const exit = () => { navigate(workspaceHref('/issues')); };
  const filter = (key: string) => {
    const next = views.find(view => view.id === key);
    if (!next) return;
    setSelected(key);
    setStatus(undefined);
    setLayout(next.layout);
    if (id) exit();
  };
  const labels = (shared: boolean): CatalogView<Issue>[] => views.filter(view => view.public === shared).map(view => ({ id: view.id, label: view.name, matches: () => true }));
  const execution = (issue: Issue) => issue.execution
    ? <StatusBadge tone={STATUS_TONE[issue.execution]}>{statusLabel(issue.execution)}</StatusBadge>
    : <span className="text-muted-foreground">—</span>;
  const row = (issue: Issue) => <a key={issue.issue_id} href={workspaceHref('/issues/' + issue.issue_id)}
    aria-current={id === issue.issue_id ? 'page' : undefined}
    className={cn('grid min-h-16 gap-1 border-b px-4 py-2.5 text-sm hover:bg-accent/60', id === issue.issue_id && 'bg-accent')}>
    <span className="min-w-0 break-words font-medium">{issue.title || '#' + issue.issue_id}</span>
    <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>#{issue.issue_id}</span><IssueLabel issue={issue} />
      {issue.execution && execution(issue)}
      <time>{fmtTime(issue.created_at)}</time>
    </span>
  </a>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <PageViews current={view.id} onSelect={filter} personal={labels(false)} shared={labels(true)} />
    <SplitContent helpSection="issues" detailLabel={detail.data?.issue.title || (id ? '#' + id : undefined)} onClose={exit}
      detailNavigation={<IssueViewSwitch view={detailView} onChange={view => setSelection({ id, initialView, view })} />}
      detail={id ? detail.isPending ? <Loading /> : detail.isError ? <ErrorState error={detail.error} />
        : detail.data.issue.conversation_id ? <ConversationView id={detail.data.issue.conversation_id} key={detail.data.issue.conversation_id}
          issueDetail={detail.data} view={detailView} selectedUpdate={update} onDeleted={exit} />
        : detailView === 'conversation' ? canManage ? <IssueBinding key={id} issueId={id} />
          : <p className="p-4 text-sm text-muted-foreground">{t('item.noConversationAccess')}</p>
        : <UnboundIssue key={id} detail={detail.data} update={update} onDeleted={exit} canManage={canManage} /> : undefined}
      list={<section className="grid">
        <header className="workspace-pane-header justify-between">
          <h1 className="text-sm font-semibold"><span className="font-medium text-muted-foreground">{t('nav.rail.issues')} / </span>{view.name}</h1>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <HelpLink section="issues" />
            <Button size="sm" aria-expanded={adding} onClick={() => setAdding(value => !value)}><Plus />{t('issue.create')}</Button>
          </div>
        </header>
        <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
            {!list.isPending && !list.isError && <span className="tabular-nums">{t('v4.results', { count: rows.length })}{list.hasNextPage ? '+' : ''}</span>}
            {view.scope !== 'all' && <StatusBadge tone="muted">{t(view.scope === 'mine' ? 'v4.mine' : 'v4.participating')}</StatusBadge>}
            {issueStatus !== 'all' && <StatusBadge tone="muted">{statusOptions[issueStatus]}</StatusBadge>}
            {view.execution && <StatusBadge tone="muted">{t('v4.waiting')}</StatusBadge>}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <Popover>
              <PopoverTrigger render={<Button size="sm" variant="outline" />}><Filter />{t('v4.filters')}</PopoverTrigger>
              <PopoverContent align="end" className="grid w-48 gap-2">
                <span className="text-xs font-medium text-muted-foreground">{t('issue.status')}</span>
                <Select value={issueStatus} items={statusOptions} onValueChange={value => { if (value) setStatus(value); }}>
                  <SelectTrigger aria-label={t('issue.status')}><SelectValue /></SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectItem value="all">{statusOptions.all}</SelectItem>
                    <SelectItem value="open">{statusOptions.open}</SelectItem>
                    <SelectItem value="closed">{statusOptions.closed}</SelectItem>
                  </SelectContent>
                </Select>
              </PopoverContent>
            </Popover>
            <div className="flex rounded-lg border p-0.5">
              <Button size="xs" variant={layout === 'list' ? 'secondary' : 'ghost'} aria-pressed={layout === 'list'} onClick={() => setLayout('list')}>{t('v4.tabList')}</Button>
              <Button size="xs" variant={layout === 'board' ? 'secondary' : 'ghost'} aria-pressed={layout === 'board'} onClick={() => setLayout('board')}>{t('v4.board')}</Button>
            </div>
            <Button size="sm" variant="ghost" aria-expanded={saving} onClick={() => setSaving(value => !value)}>{t('v4.savedView')}</Button>
          </div>
        </div>
        {saved.isError && <ErrorState error={saved.error} />}
        {saving && <form className="grid gap-2 border-b p-3" onSubmit={event => {
          event.preventDefault();
          save.mutate({ name: name.trim(), scope: view.scope, status: status ?? view.status, public: sharedView, layout, execution: view.execution }, {
            onSuccess: saved => { setName(''); setSaving(false); setSelected(saved.id); },
          });
        }}>
          <Input aria-label={t('v4.viewName')} placeholder={t('v4.viewName')} value={name} maxLength={80} required onChange={event => setName(event.target.value)} />
          <label className="flex gap-2 text-sm"><input type="checkbox" checked={sharedView} onChange={event => setSharedView(event.target.checked)} />{t('v4.workspaceView')}</label>
          <Button size="sm" type="submit" disabled={save.isPending || !name.trim()}>{t('v4.savedView')}</Button>
          {save.isError && <ErrorState error={save.error} />}
        </form>}
        {adding && <div className="p-3"><CreateIssueForm onClose={() => setAdding(false)} /></div>}
        {list.isPending ? <Loading /> : list.isError ? <ErrorState error={list.error} /> : rows.length === 0
          ? <p className="p-4 text-sm text-muted-foreground">{t('issue.empty')}</p>
          : layout === 'list' ? id ? rows.map(row) : <Table className="workspace-table">
            <TableHeader><TableRow>
              <TableHead>{t('issue.title')}</TableHead><TableHead>{t('issue.status')}</TableHead>
              <TableHead className="hidden md:table-cell">{t('issue.execution')}</TableHead>
              <TableHead className="hidden md:table-cell">{t('users.createdAt')}</TableHead>
            </TableRow></TableHeader>
            <TableBody>{rows.map(issue => <TableRow key={issue.issue_id}>
              <TableCell className="whitespace-normal"><a href={workspaceHref('/issues/' + issue.issue_id)} className="flex min-h-7 flex-wrap items-center gap-x-2 gap-y-1 font-medium hover:underline focus-visible:outline-ring">
                <span className="text-xs font-normal tabular-nums text-muted-foreground">#{issue.issue_id}</span>
                <span className="break-words">{issue.title || '#' + issue.issue_id}</span>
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
      </section>} />
  </div>;
}

function UnboundIssue({ detail, update, onDeleted, canManage }: { detail: NonNullable<ReturnType<typeof useIssue>['data']>; update?: string; onDeleted: () => void; canManage: boolean }) {
  const t = useT();
  const state = useIssueState(detail.issue.issue_id);
  const remove = useDeleteIssue(detail.issue.issue_id);
  const closed = detail.issue.status === 'closed';
  return <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
    {canManage && <div className="mb-4 flex flex-wrap items-center gap-2">
      <Confirm title={t('v4.deleteIssue')} description={t('v4.deleteIssueText')} action={t('common.delete')}
        onConfirm={() => remove.mutate(undefined, { onSuccess: onDeleted })}><Button size="sm" variant="ghost">{t('common.delete')}</Button></Confirm>
      <span className="text-xs text-muted-foreground">{t('v4.unbound')}</span>
    </div>}
    {(state.isError || remove.isError) && <ErrorState error={state.error ?? remove.error} />}
    <IssuePanel detail={detail} selectedUpdate={update} readOnly={!canManage}><CompactIssueProperties issue={detail.issue} mode="—"
      statusAction={canManage && <Button size="sm" variant="ghost" disabled={state.isPending} onClick={() => state.mutate(!closed)}>{t(closed ? 'issue.reopen' : 'issue.close')}</Button>} />
    </IssuePanel>
  </div>;
}

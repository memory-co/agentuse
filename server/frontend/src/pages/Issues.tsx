import { navigate, useWorkspaceID, workspaceHref } from '@/lib/workspace';
import { useRef, useState, type FormEvent } from 'react';
import { Copy, Ellipsis, Plus, Trash2 } from 'lucide-react';
import { Menu } from '@base-ui/react/menu';
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { Confirm, ErrorState, StatusBadge } from '@/components/Shared';
import { PageViews, SplitContent, type CatalogView } from '@/components/Catalog';
import { PaneProgress, PaneSkeleton } from '@/components/PaneLoading';
import { HelpLink } from '@/components/PageHelp';
import { ItemTagChips } from '@/components/ItemTags';
import { IssueFilterBar, IssueFilterChips } from '@/components/IssueFilterBar';
import { CompactIssueProperties, IssuePanel, IssuePropertiesPane, IssueViewSwitch, type IssueConversationView } from '@/components/IssuePanel';
import { IssueBinding } from '@/components/IssueBinding';
import { ConversationView, STATUS_TONE, statusLabel } from '@/pages/Conversations';
import { useDeleteIssueView, useSavedIssueViews, useSaveIssueView, useUpdateIssueViewFilters, type IssueViewConfig, type IssueViewFilters, type SavedIssueView } from '@/services/views';
import { useCreateIssue, useDeleteIssue, useIssue, useIssueFilterPeople, useIssues, useItemTags, useIssueState, type Issue } from '@/services/issues';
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

type IssueView = Omit<SavedIssueView, 'owner'> & { owner?: string };
type IssueViewDraft = {
  config: IssueViewConfig;
  name: string;
  title: 'v4.saveViewAs' | 'v4.copyView';
};

function filterSignature(filters: IssueViewFilters) {
  const groups = filters.map(group => {
    const conditions = group.map(({ field, value }) => JSON.stringify([field, value]));
    return JSON.stringify(conditions.sort());
  });
  return JSON.stringify(groups.sort());
}

function SaveIssueViewDialog({ draft, personNames, tagNames, onClose, onSaved, finalFocus }: {
  draft: IssueViewDraft;
  personNames: ReadonlyMap<string, string>;
  tagNames: ReadonlyMap<string, string>;
  onClose: () => void;
  onSaved: (view: SavedIssueView) => void;
  finalFocus: () => HTMLElement | null;
}) {
  const t = useT();
  const save = useSaveIssueView();
  const nameInput = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(true);
  const [name, setName] = useState(draft.name);
  const [visibility, setVisibility] = useState<'personal' | 'workspace'>('personal');
  const trimmedName = name.trim();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!trimmedName || save.isPending) return;
    save.mutate({ config: draft.config, name: trimmedName, public: visibility === 'workspace' }, {
      onSuccess: saved => {
        setOpen(false);
        onSaved(saved);
      },
    });
  }

  return <Dialog open={open} onOpenChange={(next, event) => {
    if (save.isPending) event.cancel();
    else setOpen(next);
  }} onOpenChangeComplete={next => { if (!next) onClose(); }}>
    <DialogContent initialFocus={nameInput} finalFocus={finalFocus} showCloseButton={false} aria-describedby={undefined}>
      <DialogTitle className="font-semibold">{t(draft.title)}</DialogTitle>
      <form className="grid gap-4" onSubmit={submit} aria-busy={save.isPending}>
        <label className="grid gap-1.5">
          <span className="font-medium">{t('v4.viewName')}</span>
          <Input ref={nameInput} value={name} maxLength={80} required autoComplete="off"
            onChange={event => setName(event.target.value)} disabled={save.isPending} />
        </label>
        <section className="grid min-w-0 gap-1.5" aria-label={t('v4.viewFilters')}>
          <h3 className="font-medium">{t('v4.viewFilters')}</h3>
          <div className="flex min-w-0 flex-wrap items-center gap-1.5 rounded-lg border bg-muted/30 p-2 text-xs text-muted-foreground">
            <IssueFilterChips filters={draft.config.filters ?? []} personNames={personNames} tagNames={tagNames} showEmpty />
          </div>
        </section>
        <fieldset className="min-w-0 disabled:opacity-50" disabled={save.isPending}>
          <legend className="mb-1.5 font-medium">{t('v4.viewVisibility')}</legend>
          <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1">
            {([['personal', 'v4.personalView'], ['workspace', 'v4.workspaceView']] as const).map(([value, label]) =>
              <label key={value} className="cursor-pointer">
                <input type="radio" name="visibility" value={value} className="peer sr-only"
                  checked={visibility === value} onChange={() => setVisibility(value)} />
                <span className="flex min-h-8 items-center justify-center rounded-md px-2 py-1 text-center font-medium text-muted-foreground peer-checked:bg-card peer-checked:text-foreground peer-checked:shadow-xs peer-checked:ring-1 peer-checked:ring-border peer-focus-visible:outline-2 peer-focus-visible:-outline-offset-2 peer-focus-visible:outline-ring">
                  {t(label)}
                </span>
              </label>)}
          </div>
        </fieldset>
        {save.isError && <div role="alert"><ErrorState error={save.error} /></div>}
        <DialogFooter className="flex-row justify-end">
          <DialogClose render={<Button type="button" variant="outline" disabled={save.isPending} />}>{t('common.cancel')}</DialogClose>
          <Button type="submit" disabled={!trimmedName || save.isPending}>
            {t(save.isPending ? 'common.loading' : 'common.save')}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>;
}

function IssueViewMenu({ name, onCopy, onDelete }: {
  name: string;
  onCopy: (source: HTMLButtonElement | null) => void;
  onDelete?: (source: HTMLButtonElement | null) => void;
}) {
  const t = useT();
  const trigger = useRef<HTMLButtonElement>(null);
  const item = 'flex min-h-8 cursor-default items-center gap-2 rounded-md px-2 text-sm outline-none data-highlighted:bg-accent [&>svg]:size-4';
  return <Menu.Root modal={false}>
    <Menu.Trigger ref={trigger} render={<Button type="button" variant="ghost" size="icon-sm"
      className="absolute inset-y-0 right-0 my-auto text-muted-foreground pointer-fine:opacity-0 pointer-fine:group-hover/view-row:opacity-100 pointer-fine:focus-visible:opacity-100 pointer-fine:aria-expanded:opacity-100"
      aria-label={t('v4.viewActions', { name })} />}>
      <Ellipsis aria-hidden="true" />
    </Menu.Trigger>
    <Menu.Portal>
      <Menu.Positioner align="start" sideOffset={4} className="z-50">
        <Menu.Popup className="min-w-28 rounded-lg bg-popover p-1 text-popover-foreground shadow-(--floating-shadow) ring-1 ring-foreground/10 outline-none">
          <Menu.Item className={item} onClick={() => onCopy(trigger.current)}><Copy />{t('common.copy')}</Menu.Item>
          {onDelete && <Menu.Item className={cn(item, 'text-destructive')} onClick={() => onDelete(trigger.current)}><Trash2 />{t('common.delete')}</Menu.Item>}
        </Menu.Popup>
      </Menu.Positioner>
    </Menu.Portal>
  </Menu.Root>;
}

export function Issues({ me, id, initialView, update }: { me: User; id?: number; initialView: IssueConversationView; update?: string }) {
  const t = useT();
  const [selection, setSelection] = useState({ id, initialView, view: initialView });
  const detailView = selection.id === id && selection.initialView === initialView ? selection.view : initialView;
  if (selection.id !== id || selection.initialView !== initialView) setSelection({ id, initialView, view: initialView });
  const [adding, setAdding] = useState(false);
  const [selected, setSelected] = useState('mine');
  const [layoutOverride, setLayout] = useState<IssueView['layout']>();
  const [filterOverride, setFilterOverride] = useState<{ viewID: string; filters: IssueViewFilters }>();
  const [draft, setDraft] = useState<IssueViewDraft>();
  const [deleting, setDeleting] = useState<IssueView>();
  const filterTrigger = useRef<HTMLButtonElement>(null);
  const dialogTrigger = useRef<HTMLButtonElement | null>(null);
  const saved = useSavedIssueViews();
  const updateFilters = useUpdateIssueViewFilters();
  const remove = useDeleteIssueView();
  const people = useIssueFilterPeople();
  const tags = useItemTags();
  const tagNames = new Map(tags.data?.map(tag => [tag.id, tag.name]));
  const personNames = new Map<string, string>([[me.id, me.name || me.id]]);
  for (const person of people.data ?? []) personNames.set(person.user_id, person.name || person.user_id);
  const workspaceID = useWorkspaceID();
  const hiddenPresetsKey = `agentuse.hiddenIssuePresets.${workspaceID}.${me.id}`;
  const [hiddenPresets, setHiddenPresets] = useState(() => {
    try { return (localStorage.getItem(hiddenPresetsKey) ?? '').split(',').filter(Boolean); }
    catch { return []; }
  });
  const fallbackView: IssueView = { id: '', name: t('v4.all'), public: false, layout: 'list' };
  const presets: IssueView[] = [
    { id: 'mine', name: t('v4.mine'), public: false, layout: 'list', filters: [[{ field: 'created_by', value: me.id }]] },
    { id: 'participating', name: t('v4.participating'), public: false, layout: 'list',
      filters: (['created_by', 'follower', 'conversation_member'] as const).map(field => [{ field, value: me.id }]) },
  ];
  const views = [...presets.filter(view => !hiddenPresets.includes(view.id)), ...(saved.data ?? [])];
  const view = views.find(view => view.id === selected) ?? views[0] ?? fallbackView;
  const layout = layoutOverride ?? view.layout;
  const viewFilters = view.filters ?? [];
  const activeOverride = filterOverride?.viewID === view.id ? filterOverride : undefined;
  const filters = activeOverride?.filters ?? viewFilters;
  const savedSignature = filterSignature(viewFilters);
  const filtersChanged = !!activeOverride && filterSignature(filters) !== savedSignature;
  const ownsView = view.owner === me.id;
  const savingFilters = updateFilters.isPending && updateFilters.variables.key === view.id;
  const list = useIssues(filters);
  const detail = useIssue(id ?? 0);
  const canManage = me.role === 'admin' || me.id === detail.data?.issue.created_by;
  const rows = list.data?.pages.flatMap(page => page.items) ?? [];
  const exit = () => { navigate(workspaceHref('/issues')); };
  const finalFocus = () => dialogTrigger.current?.isConnected ? dialogTrigger.current : filterTrigger.current;
  const applyFilters = (next: IssueViewFilters) => {
    setFilterOverride(!savingFilters && filterSignature(next) === savedSignature ? undefined : { viewID: view.id, filters: next });
  };
  const selectView = (next: IssueView) => {
    setSelected(next.id);
    setFilterOverride(undefined);
    setLayout(undefined);
  };
  const filter = (key: string) => {
    const next = views.find(view => view.id === key);
    if (!next) return;
    selectView(next);
    if (id) exit();
  };
  const storeHiddenPresets = (presets: string[]) => {
    setHiddenPresets(presets);
    try {
      if (presets.length) localStorage.setItem(hiddenPresetsKey, presets.join(','));
      else localStorage.removeItem(hiddenPresetsKey);
    } catch { /* storage unavailable */ }
  };
  const deleteView = (target: IssueView) => {
    const finish = () => {
      setDeleting(undefined);
      if (target.id === view.id) selectView(views.find(item => item.id !== target.id) ?? fallbackView);
    };
    if (target.owner) {
      remove.mutate(target.id, { onSuccess: finish });
    } else {
      storeHiddenPresets([...hiddenPresets, target.id]);
      finish();
    }
  };
  const labels = (shared: boolean): CatalogView<Issue>[] => views.filter(view => view.public === shared).map(view => ({
    id: view.id,
    label: view.name,
    matches: () => true,
    actions: closeSidebar => <IssueViewMenu name={view.name} onCopy={source => {
      dialogTrigger.current = source;
      closeSidebar?.();
      setDraft({ config: { filters: view.filters, layout: view.layout }, name: t('v4.copyViewName', { name: view.name }).slice(0, 80), title: 'v4.copyView' });
    }} onDelete={(!view.owner || view.owner === me.id) ? source => {
      dialogTrigger.current = source;
      closeSidebar?.();
      remove.reset();
      setDeleting(view);
    } : undefined} />,
  }));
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
      <ItemTagChips tags={issue.tags} />
    </span>
  </a>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <PageViews current={view.id} onSelect={filter} personal={labels(false)} shared={labels(true)}
      footer={presets.some(preset => hiddenPresets.includes(preset.id)) && <Button type="button" size="sm" variant="ghost" className="w-full justify-start text-muted-foreground"
        onClick={() => storeHiddenPresets([])}>{t('v4.restoreViews')}</Button>} />
    <SplitContent helpSection="issues" detailLabel={detail.data?.issue.title || (id ? '#' + id : undefined)} onClose={exit}
      detailNavigation={<IssueViewSwitch view={detailView} onChange={view => setSelection({ id, initialView, view })} />}
      detail={id ? detail.isPending ? <><PaneProgress /><PaneSkeleton variant="detail" /></> : detail.isError ? <ErrorState error={detail.error} />
        : detail.data.issue.conversation_id ? <ConversationView id={detail.data.issue.conversation_id} key={detail.data.issue.conversation_id}
          issueDetail={detail.data} view={detailView} selectedUpdate={update} onDeleted={exit} />
        : detailView === 'conversation' ? canManage ? <IssueBinding key={id} issueId={id} />
          : <p className="p-4 text-sm text-muted-foreground">{t('item.noConversationAccess')}</p>
        : <UnboundIssue key={id} detail={detail.data} update={update} onDeleted={exit} canManage={canManage} /> : undefined}
      list={<section className="grid">
        <header className="workspace-pane-header relative justify-between">
          {list.isPending && <PaneProgress />}
          <h1 className="text-sm font-semibold"><span className="font-medium text-muted-foreground">{t('nav.rail.issues')} / </span>{view.name}</h1>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <HelpLink section="issues" />
            <Button size="sm" aria-expanded={adding} onClick={() => setAdding(value => !value)}><Plus />{t('issue.create')}</Button>
          </div>
        </header>
        <IssueFilterBar filters={filters} personNames={personNames} tagNames={tagNames} onChange={applyFilters} triggerRef={filterTrigger}
          leading={filtersChanged && <Button size="sm" variant="outline" disabled={ownsView && updateFilters.isPending}
            aria-busy={savingFilters} aria-haspopup={ownsView ? undefined : 'dialog'} onClick={event => {
              if (ownsView) {
                updateFilters.mutate({ key: view.id, filters }, {
                  onSuccess: () => setFilterOverride(current => current === activeOverride ? undefined : current),
                });
                return;
              }
              dialogTrigger.current = event.currentTarget;
              setDraft({ config: { filters, layout }, name: '', title: 'v4.saveViewAs' });
            }}>{t(ownsView ? 'v4.savedView' : 'v4.saveViewAs')}</Button>}
          results={!list.isPending && !list.isError && <span className="tabular-nums">{t('v4.results', { count: rows.length })}{list.hasNextPage ? '+' : ''}</span>}>
          <div className="flex rounded-lg border p-0.5">
            <Button size="xs" variant={layout === 'list' ? 'secondary' : 'ghost'} aria-pressed={layout === 'list'} onClick={() => setLayout('list')}>{t('v4.tabList')}</Button>
            <Button size="xs" variant={layout === 'board' ? 'secondary' : 'ghost'} aria-pressed={layout === 'board'} onClick={() => setLayout('board')}>{t('v4.board')}</Button>
          </div>
        </IssueFilterBar>
        {updateFilters.isError && updateFilters.variables.key === view.id && <div role="alert" className="px-4 py-2"><ErrorState error={updateFilters.error} /></div>}
        {saved.isError && <ErrorState error={saved.error} />}
        {tags.isError && <ErrorState error={tags.error} />}
        {adding && <div className="p-3"><CreateIssueForm onClose={() => setAdding(false)} /></div>}
        {list.isPending ? <PaneSkeleton variant="list" /> : list.isError ? <ErrorState error={list.error} /> : rows.length === 0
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
      </section>} />
    {draft && <SaveIssueViewDialog draft={draft} personNames={personNames} tagNames={tagNames} finalFocus={finalFocus} onClose={() => setDraft(undefined)} onSaved={selectView} />}
    <AlertDialog open={!!deleting} onOpenChange={(open, event) => {
      if (remove.isPending) event.cancel();
      else if (!open) setDeleting(undefined);
    }}>
      <AlertDialogContent finalFocus={finalFocus}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('v4.deleteView', { name: deleting?.name ?? '' })}</AlertDialogTitle>
          <AlertDialogDescription>{t(deleting?.owner ? 'v4.deleteViewText' : 'v4.removePresetText')}</AlertDialogDescription>
        </AlertDialogHeader>
        {remove.isError && <div role="alert"><ErrorState error={remove.error} /></div>}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={remove.isPending}>{t('common.cancel')}</AlertDialogCancel>
          <Button variant="destructive" disabled={remove.isPending} onClick={() => { if (deleting) deleteView(deleting); }}>
            {t(remove.isPending ? 'common.loading' : 'common.delete')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>;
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

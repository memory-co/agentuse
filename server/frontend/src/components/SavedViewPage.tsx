import { ResourceCategory, type CategoryResource } from '@/components/ResourceCategory';
import { useRef, useState, type ComponentProps, type FormEvent, type ReactNode } from 'react';
import { Copy, Ellipsis, Trash2 } from 'lucide-react';
import { Menu } from '@base-ui/react/menu';
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { PageViews, SplitContent, type CatalogView } from '@/components/Catalog';
import { HelpLink } from '@/components/PageHelp';
import { ErrorState, Loading } from '@/components/Shared';
import { FilterChips, ViewFilterBar, type FilterField } from '@/components/ViewFilterBar';
import { useDeleteView, useSavedViews, useSaveView, useUpdateViewFilters, type ListConfig, type ListKind, type ViewFilters, type SavedView } from '@/services/views';
import { cn } from '@/lib/utils';
import { t as defaultLabel, useT } from '@/lib/i18n';
import { activeCategory, agentHref, assetHref, deviceHref, nodeHref, itemHref, navigate, pageHref, workspaceHref } from '@/lib/workspace';

const pages = {
  decision: { section: undefined, title: 'decision.mine', all: 'decision.all',
    href: ({ viewKey }: { viewKey: string }) => workspaceHref('/explorer/decisions' + (viewKey ? '?view_key=' + encodeURIComponent(viewKey) : '')) },
  item: { section: 'items', title: 'nav.rail.items', all: 'v4.allItems', href: itemHref },
  agent: { section: 'agents', title: 'nav.rail.agents', all: 'v4.allAgents', href: agentHref },
  page: { section: undefined, title: 'nav.pages', all: 'v4.allPages', href: pageHref },
  asset: { section: 'assets', title: 'nav.assets', all: 'v4.allAssets', href: assetHref },
  node: { section: 'node', title: 'nav.rail.node', all: 'nodes.all', href: nodeHref },
  device: { section: 'node', title: 'nav.rail.node', all: 'v4.allDevices', href: deviceHref },
} as const;

type ViewDraft = {
  config: ListConfig;
  name: string;
  title: 'v4.savedView' | 'v4.copyView';
};

function filterSignature(filters: ViewFilters) {
  const groups = filters.map(group => {
    const conditions = group.map(({ field, value }) => JSON.stringify([field, value]));
    return JSON.stringify(conditions.sort());
  });
  return JSON.stringify(groups.sort());
}

function SaveViewDialog({ kind, draft, fields, onClose, onSaved, finalFocus }: {
  draft: ViewDraft;
  kind: ListKind;
  fields: [FilterField, ...FilterField[]];
  onClose: () => void;
  onSaved: (view: SavedView) => void;
  finalFocus: () => HTMLElement | null;
}) {
  const t = useT();
  const save = useSaveView(kind);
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
      <DialogTitle>{t(draft.title)}</DialogTitle>
      <form className="grid gap-4" onSubmit={submit} aria-busy={save.isPending}>
        <label className="grid gap-1.5">
          <span>{t('v4.viewName')}</span>
          <Input ref={nameInput} value={name} maxLength={80} required autoComplete="off"
            onChange={event => setName(event.target.value)} disabled={save.isPending} />
        </label>
        <section className="grid min-w-0 gap-1.5" aria-label={t('v4.viewFilters')}>
          <h3>{t('v4.viewFilters')}</h3>
          <div className="flex min-w-0 flex-wrap items-center gap-1.5 rounded-lg border bg-muted/30 p-2 text-muted-foreground">
            <FilterChips filters={draft.config.filters} fields={fields} showEmpty />
          </div>
        </section>
        {kind !== 'decision' && <fieldset className="min-w-0 disabled:opacity-50" disabled={save.isPending}>
          <legend className="mb-1.5">{t('v4.viewVisibility')}</legend>
          <div className="grid grid-cols-2 gap-1 rounded-lg bg-muted p-1">
            {([['personal', 'v4.personalView'], ['workspace', 'v4.workspaceView']] as const).map(([value, label]) =>
              <label key={value} className="cursor-pointer">
                <input type="radio" name="visibility" value={value} className="peer sr-only"
                  checked={visibility === value} onChange={() => setVisibility(value)} />
                <span className="flex min-h-8 items-center justify-center rounded-md px-2 py-1 text-center text-muted-foreground peer-checked:bg-card peer-checked:text-foreground peer-checked:shadow-xs peer-checked:ring-1 peer-checked:ring-border peer-focus-visible:outline-2 peer-focus-visible:-outline-offset-2 peer-focus-visible:outline-ring">
                  {t(label)}
                </span>
              </label>)}
          </div>
        </fieldset>}
        {save.isError && <div role="alert"><ErrorState error={save.error} /></div>}
        <DialogFooter className="flex-row justify-end">
          <DialogClose render={<Button type="button" variant="outline" disabled={save.isPending} />}>{t('common.cancel')}</DialogClose>
          <Button type="submit" disabled={!trimmedName || save.isPending}>
            {save.isPending && <Loading />}{t('common.save')}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>;
}

function ViewMenu({ name, onCopy, onDelete }: {
  name: string;
  onCopy: (source: HTMLButtonElement | null) => void;
  onDelete?: (source: HTMLButtonElement | null) => void;
}) {
  const t = useT();
  const trigger = useRef<HTMLButtonElement>(null);
  const item = 'flex min-h-8 cursor-default items-center gap-2 rounded-md px-2 outline-none data-highlighted:bg-accent [&>svg]:size-4';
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

export function useListView(kind: ListKind, viewKey: string) {
  const [layoutOverride, setLayout] = useState<ListConfig['layout']>();
  const [filterOverride, setFilterOverride] = useState<ViewFilters>();
  const saved = useSavedViews(kind);
  const updateFilters = useUpdateViewFilters(kind);
  const views = saved.data ?? [];
  const view = views.find(item => item.id === viewKey);
  const unresolved = !!viewKey && !view;
  const layout = layoutOverride ?? view?.layout ?? 'list';
  const viewFilters = view?.filters ?? [];
  const filters = filterOverride ?? viewFilters;
  const savedSignature = filterSignature(viewFilters);
  const filtersChanged = !!filterOverride && filterSignature(filters) !== savedSignature;
  const href = (key: string) => pages[kind].href({ viewKey: key });

  function applyFilters(next: ViewFilters) {
    setFilterOverride(!updateFilters.isPending && filterSignature(next) === savedSignature ? undefined : next);
  }

  function overwrite(key: string) {
    updateFilters.mutate({ key, filters }, {
      onSuccess: () => setFilterOverride(current => current === filters ? undefined : current),
    });
  }

  function selectView(key: string) {
    setFilterOverride(undefined);
    setLayout(undefined);
    navigate(href(key));
  }

  return {
    kind, viewKey, saved, views, view, unresolved, layout, setLayout, filters, filtersChanged, applyFilters,
    selectView, overwrite, updateFilters, category: activeCategory(kind), root: href(''),
  };
}

export type ViewDetail = Omit<ComponentProps<typeof SplitContent>, 'list' | 'helpSection'> & { resource?: CategoryResource };

export function SavedViewPage({ state, userID, fields, actions, results, children, resource, ...detail }: ViewDetail & {
  state: ReturnType<typeof useListView>;
  userID: string;
  fields: [FilterField, ...FilterField[]];
  actions: ReactNode;
  results: ReactNode;
  children: ReactNode;
}) {
  const t = useT();
  const { kind, viewKey, saved, views, view, unresolved, layout, setLayout, filters, filtersChanged,
    applyFilters, selectView, overwrite, updateFilters, root } = state;
  const { section, title: titleKey, all: allKey } = pages[kind];
  const title = t(titleKey);
  const all = title === defaultLabel(titleKey) ? t(allKey) : t('workspace.viewAll', { name: title });
  const mismatch = !!state.category && resource && state.category !== resource.category;
  const canSave = !view || view.owner === userID;
  const [draft, setDraft] = useState<ViewDraft>();
  const [deleting, setDeleting] = useState<SavedView>();
  const filterTrigger = useRef<HTMLButtonElement>(null);
  const dialogTrigger = useRef<HTMLButtonElement | null>(null);
  const remove = useDeleteView(kind);
  const finalFocus = () => dialogTrigger.current?.isConnected ? dialogTrigger.current : filterTrigger.current;
  const deleteView = (target: SavedView) => {
    remove.mutate(target.id, { onSuccess: () => {
      setDeleting(undefined);
      if (target.id === viewKey) navigate(root, { replace: true });
    } });
  };
  const labels = (shared: boolean): CatalogView<unknown>[] => views.filter(item => item.public === shared).map(item => ({
    id: item.id,
    label: item.name,
    matches: () => true,
    actions: closeSidebar => <ViewMenu name={item.name} onCopy={source => {
      dialogTrigger.current = source;
      closeSidebar?.();
      const config = item.id === viewKey ? { filters, layout } : { filters: item.filters, layout: item.layout };
      setDraft({ config, name: t('v4.copyViewName', { name: item.name }).slice(0, 80), title: 'v4.copyView' });
    }} onDelete={item.owner === userID ? source => {
      dialogTrigger.current = source;
      closeSidebar?.();
      remove.reset();
      setDeleting(item);
    } : undefined} />,
  }));

  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    {(unresolved || !detail.maximized) && <PageViews current={viewKey} onSelect={selectView} personal={labels(false)} shared={kind === 'decision' ? undefined : labels(true)} />}
    <SplitContent helpSection={section} {...(!unresolved && (mismatch
      ? { detailLabel: title, onClose: detail.onClose, detail: <p className="p-4 text-muted-foreground">{t('router.mismatch')}</p> }
      : { ...detail, detailActions: <>
        {resource && <ResourceCategory kind={kind} scope={state.category} resource={resource} onMoved={detail.onClose} />}
        {detail.detailActions}
      </> }))}
      list={unresolved ? saved.isPending ? <Loading variant="list" /> : <div className="grid justify-items-start gap-3 p-4">
        {saved.isError ? <ErrorState error={saved.error} /> : <p role="alert">{t('v4.viewUnavailable')}</p>}
        <a href={root} className="ui-link">{all}</a>
      </div> : <section className="grid min-w-0 grid-cols-1">
        <header className="workspace-pane-header justify-between">
          <h1 className="min-w-0 break-words">{view ? <>
            <a className="text-muted-foreground ui-link" title={all} href={root}>{title}</a>
            <span className="text-muted-foreground"> / </span>{view.name}
          </> : title}</h1>
          <ResourceCategory kind={kind} scope={state.category} />
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {section && <HelpLink section={section} iconOnly={kind === 'node' && !!detail.detail} />}{actions}
          </div>
        </header>
        <ViewFilterBar filters={filters} fields={fields} onChange={applyFilters} triggerRef={filterTrigger}
          leading={filtersChanged && canSave && <Button size="sm" variant="outline" disabled={updateFilters.isPending}
            aria-busy={updateFilters.isPending} aria-haspopup={view ? undefined : 'dialog'} onClick={event => {
              if (view) overwrite(view.id);
              else {
                dialogTrigger.current = event.currentTarget;
                setDraft({ config: { filters, layout }, name: '', title: 'v4.savedView' });
              }
            }}>{t('v4.savedView')}</Button>}
          results={results}>
          {kind === 'item' && <div className="flex rounded-lg border p-0.5">
            <Button size="xs" variant={layout === 'list' ? 'secondary' : 'ghost'} aria-pressed={layout === 'list'} onClick={() => setLayout('list')}>{t('v4.tabList')}</Button>
            <Button size="xs" variant={layout === 'board' ? 'secondary' : 'ghost'} aria-pressed={layout === 'board'} onClick={() => setLayout('board')}>{t('v4.board')}</Button>
          </div>}
        </ViewFilterBar>
        {updateFilters.isError && <div role="alert" className="px-4 py-2"><ErrorState error={updateFilters.error} /></div>}
        {saved.isError && <ErrorState error={saved.error} />}
        {children}
      </section>} />
    {draft && <SaveViewDialog kind={kind} draft={draft} fields={fields} finalFocus={finalFocus} onClose={() => setDraft(undefined)} onSaved={created => selectView(created.id)} />}
    <AlertDialog open={!!deleting} onOpenChange={(open, event) => {
      if (remove.isPending) event.cancel();
      else if (!open) setDeleting(undefined);
    }}>
      <AlertDialogContent finalFocus={finalFocus}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('v4.deleteView', { name: deleting?.name ?? '' })}</AlertDialogTitle>
          <AlertDialogDescription>{t('v4.deleteViewText')}</AlertDialogDescription>
        </AlertDialogHeader>
        {remove.isError && <div role="alert"><ErrorState error={remove.error} /></div>}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={remove.isPending}>{t('common.cancel')}</AlertDialogCancel>
          <Button variant="destructive" disabled={remove.isPending} onClick={() => { if (deleting) deleteView(deleting); }}>
            {remove.isPending && <Loading />}{t('common.delete')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </div>;
}

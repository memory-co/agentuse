import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { CircleHelp, FileCode2, Maximize2, MessagesSquare, Minimize2, Plus, RefreshCw, Trash2, Upload } from 'lucide-react';
import { api, apiData, downloadFile } from '@/api/client';
import type { components } from '@/api/schema';
import { useAssets } from '@/services/assets';
import { useLocale, useT } from '@/lib/i18n';
import { SavedResourcePage } from '@/components/SavedResourcePage';
import { useListView, type ViewDetail } from '@/components/SavedViewPage';
import { cn, fmtTime } from '@/lib/utils';
import { activeCategory, navigate, pageHref, workspaceHref } from '@/lib/workspace';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { AccessLabel, ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { useFilterPeople } from '@/services/users';
import type { Grant } from '@/services/permissions';
import { PageTree } from '@/components/PageTree';

type DTO = components['schemas'];
type Page = DTO['Page'];
const select = 'rounded-md border bg-background px-2 py-1.5';
const example = (zh: boolean) => `import { Page, Grid, Stat, TimeSeries } from "@agentuse/ui"

export default function Overview() {
  return (
    <Page title="${zh ? '设备概览' : 'Device overview'}">
      <Grid columns={12}>
        <Stat span={6} title="${zh ? '在线设备' : 'Online devices'}"
          query="sum(agentuse_device_online) or vector(0)" />
        <Stat span={6} title="${zh ? '运行中' : 'Active runs'}"
          query="sum(agentuse_device_active_runs) or vector(0)" />
        <TimeSeries title="${zh ? 'CPU 已用核数' : 'CPU cores used'}"
          datasource="agentuse"
          query="agentuse_device_cpu_used_cores" />
      </Grid>
    </Page>
  )
}`;

function PageOrigin({ page }: { page: Page }) {
  const zh = useLocale() === 'zh';
  if (!page.conversation_id) return null;
  const label = zh ? '来源对话' : 'Source conversation';
  return (
    <a
      href={workspaceHref('/explorer/conversations/' + encodeURIComponent(page.conversation_id))}
      target="_blank"
      rel="noopener noreferrer"
      title={label + ' · ' + page.conversation_id}
      aria-label={label}
      className="inline-flex shrink-0 items-center gap-1.5 rounded-md p-1 text-muted-foreground hover:text-foreground hover:bg-muted"
    >
      <MessagesSquare className="size-4" />
      <span className="hidden sm:inline">{label}</span>
    </a>
  );
}

function PageHelp({ className }: { className?: string }) {
  const t = useT();
  return (
    <Button
      variant="ghost"
      size="sm"
      nativeButton={false}
      className={cn('text-muted-foreground', className)}
      render={<a href={workspaceHref('/settings/design/page')} />}
    >
      <CircleHelp />
      {t('help.label')}
    </Button>
  );
}

type PageProps = { name?: string; viewKey: string; me: DTO['User'] };

export function Pages({ name, me, viewKey }: PageProps) {
  const state = useListView('page', viewKey);
  const href = (id?: string) => pageHref({ id, viewKey });
  const zh = useLocale() === 'zh';
  const t = useT();
  const people = useFilterPeople(me);
  const { filters, unresolved, category } = state;
  const { pane, create } = usePagePane(name, me, people.names, href);
  const list = useQuery({
    queryKey: ['pages', 'list', filters, category],
    enabled: !unresolved,
    queryFn: ({ signal }) =>
      apiData(
        api.GET('/api/pages', {
          signal,
          params: { query: { category, filters: filters.length ? JSON.stringify(filters) : undefined } },
        }),
      ),
    select: (pages) => pages.map((page) => ({ ...page, id: page.name })),
  });
  return (
    <SavedResourcePage
      state={state}
      userID={me.id}
      list={list}
      selected={name}
      pane={pane}
      error={people.error}
      href={href}
      name={(page) => page.title}
      renderName={(page, title) => (
        <span className="[overflow-wrap:anywhere]">
          <span className="line-clamp-2" title={title}>{title}</span>
          <span className="line-clamp-1 font-normal text-muted-foreground" title={page.name}>{page.name}</span>
        </span>
      )}
      fields={[
        {
          value: 'status',
          label: t('page.status'),
          choices: new Map([
            ['published', t('page.published')],
            ['draft', t('page.draft')],
          ]),
        },
        { value: 'owner', label: t('item.creator'), choices: people.names },
        {
          value: 'access',
          label: t('access.scope'),
          choices: new Map([
            ['private', t('access.private')],
            ['shared', t('access.shared')],
            ['namespace', t('access.namespaceUse')],
          ]),
        },
      ]}
      columns={[
        {
          key: 'status',
          label: t('page.status'),
          compact: true,
          value: (page) => <span className="whitespace-nowrap">
            {page.published ? t('page.published') + ' · v' + page.published : t('page.draft')}
          </span>,
        },
        {
          key: 'access',
          label: t('access.scope'),
          value: (page) => <AccessLabel resource={page} />,
        },
        { key: 'owner', label: t('item.creator'), value: (page) => people.names.get(page.owner) ?? page.owner },
        {
          key: 'conversation_id',
          label: zh ? '来源' : 'Origin',
          value: (page) =>
            page.conversation_id ? <PageOrigin page={page} /> : <span className="text-muted-foreground">—</span>,
        },
        { key: 'updated_at', label: t('item.updatedAt'), value: (page) => fmtTime(page.updated_at) },
      ]}
      actions={
        <>
          <PageHelp />
          <Button size="sm" onClick={create}>
            <Plus />
            {zh ? '新建页面' : 'New page'}
          </Button>
        </>
      }
      empty={
        <div className="mx-auto mt-20 grid max-w-lg justify-items-center gap-3 text-center">
          <FileCode2 className="size-8" />
          <h2 className="text-foreground">
            {zh ? '创建第一个数据页面' : 'Create your first dashboard'}
          </h2>
          <p>{zh ? '从设备监控示例开始，或上传 JSX 文件。' : 'Start with device metrics or upload JSX.'}</p>
          <Button onClick={create}>{zh ? '打开编辑器' : 'Open editor'}</Button>
        </div>
      }
    />
  );
}

function usePagePane(name: string | undefined, me: DTO['User'], names: Map<string, string>, href: (id?: string) => string) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const initial = { name, adding: false, editing: false, maximized: false };
  const [view, setView] = useState(initial);
  if (view.name !== name) setView(initial);
  const { adding, editing, maximized } = view;
  const create = () => {
    navigate(href());
    setView({ ...initial, name: undefined, adding: true });
  };
  const close = () => {
    setView(initial);
    navigate(href());
  };
  const detail = useQuery({
    queryKey: ['pages', 'detail', name],
    enabled: !!name,
    queryFn: ({ signal }) => apiData(api.GET('/api/pages/{name}', { params: { path: { name: name! } }, signal })),
  });
  const item = detail.data;
  const manage = !!item && (item.owner === me.id || me.role === 'admin');
  const canEdit = manage || item?.access_role === 'editor';
  const canReadSource = canEdit || item?.access_role === 'user';
  const showSource = !name || (canEdit && !item.published) || (canReadSource && editing);
  const head = useQuery({
    queryKey: ['pages', name, canEdit ? 'source' : 'published-source', item?.version],
    enabled: !!name && showSource,
    queryFn: ({ signal }) =>
      apiData(api.GET('/api/pages/{name}/source', { params: { path: { name: name! } }, signal })),
  });
  if (!name && !adding) return { create };
  const resizeLabel = maximized ? (zh ? '还原' : 'Restore') : (zh ? '最大化' : 'Maximize');
  const pane: ViewDetail = {
    resource: item && { id: item.name, category: item.category, editable: manage },
    detailLabel: item?.title || name || (zh ? '新建页面' : 'New page'),
    onClose: close,
    maximized,
    detailActions: (
      <>
        {item && (
          <div className="order-last flex w-full flex-wrap items-center gap-2 @lg:order-none @lg:w-auto">
            <PageOrigin page={item} />
            {manage
              ? <ResourceAccess kind="pages" owner={item.owner} resource={{ ...item, id: item.name }} names={names} />
              : <span className="text-muted-foreground"><RoleLabel resource={item} /></span>}
            {canReadSource && !!item.published && (
              <Button variant="outline" size="sm" onClick={() => setView({ ...view, editing: !editing })}>
                <FileCode2 />
                {editing ? (zh ? '查看发布版' : 'View published') : canEdit ? (zh ? '编辑 JSX' : 'Edit JSX') : (zh ? '查看 JSX' : 'View JSX')}
              </Button>
            )}
          </div>
        )}
        <PageHelp className={maximized ? undefined : 'lg:hidden'} />
        <Button variant="ghost" size="icon-sm" className="hidden sm:inline-flex"
          aria-label={resizeLabel} title={resizeLabel} onClick={() => setView({ ...view, maximized: !maximized })}>
          {maximized ? <Minimize2 /> : <Maximize2 />}
        </Button>
      </>
    ),
    detail: (
      <div key={name ?? ''} className="min-h-0 flex-1 overflow-auto bg-muted/20 p-4 sm:p-6">
        {name && detail.isPending ? (
          <Loading />
        ) : detail.error ? (
          <ErrorState error={detail.error} />
        ) : showSource ? (
          name && !head.data ? (
            head.error ? (
              <ErrorState error={head.error} />
            ) : (
              <Loading />
            )
          ) : item && !canEdit ? (
            <pre className="mx-auto max-w-6xl overflow-x-auto rounded-lg border bg-background p-4">{head.data?.source}</pre>
          ) : (
            <Editor
              key={`${item?.name ?? 'new'}-${item?.version ?? 0}`}
              owner={me.id}
              names={names}
              manage={manage}
              item={item}
              head={head.data}
              onSaved={(p) => {
                if (!p) {
                  close();
                  return;
                }
                setView(current => ({ ...current, name: p.name, adding: false, editing: !p.published }));
                if (name !== p.name) navigate(href(p.name));
              }}
            />
          )
        ) : (
          item && <Published item={item} />
        )}
      </div>
    ),
  };
  return { pane, create };
}

async function renderTree(body: DTO['RenderRequest'], signal?: AbortSignal) {
  const result = await apiData(api.POST('/api/pages/render', { body, signal, params: { query: { format: 'json' } } }));
  if (!('root' in result)) throw Error('Expected a page tree');
  return result;
}

function Published({ item }: { item: Page }) {
  const zh = useLocale() === 'zh';
  const [hours, setHours] = useState(1);
  const [refresh, setRefresh] = useState(false);
  const params = Object.fromEntries(
    Array.from(new URLSearchParams(location.search))
      .filter(([k]) => k.startsWith('var-'))
      .map(([k, v]) => [k.slice(4), v]),
  );
  const rendered = useQuery({
    queryKey: ['pages', item.name, item.published, 'render', hours, params],
    refetchInterval: refresh ? 30000 : false,
    retry: false,
    queryFn: async ({ signal }) => {
      const to = Math.floor(Date.now() / 1000);
      const body = { name: item.name, from: to - hours * 3600, to, params };
      return { body, ...(await renderTree(body, signal)) };
    },
  });
  const download = useMutation({
    mutationFn: (format: string) => {
      const data = rendered.data!;
      const q = new URLSearchParams({
        format,
        version: String(data.version),
        from: String(data.body.from),
        to: String(data.body.to),
      });
      for (const [key, value] of Object.entries(params)) q.set('var-' + key, value);
      return downloadFile('/api/pages/' + item.name + '/render?' + q, item.name + '.' + format);
    },
  });
  return (
    <div className="@container grid min-w-0 gap-5">
      <div className="flex flex-wrap items-center gap-2">
        <select
          className={select}
          aria-label={zh ? '时间范围' : 'Time range'}
          value={hours}
          onChange={(e) => setHours(Number(e.target.value))}
        >
          {[1, 6, 24, 168, 720].map((h) => (
            <option value={h} key={h}>
              {zh ? '最近 ' : 'Last '}
              {h < 24 ? h + ' h' : h / 24 + ' d'}
            </option>
          ))}
        </select>
        <Button
          size="icon"
          variant="ghost"
          disabled={rendered.isFetching}
          onClick={() => rendered.refetch()}
          aria-label={zh ? '刷新' : 'Refresh'}
        >
          <RefreshCw className="size-4" />
        </Button>
        <label className="flex items-center gap-2 text-muted-foreground">
          <input type="checkbox" checked={refresh} onChange={(e) => setRefresh(e.target.checked)} />
          {zh ? '每 30 秒刷新' : 'Refresh every 30s'}
        </label>
        <div className="ml-auto flex gap-1">
          {['png', 'svg', 'pdf'].map((f) => (
            <Button
              key={f}
              variant="outline"
              size="sm"
              disabled={!rendered.data || download.isPending}
              onClick={() => download.mutate(f)}
            >
              {f.toUpperCase()}
            </Button>
          ))}
        </div>
      </div>
      {rendered.isPending && <Loading />}
      {(rendered.error || download.error) && <ErrorState error={rendered.error || download.error} />}
      {rendered.data && <PageTree node={rendered.data.root} />}
    </div>
  );
}

function Editor({ item, head, owner, names, manage, onSaved }: { owner: string; names: Map<string, string>; manage: boolean; item?: Page; head?: DTO['PageSource']; onSaved: (item?: Page) => void }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const qc = useQueryClient();
  const assets = useAssets();
  const [pins, setPins] = useState(head?.assets ?? []);
  const [source, setSource] = useState(head?.source ?? example(zh));
  const [title, setTitle] = useState(item?.title ?? '');
  const [name, setName] = useState(item?.name ?? '');
  const [access, setAccess] = useState<Grant[]>([]);
  const [revision, setRevision] = useState(item?.version ?? 0);
  const versions = useQuery({
    queryKey: ['pages', name, 'versions'],
    enabled: !!item,
    queryFn: () => apiData(api.GET('/api/pages/{name}/versions', { params: { path: { name } } })),
  });
  const preview = useMutation({
    mutationFn: () => renderTree({ source, assets: pins }),
  });
  const upload = useMutation({
    mutationFn: async (file: File) => {
      if (file.size > 262144) throw Error(zh ? '文件超过 256 KiB' : 'File exceeds 256 KiB');
      setSource(await file.text());
      if (!item) {
        setTitle(file.name.replace(/\.jsx$/i, ''));
        setName(
          file.name
            .toLowerCase()
            .replace(/\.jsx$/, '')
            .replace(/[^a-z0-9-]+/g, '-')
            .slice(0, 63),
        );
      }
      preview.reset();
    },
  });
  const save = useMutation({
    mutationFn: async (action: 'publish' | 'save' | 'rollback' | 'delete') => {
      const body = {
        source,
        name,
        title,
        ...(!item && { access }),
        assets: pins,
        base_version: head?.version ?? 0,
        publish: action === 'publish',
      };
      const params = { path: { name } };
      if (action === 'delete') {
        await apiData(api.DELETE('/api/pages/{name}', { params }));
        return;
      }
      if (action === 'rollback')
        return apiData(
          api.POST('/api/pages/{name}/publish', {
            params,
            body: { version: revision, base_version: body.base_version },
          }),
        );
      return item
        ? apiData(api.PUT('/api/pages/{name}/source', { params, body }))
        : apiData(api.POST('/api/pages', { body: { ...body, category: activeCategory('page') } }));
    },
    onSuccess: async (p) => {
      await qc.invalidateQueries({ queryKey: ['pages'] });
      onSaved(p);
    },
  });
  return (
    <div className="@container grid min-w-0 gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="sm:max-w-60"
          placeholder={zh ? '页面标题' : 'Page title'}
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
        <Input
          className="sm:max-w-48"
          placeholder={zh ? '页面标识 · monitor' : 'Page name · monitor'}
          value={name}
          disabled={!!item}
          onChange={(e) => setName(e.target.value)}
        />
        {!item && <ResourceAccess kind="pages" names={names} owner={owner} value={access} onChange={setAccess} />}
        <label className="ml-auto flex cursor-pointer items-center gap-2 rounded-md border bg-background px-3 py-2">
          <Upload className="size-4" />
          {zh ? '上传 JSX' : 'Upload JSX'}
          <input
            type="file"
            accept=".jsx"
            className="sr-only"
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) upload.mutate(f);
            }}
          />
        </label>
      </div>
      <div className="grid min-w-0 gap-4 @4xl:grid-cols-[minmax(360px,2fr)_minmax(0,3fr)]">
        <div className="grid min-w-0 content-start gap-3">
          <textarea
            spellCheck={false}
            className="min-h-80 w-full rounded-xl border bg-background p-4 font-mono leading-6 @4xl:min-h-[48vh]"
            aria-label="JSX"
            value={source}
            onChange={(e) => setSource(e.target.value)}
          />
          <fieldset className="grid gap-2 rounded-xl border bg-background p-4">
            <legend className="px-1">{zh ? '数据源' : 'Data sources'}</legend>
            {assets.data
              ?.filter((a) => a.code && a.access_role !== 'viewer')
              .map((a) => {
                const pin = pins.find((p) => p.asset_id === a.id);
                return (
                  <label key={a.id} className="flex min-w-0 items-center gap-2">
                    <input
                      type="checkbox"
                      checked={!!pin || a.code === 'agentuse'}
                      disabled={a.code === 'agentuse'}
                      onChange={(e) =>
                        setPins(
                          e.target.checked
                            ? [...pins, { asset_id: a.id, asset_version: a.current_version }]
                            : pins.filter((p) => p.asset_id !== a.id),
                        )
                      }
                    />
                    <code className="truncate">{a.code}</code>
                    <span className="text-muted-foreground">v{pin?.asset_version ?? a.current_version}</span>
                  </label>
                );
              })}
            {assets.error && <ErrorState error={assets.error} />}
          </fieldset>
        </div>
        <div className="@container min-h-52 min-w-0 rounded-xl border border-dashed p-4">
          {preview.isPending ? (
            <Loading />
          ) : preview.isError ? (
            <ErrorState error={preview.error} />
          ) : preview.data ? (
            <PageTree node={preview.data.root} />
          ) : (
            <div className="grid h-full place-items-center">
              <Button variant="outline" onClick={() => preview.mutate()}>
                {zh ? '预览页面' : 'Preview page'}
              </Button>
            </div>
          )}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {item && (
          <>
            <select
              className={select}
              aria-label={zh ? '历史版本' : 'History'}
              value={revision}
              onChange={(e) => setRevision(Number(e.target.value))}
            >
              {versions.data?.map((v) => (
                <option key={v.version} value={v.version}>
                  v{v.version} · {new Date(v.created_at * 1000).toLocaleString()}
                </option>
              ))}
            </select>
            <Button
              variant="outline"
              disabled={save.isPending || revision === item.published}
              onClick={() => save.mutate('rollback')}
            >
              {zh ? '发布此版本' : 'Publish revision'}
            </Button>
            {manage && <Confirm title={t('common.delete') + ' ' + item.title} onConfirm={() => save.mutate('delete')}>
              <Button aria-label={t('common.delete')} variant="ghost" size="icon">
                <Trash2 />
              </Button>
            </Confirm>}
          </>
        )}
        <Button
          variant="outline"
          className="ml-auto"
          onClick={() => preview.mutate()}
          disabled={!source || preview.isPending}
        >
          {zh ? '预览' : 'Preview'}
        </Button>
        <Button
          variant="outline"
          onClick={() => save.mutate('save')}
          disabled={!name || !title || !source || save.isPending}
        >
          {zh ? '保存草稿' : 'Save draft'}
        </Button>
        <Button onClick={() => save.mutate('publish')} disabled={!name || !title || !source || save.isPending}>
          {zh ? '发布' : 'Publish'}
        </Button>
      </div>
      {(save.error || upload.error || versions.error) && (
        <ErrorState error={save.error || upload.error || versions.error} />
      )}
    </div>
  );
}

import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, CircleHelp, FileCode2, Plus, RefreshCw, Trash2, Upload } from 'lucide-react';
import { api, apiData, downloadFile } from '@/api/client';
import type { components } from '@/api/schema';
import { useAssets } from '@/services/assets';
import { useLocale, useT } from '@/lib/i18n';
import { navigate, workspaceHref } from '@/lib/workspace';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { AccessLabel, ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { useFilterPeople } from '@/services/users';
import type { Grant } from '@/services/permissions';
import { PageTree } from '@/components/PageTree';

type DTO = components['schemas'];
type Page = DTO['Page'];
const href = (name = '') => workspaceHref('/pages' + (name ? '/' + name : ''));
const select = 'rounded-md border bg-background px-2 py-1.5 text-sm';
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

export function Pages({ name, me }: { name?: string; me: DTO['User'] }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState(false);
  const list = useQuery({ queryKey: ['pages'], queryFn: ({ signal }) => apiData(api.GET('/api/pages', { signal })) });
  const item = list.data?.find((p) => p.name === name);
  const { names } = useFilterPeople(me);
  const manage = !!item && (item.owner === me.id || me.role === 'admin');
  const canEdit = manage || item?.access_role === 'editor';
  const canReadSource = canEdit || item?.access_role === 'user';
  const showSource = adding || (canEdit && !item.published) || (canReadSource && editing);
  const head = useQuery({
    queryKey: ['pages', name, canEdit ? 'source' : 'published-source', item?.version],
    enabled: !!name && showSource,
    queryFn: ({ signal }) =>
      apiData(api.GET('/api/pages/{name}/source', { params: { path: { name: name! } }, signal })),
  });
  return (
    <>
      <header className="workspace-pane-header">
        {(name || adding) && (
          <Button
            size="icon"
            variant="ghost"
            aria-label={t('nav.pages')}
            onClick={() => {
              setAdding(false);
              navigate(href());
            }}
          >
            <ArrowLeft />
          </Button>
        )}
        <h1 className="min-w-0 flex-1 truncate font-semibold">{item?.title || t('nav.pages')}</h1>
        <a
          title={zh ? '页面帮助' : 'Page help'}
          href={workspaceHref('/settings/design/page')}
          className="p-2 text-muted-foreground"
        >
          <CircleHelp className="size-4" />
        </a>
        {!name && !adding && (
          <Button size="sm" onClick={() => setAdding(true)}>
            <Plus />
            {zh ? '新建页面' : 'New page'}
          </Button>
        )}
        {item && (manage
          ? <ResourceAccess kind="pages" owner={item.owner} resource={{ ...item, id: item.name }} names={names} />
          : <span className="text-xs text-muted-foreground"><RoleLabel resource={item} /></span>)}
        {canReadSource && item && !!item.published && (
          <Button variant="outline" size="sm" onClick={() => setEditing(!editing)}>
            <FileCode2 />
            {editing ? (zh ? '查看发布版' : 'View published') : canEdit ? (zh ? '编辑 JSX' : 'Edit JSX') : (zh ? '查看 JSX' : 'View JSX')}
          </Button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-auto bg-muted/20 p-4 sm:p-6">
        {list.isPending ? (
          <Loading />
        ) : list.isError ? (
          <ErrorState error={list.error} />
        ) : showSource ? (
          name && !head.data ? (
            head.isError ? (
              <ErrorState error={head.error} />
            ) : (
              <Loading />
            )
          ) : item && !canEdit ? (
            <pre className="mx-auto max-w-6xl overflow-x-auto rounded-lg border bg-background p-4 text-sm">{head.data?.source}</pre>
          ) : (
            <Editor
              key={`${item?.name ?? 'new'}-${item?.version ?? 0}`}
              owner={me.id}
              names={names}
              manage={manage}
              item={item}
              head={head.data}
              onSaved={(p) => {
                setAdding(false);
                setEditing(!p.published);
                navigate(href(p.name));
              }}
            />
          )
        ) : item ? (
          <Published item={item} />
        ) : name ? (
          <p>{zh ? '页面不存在或不可见' : 'Page unavailable'}</p>
        ) : (
          <div className="mx-auto max-w-6xl">
            {list.data.length === 0 && (
              <div className="mx-auto mt-20 grid max-w-lg justify-items-center gap-3 text-center">
                <FileCode2 className="size-8 text-muted-foreground" />
                <h2 className="text-lg font-semibold">{zh ? '创建第一个数据页面' : 'Create your first dashboard'}</h2>
                <p className="text-sm text-muted-foreground">
                  {zh ? '从设备监控示例开始，或上传 JSX 文件。' : 'Start with device metrics or upload JSX.'}
                </p>
                <Button onClick={() => setAdding(true)}>{zh ? '打开编辑器' : 'Open editor'}</Button>
              </div>
            )}
            <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
              {list.data.map((p) => (
                <a
                  key={p.name}
                  href={href(p.name)}
                  className="grid min-w-0 gap-3 rounded-xl border bg-background p-5 hover:border-foreground/40"
                >
                  <h2 className="truncate font-semibold">{p.title}</h2>
                  <div className="flex gap-2 text-xs text-muted-foreground">
                    <span className="min-w-0 flex-1 truncate">{p.name}</span>
                    <AccessLabel resource={p} /> ·{' '}
                    {p.published ? 'v' + p.published : zh ? '草稿' : 'Draft'}
                  </div>
                </a>
              ))}
            </div>
          </div>
        )}
      </div>
    </>
  );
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
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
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

function Editor({ item, head, owner, names, manage, onSaved }: { owner: string; names: Map<string, string>; manage: boolean; item?: Page; head?: DTO['PageSource']; onSaved: (item: Page) => void }) {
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
        : apiData(api.POST('/api/pages', { body }));
    },
    onSuccess: async (p) => {
      await qc.invalidateQueries({ queryKey: ['pages'] });
      if (p) onSaved(p);
      else navigate(href());
    },
  });
  return (
    <div className="grid min-w-0 gap-4">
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
        <label className="ml-auto flex cursor-pointer items-center gap-2 rounded-md border bg-background px-3 py-2 text-sm">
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
      <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(360px,2fr)_minmax(0,3fr)]">
        <div className="grid min-w-0 content-start gap-3">
          <textarea
            spellCheck={false}
            className="min-h-80 w-full rounded-xl border bg-background p-4 font-mono text-[13px] leading-6 xl:min-h-[48vh]"
            aria-label="JSX"
            value={source}
            onChange={(e) => setSource(e.target.value)}
          />
          <fieldset className="grid gap-2 rounded-xl border bg-background p-4 text-sm">
            <legend className="px-1 font-semibold">{zh ? '数据源' : 'Data sources'}</legend>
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

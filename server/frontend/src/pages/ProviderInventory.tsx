import { useId, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Box, ChevronRight, ExternalLink, RefreshCw, Server } from 'lucide-react';
import { useCreateDevice } from '@/services/devices';
import { CopyBlock, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useLocale, useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { nodeHref, useWorkspaceID, workspaceHref } from '@/lib/workspace';
import { importSelected, refreshInventory, useInventory, type Adapter, type Candidate, type Provider } from '@/services/providers';

export function ProviderInventory({ adapter, provider, category, importing = false, onSetup }: {
  adapter?: Adapter; provider: Provider; category?: string; importing?: boolean; onSetup?: (id: string, command: string) => void;
}) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const ns = useWorkspaceID();
  const client = useQueryClient();
  const name = provider.metadata.name;
  const query = useInventory(provider);
  const [region, setRegion] = useState('');
  const [kind, setKind] = useState('');
  const [search, setSearch] = useState('');
  const [selected, select] = useState<string[]>([]);
  const [limit, setLimit] = useState(50);
  const [expanded, expand] = useState('');
  const regionList = useId();
  const refresh = useMutation({
    mutationKey: ['refresh-inventory', ns, name],
    mutationFn: () => refreshInventory(name, region.trim(), kind),
    onSuccess: async () => {
      // A successful refresh advances resourceVersion, which keys the saved inventory.
      await client.invalidateQueries({ queryKey: ['providers', ns] });
    },
  });
  const [install, setInstall] = useState(false);
  const [commands, setCommands] = useState<{ name: string; command: string }[]>([]);
  const [failedSetup, setFailedSetup] = useState<string[]>([]);
  const setup = useCreateDevice((id, command, name) => {
    onSetup?.(id, command);
    setCommands(prev => [...prev, { name: name || id, command }]);
  });
  const save = useMutation({
    mutationFn: (ids: string[]) => importSelected(name, { category, ids }),
    onSuccess: async result => {
      select([]);
      if (install && onSetup) {
        setCommands([]);
        setFailedSetup([]);
        for (const sn of result.addedIDs ?? []) {
          const item = query.data?.items.find(r => r.sn === sn);
          const name = item?.name ? item.name + ' · ' + item.id : item?.id || sn;
          try { await setup.mutateAsync({ targetNodeID: sn, name, access: [] }); }
          catch { setFailedSetup(prev => [...prev, name]); }
        }
      }
      await Promise.all([
        client.invalidateQueries({ queryKey: ['nodes', ns] }),
        client.invalidateQueries({ queryKey: ['provider-inventory', ns, provider.metadata.uid] }),
      ]);
    },
  });
  const inventory = query.data;
  const scopes = inventory?.scopes ?? [];
  const regions = [...new Set([...(provider.spec.regions ?? []), ...scopes.map(s => s.region)])].sort();
  const failed = scopes.filter(s => s.failed);
  const busy = refresh.isPending || save.isPending;
  const rows = (inventory?.items ?? []).filter(r =>
    (!region.trim() || r.region === region.trim()) && (!kind || r.type === kind) &&
    [r.name, r.id, r.zone, r.privateIP, r.publicIP, r.model, r.nodeName].join(' ').toLowerCase().includes(search.trim().toLowerCase()));
  const ids = rows.filter(r => selected.includes(r.sn)).map(r => r.sn);
  const reset = () => { select([]); setLimit(50); expand(''); save.reset(); };
  const toggle = (sn: string) => select(prev => prev.includes(sn) ? prev.filter(id => id !== sn) : [...prev, sn]);
  const refreshLabel = zh ? '刷新资源' : 'Refresh resources';
  const allRegions = zh ? '全部区域' : 'All regions';
  const label = (type: Candidate['type']) => t(type === 'machine' ? 'nodes.machine' : 'nodes.container');
  const selectClass = 'h-9 min-w-0 rounded-md border bg-background px-2';
  return <section className="min-w-0 space-y-3 text-sm">
    <header className="flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 className="font-semibold">{zh ? '资源清单' : 'Resource inventory'} · {rows.length}</h2>
        <p className="mt-1 text-xs text-muted-foreground">{inventory?.fetchedAt
          ? (zh ? '最近盘点 ' : 'Last scan ') + fmtTime(inventory.fetchedAt)
          : (zh ? '仅手动刷新时访问供应商' : 'Provider access only on manual refresh')}</p>
      </div>
      {importing ? <a className="inline-flex items-center gap-1 text-muted-foreground hover:underline" href={workspaceHref('/settings/providers/' + name)}>
        {zh ? '前往供应商设置' : 'Provider settings'}<ExternalLink className="size-3.5" /></a> :
        <Button size="sm" variant="outline" disabled={busy || !adapter?.status.available} onClick={() => { reset(); refresh.mutate(); }}>
          <RefreshCw className={refresh.isPending ? 'animate-spin' : ''} />{refresh.isPending ? (zh ? '盘点中…' : 'Refreshing…') : refreshLabel}
        </Button>}
    </header>
    {query.isPending && <Loading />}
    {(query.error || refresh.error || save.error) && <ErrorState error={query.error || refresh.error || save.error} />}
    {inventory && <>
      <fieldset disabled={busy} className="flex min-w-0 flex-wrap items-center gap-2">
        {provider.spec.type !== 'local' && (!importing && !provider.spec.regions?.length ? <>
          <Input type="search" list={regionList} placeholder={allRegions} aria-label={zh ? '区域' : 'Region'} className="w-40 min-w-0 flex-auto"
            value={region} onChange={e => { reset(); setRegion(e.target.value); }} />
          <datalist id={regionList}>{regions.map(r => <option key={r} value={r} />)}</datalist>
        </> : <select aria-label={zh ? '区域' : 'Region'} className={selectClass} value={region} onChange={e => { reset(); setRegion(e.target.value); }}>
          <option value="">{allRegions}</option>{regions.map(r => <option key={r}>{r}</option>)}
        </select>)}
        {provider.spec.type !== 'local' && <select className={selectClass} aria-label={zh ? '类型' : 'Type'} value={kind} onChange={e => { reset(); setKind(e.target.value); }}>
          <option value="">{zh ? '全部类型' : 'All types'}</option>
          {(['machine', 'container'] as const).filter(type => adapter?.spec.resources[type]?.includes('list') || scopes.some(s => s.type === type))
            .map(type => <option key={type} value={type}>{label(type)}</option>)}
        </select>}
        <Input type="search" className="w-52 min-w-0 flex-auto" placeholder={zh ? '搜索名称、资源 ID 或 IP' : 'Search name, ID or IP'} value={search}
          onChange={e => { reset(); setSearch(e.target.value); }} />
      </fieldset>
      {!!failed.length && <details className="rounded-lg border p-3 text-muted-foreground">
        <summary className="cursor-pointer">{zh ? '部分区域或类型刷新失败，保留上次成功的记录' : 'Some scans failed. Previous results retained.'} · {failed.length}</summary>
        {failed.map(s => <p key={s.region + s.type}>{s.region} · {label(s.type)} · {s.fetchedAt ? fmtTime(s.fetchedAt) : '—'}</p>)}
      </details>}
      {save.data && <p role="status">{zh ? '新增 ' + save.data.added + '，更新 ' + save.data.updated + '，跳过 ' + save.data.skipped
        : 'Added ' + save.data.added + ', updated ' + save.data.updated + ', skipped ' + save.data.skipped}</p>}
      {importing && onSetup && !!rows.length && <label className="flex items-center gap-2">
        <input type="checkbox" disabled={busy} checked={install} onChange={e => setInstall(e.target.checked)} />
        {zh ? '为新导入的节点生成 Client 安装命令' : 'Generate Client installation commands for newly imported nodes'}
      </label>}
      {commands.length > 0 && <div className="grid min-w-0 gap-3 rounded-lg border p-3">
        <p>{zh ? '在对应节点上执行命令完成安装。命令含私钥，仅本次显示。' : 'Run each command on its target. It contains a private key and is shown once.'}</p>
        {commands.map(({ name, command }, i) => <div key={i} className="grid min-w-0 gap-1"><strong>{name}</strong><CopyBlock text={command} copyLabel={t('devices.copySetup')} /></div>)}
      </div>}
      {!!failedSetup.length && <p role="alert">{zh ? '请前往节点详情重新登记 Client' : 'Retry registration in node details'} · {failedSetup.join(', ')}</p>}
      {importing && !!rows.length && <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs text-muted-foreground">{zh ? '按清单导入为观察节点，移除节点不会删除原资源。' : 'Imports are read-only. Removing nodes keeps the original resources.'}</span>
        <Button size="sm" disabled={busy || !ids.length} onClick={() => save.mutate(ids)}>{zh ? '导入所选' : 'Import selected'} · {ids.length}</Button>
      </div>}
      {!rows.length ? <p className="rounded-xl border px-4 py-10 text-center text-muted-foreground">
        {inventory.fetchedAt ? (zh ? '没有匹配的资源' : 'No matching resources') : importing
          ? (zh ? '暂未盘点，请在供应商设置中刷新资源。' : 'Refresh resources in provider settings first.')
          : (zh ? '暂未盘点。点击「刷新资源」获取清单。' : 'Select Refresh resources to scan the provider.')}
      </p> : <div className={'divide-y rounded-xl border ' + (importing ? 'max-h-[45dvh] overflow-y-auto' : '')}>
        {rows.slice(0, limit).map(r => {
          const open = expanded === r.sn;
          const scope = scopes.find(s => s.region === r.region && s.type === r.type);
          const Icon = r.type === 'machine' ? Server : Box;
          return <div key={r.sn}>
            <div className="flex items-center gap-3 px-3 hover:bg-muted/50">
              {importing && <input type="checkbox" aria-label={r.name || r.id} disabled={busy || ids.length >= 500 && !selected.includes(r.sn)}
                checked={selected.includes(r.sn)} onChange={() => toggle(r.sn)} />}
              <button type="button" aria-expanded={open} onClick={() => expand(open ? '' : r.sn)}
                className="flex min-w-0 flex-1 items-center gap-3 py-3 text-left">
                <Icon className="size-4 shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{r.name || r.id}</span>
                  <span className="block truncate text-xs text-muted-foreground">{label(r.type)} · {r.region} {r.name !== r.id && '· ' + r.id}</span>
                </span>
                <span className="flex shrink-0 flex-wrap items-center gap-2">
                  {r.imported && <span className="hidden text-xs text-muted-foreground sm:inline">{zh ? '已导入' : 'Imported'}</span>}
                  <StatusBadge tone={r.phase === 'Running' ? 'ok' : 'muted'}>{r.phase}</StatusBadge>
                </span>
                <ChevronRight className={'size-4 shrink-0 text-muted-foreground ' + (open ? 'rotate-90' : '')} />
              </button>
            </div>
            {open && <div className="grid gap-3 bg-muted/30 p-4 sm:grid-cols-2">
              {[[zh ? '资源 ID' : 'Resource ID', r.id], [zh ? '区域 / 可用区' : 'Region / zone', r.zone || r.scope],
                [provider.spec.type === 'local' ? (zh ? '镜像' : 'Image') : (zh ? '规格' : 'Model'), r.model], [zh ? '内网 IP' : 'Private IP', r.privateIP], [zh ? '公网 IP' : 'Public IP', r.publicIP],
                ['SN', r.sn], [zh ? '采集时间' : 'Collected', scope?.fetchedAt && fmtTime(scope.fetchedAt)]].map(([key, value]) =>
                value ? <div key={key} className="min-w-0 break-all"><p className="mb-1 text-xs text-muted-foreground">{key}</p>{value}</div> : null)}
              {r.nodeName && <a className="break-all underline" href={nodeHref({ id: r.nodeName, viewKey: '' })}>{zh ? '查看节点' : 'Open node'} · {r.nodeName}</a>}
            </div>}
          </div>;
        })}
        {rows.length > limit && <Button variant="ghost" className="w-full" onClick={() => setLimit(limit + 50)}>{zh ? '显示更多' : 'Show more'}</Button>}
      </div>}
    </>}
  </section>;
}

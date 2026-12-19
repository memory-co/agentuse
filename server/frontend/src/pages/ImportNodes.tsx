import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { CloudDownload } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useLocale, useT } from '@/lib/i18n';
import { useWorkspaceID, workspaceHref } from '@/lib/workspace';
import { discover, importSelected, useProviders, type Candidate } from '@/services/providers';

export function ImportNodes({ category, compact }: { category?: string; compact: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  return <>
    <Button size={compact ? 'icon-sm' : 'sm'} variant="outline" title={t('providers.import')} aria-label={t('providers.import')} onClick={() => setOpen(true)}>
      <CloudDownload />{!compact && t('providers.import')}
    </Button>
    {open && <Dialog open onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{t('providers.import')}</DialogTitle></DialogHeader>
        <Inventory category={category} close={() => setOpen(false)} />
      </DialogContent>
    </Dialog>}
  </>;
}

function Inventory({ category, close }: { category?: string; close: () => void }) {
  const zh = useLocale() === 'zh';
  const client = useQueryClient();
  const ns = useWorkspaceID();
  const providers = useProviders();
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [type, setType] = useState('machine');
  const [rows, setRows] = useState<Candidate[]>();
  const [selected, select] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error>();
  const [summary, setSummary] = useState('');
  const provider = name ? providers.data?.find(p => p.metadata.name === name) : providers.data?.[0];
  const scope = region || provider?.spec.regions[0] || '';
  function reset() { setRows(undefined); select([]); setError(undefined); }
  async function request(save: boolean) {
    if (!provider) return;
    const ref = provider.metadata.name;
    const params = { type, region: scope };
    setBusy(true);
    setError(undefined);
    try {
      if (save) {
        const r = await importSelected(ref, { ...params, category, ids: selected });
        setSummary(zh ? '新增 ' + r.added + '，更新 ' + r.updated + '，跳过 ' + r.skipped
          : 'Added ' + r.added + ', updated ' + r.updated + ', skipped ' + r.skipped);
        await client.invalidateQueries({ queryKey: ['nodes', ns] });
      } else {
        reset();
        setRows(await discover(ref, params));
      }
    } catch (e) { setError(e as Error); }
    finally { setBusy(false); }
  }
  if (summary) return <><p role="status">{summary}</p><Button onClick={close}>{zh ? '完成' : 'Done'}</Button></>;
  if (providers.isLoading) return <Loading />;
  if (providers.error) return <ErrorState error={providers.error} />;
  if (!providers.data?.length) return <a className="underline" href={workspaceHref('/settings/providers')}>
    {zh ? '先到设置中添加供应商' : 'Add a provider in Settings'}</a>;
  return <>
    <p className="text-sm text-muted-foreground">{zh ? '仅导入选中的资源用于观察。再次导入可刷新状态，移除节点不会删除云资源。' : 'Import selected resources for observation. Reimport to refresh. Removing a node leaves the cloud resource intact.'}</p>
    <fieldset disabled={busy} className="grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto] [&_select]:min-w-0 [&_select]:rounded-md [&_select]:border [&_select]:bg-background [&_select]:p-2">
      <select aria-label={zh ? '供应商' : 'Provider'} value={provider?.metadata.name ?? ''} onChange={e => { setName(e.target.value); setRegion(''); reset(); }}>
        {providers.data.map(p => <option key={p.metadata.uid} value={p.metadata.name}>{p.metadata.name} · {p.spec.type}</option>)}
      </select>
      <select aria-label={zh ? '区域' : 'Region'} value={scope} onChange={e => { setRegion(e.target.value); reset(); }}>
        {provider?.spec.regions.map(r => <option key={r}>{r}</option>)}
      </select>
      <select aria-label={zh ? '类型' : 'Type'} value={type} onChange={e => { setType(e.target.value); reset(); }}>
        <option value="machine">{zh ? '主机' : 'Machine'}</option><option value="container">{zh ? '容器' : 'Container'}</option>
      </select>
      <Button variant="outline" disabled={!provider || busy} onClick={() => request(false)}>{zh ? '发现资源' : 'Discover'}</Button>
    </fieldset>
    {busy && <Loading />}
    {error && <ErrorState error={error} />}
    {rows?.length === 0 && <p className="text-muted-foreground">{zh ? '该区域没有匹配的资源' : 'No matching resources in this region'}</p>}
    {!!rows?.length && <>
      <div className="max-h-[40dvh] divide-y overflow-y-auto rounded-lg border">
        {rows.map(r => <label key={r.sn} className="flex cursor-pointer items-center gap-3 p-3 hover:bg-muted">
          <input type="checkbox" checked={selected.includes(r.sn)} disabled={busy || selected.length >= 500 && !selected.includes(r.sn)}
            onChange={e => select(e.target.checked ? [...selected, r.sn] : selected.filter(id => id !== r.sn))} />
          <span className="min-w-0 flex-1 break-all">{r.name || r.id}
            <span className="block text-xs text-muted-foreground">{r.scope} {r.name !== r.id && r.id}</span>
          </span>
          <span className="text-xs text-muted-foreground">{r.imported && (zh ? '已存在 · ' : 'Existing · ')}{r.phase}</span>
        </label>)}
      </div>
      <Button disabled={busy || !selected.length} onClick={() => request(true)}>{zh ? '导入所选' : 'Import selected'} · {selected.length}</Button>
    </>}
  </>;
}

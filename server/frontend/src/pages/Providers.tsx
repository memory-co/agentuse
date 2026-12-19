import { useState, type FormEvent } from 'react';
import { Cloud, Plus, Trash2 } from 'lucide-react';
import { SplitContent } from '@/components/Catalog';
import { navigate, workspaceHref } from '@/lib/workspace';
import { ProviderInventory } from './ProviderInventory';
import { writeResource } from '@/api/client';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useLocale, useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { providerPath, useProviders, type Cloud as CloudType, type Provider } from '@/services/providers';

const clouds = { aws: 'AWS', aliyun: 'Alibaba Cloud', gcp: 'Google Cloud' };
const select = 'h-9 w-full rounded-md border bg-background px-2 text-sm';
const options = {
  aws: ['cluster', 'subnet', 'securityGroup', 'executionRole', 'cpu', 'memory'],
  aliyun: ['vSwitch', 'securityGroup', 'cpu', 'memory'],
  gcp: ['serviceAccount'],
};

const href = (name?: string) => workspaceHref('/settings/providers' + (name ? '/' + encodeURIComponent(name) : ''));

export function Providers({ selected }: { selected?: string }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const list = useProviders();
  const [editing, edit] = useState<Provider | null>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error>();
  const add = zh ? '新增供应商' : 'Add provider';
  async function run(action: () => Promise<void>, target?: string) {
    setBusy(true);
    setError(undefined);
    try { await action(); edit(undefined); if (target !== undefined) navigate(href(target)); }
    catch (e) { setError(e as Error); }
    finally { await list.refetch(); setBusy(false); }
  }
  const p = list.data?.find(item => item.metadata.name === selected);
  const name = p?.metadata.name ?? '';
  const sidebar = <>
    <header className="workspace-pane-header sticky top-0 z-10 justify-between bg-background">
      <h1 className="flex items-center gap-2"><Cloud className="size-4 text-muted-foreground" />{t('providers.title')}</h1>
      <Button size="sm" disabled={busy} onClick={() => { setError(undefined); edit(null); }}><Plus />{add}</Button>
    </header>
    {list.isLoading && <Loading />}
    {list.error && <ErrorState error={list.error} />}
    {list.data?.length === 0 && <p className="p-5 text-sm text-muted-foreground">{zh ? '尚未添加供应商' : 'No providers yet'}</p>}
    <div className="divide-y">
      {list.data?.map(item => {
        const ready = item.status.state === 'Ready';
        return <a key={item.metadata.uid} href={href(item.metadata.name)} aria-current={selected === item.metadata.name ? 'page' : undefined}
          className="flex items-center gap-3 px-4 py-3 hover:bg-muted/60 aria-[current=page]:bg-muted">
          <div className="min-w-0 flex-1">
            <p className="truncate font-medium">{item.metadata.name}</p>
            <p className="truncate text-xs text-muted-foreground">{clouds[item.spec.type]} · {item.spec.account}</p>
          </div>
          <StatusBadge tone={ready ? 'ok' : 'muted'}>{ready ? (zh ? '已验证' : 'Verified') : (zh ? '验证失败' : 'Failed')}</StatusBadge>
        </a>;
      })}
    </div>
  </>;
  const detail = p ? <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm sm:p-6">
    <div className="mb-5 flex flex-wrap items-center gap-3 border-b pb-5">
      <div className="min-w-0 flex-1 basis-60 space-y-1 [overflow-wrap:anywhere]">
        <strong>{clouds[p.spec.type]} · {p.spec.account}</strong>
        <p className="text-xs text-muted-foreground">{p.spec.manage ? (zh ? '允许创建容器' : 'Container creation enabled') : (zh ? '仅发现' : 'Discovery only')}
          {p.status.verifiedAt && ' · ' + (zh ? '验证于 ' : 'Checked ') + fmtTime(p.status.verifiedAt)}</p>
      </div>
        <div className="flex gap-1">
          <Button variant="outline" size="sm" disabled={busy} onClick={() => run(() => writeResource(providerPath(name) + '/verify', 'POST'))}>{zh ? '验证' : 'Verify'}</Button>
          <Button variant="ghost" size="sm" disabled={busy} onClick={() => { setError(undefined); edit(p); }}>{t('common.edit')}</Button>
          <Confirm title={(zh ? '删除供应商 ' : 'Delete provider ') + name + '?'} action={t('common.delete')}
            onConfirm={() => run(() => writeResource(providerPath(name), 'DELETE', { preconditions: { uid: p.metadata.uid } }), '')}>
            <Button disabled={busy} variant="ghost" size="icon-sm" aria-label={t('common.delete')} className="text-destructive"><Trash2 /></Button>
          </Confirm>
        </div>
    </div>
    {error && editing === undefined && <ErrorState error={error} />}
    <ProviderInventory key={p.metadata.uid} provider={p} />
  </div> : list.isPending ? <Loading /> : <p className="p-4">{zh ? '未找到供应商' : 'Provider not found'}</p>;
  return <>
    <SplitContent list={sidebar} detailLabel={selected} detail={selected ? detail : undefined} onClose={() => navigate(href())} />
    {editing !== undefined && <Dialog open onOpenChange={open => { if (!open && !busy) { edit(undefined); setError(undefined); } }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader><DialogTitle>{editing ? t('common.edit') + ' · ' + editing.metadata.name : add}</DialogTitle></DialogHeader>
        <ProviderForm provider={editing} busy={busy} run={run} />
        {error && <ErrorState error={error} />}
      </DialogContent>
    </Dialog>}
  </>;
}

function ProviderForm({ provider, busy, run }: { provider: Provider | null; busy: boolean; run: (action: () => Promise<void>, target?: string) => void }) {
  const zh = useLocale() === 'zh';
  const old = provider?.spec;
  const [type, setType] = useState<CloudType>(old?.type ?? 'aws');
  const [auth, setAuth] = useState(old?.authType ?? 'access_key');
  const [rotate, setRotate] = useState(false);
  const [manage, setManage] = useState(!!old?.manage);
  const needSecret = auth !== 'ambient' && (rotate || auth !== old?.authType);
  // Keep secrets out of query keys, cached mutations and component state.
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const value = (key: string) => String(form.get(key) ?? '').trim();
    const config = Object.fromEntries(options[type].filter(value).map(key => [key, value(key)]));
    const credentials = needSecret ? Object.fromEntries(['accessKey', 'secretKey', 'token', 'roleArn', 'serviceAccountKey']
      .filter(value).map(k => [k === 'serviceAccountKey' ? 'serviceAccount' : k, value(k)])) : undefined;
    run(() => writeResource(provider ? providerPath(provider.metadata.name) : '/api/providers', provider ? 'PUT' : 'POST', {
      apiVersion: 'agentuse.net/v1', kind: 'Provider',
      metadata: provider ? { name: provider.metadata.name, resourceVersion: provider.metadata.resourceVersion } : { name: value('name') },
      spec: { type, account: old?.account ?? value('account'), regions: old?.regions ?? [],
        authType: auth, credentials, options: config, manage },
    }), provider?.metadata.name ?? value('name'));
  }
  return <form onSubmit={submit} autoComplete="off">
    <fieldset disabled={busy} className="grid min-w-0 gap-3 text-sm [&_label]:space-y-1">
      <div className="grid grid-cols-2 gap-3">
        <label>{zh ? '授权名称' : 'Name'}<Input name="name" disabled={!!old} required defaultValue={provider?.metadata.name} placeholder="team-prod" maxLength={63} pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" /></label>
        <label>{zh ? '云平台' : 'Cloud'}<select className={select} disabled={!!old} value={type} onChange={e => {
          setType(e.target.value as CloudType); setAuth(e.target.value === 'gcp' ? 'service_account' : 'access_key');
        }}>{Object.entries(clouds).map(([k, label]) => <option key={k} value={k}>{k === 'aliyun' && zh ? '阿里云' : label}</option>)}</select></label>
      </div>
      {(type === 'gcp' || auth === 'ambient') && <label>{type === 'gcp' ? 'Project ID' : zh ? '目标账号 ID' : 'Target account ID'}<Input name="account" disabled={!!old} required defaultValue={old?.account} /></label>}
      {old?.authType === auth && auth !== 'ambient' && <label><input type="checkbox" checked={rotate} onChange={e => setRotate(e.target.checked)} /> {zh ? '替换已保存的凭据' : 'Replace credentials'}</label>}
      {needSecret && <div key={type + auth} className="grid gap-2">
        {type === 'gcp' ? <label>Service Account JSON<textarea required name="serviceAccountKey" className="block h-28 w-full rounded-md border p-2 font-mono text-xs" spellCheck={false} /></label> : <>
          <label>Access Key ID<Input required name="accessKey" autoComplete="off" /></label>
          <label>Secret Access Key<Input type="password" autoComplete="new-password" name="secretKey" required /></label>
          {auth === 'token' && <label>Session Token<Input type="password" autoComplete="new-password" name="token" required /></label>}
          {auth === 'assume_role' && <label>Role ARN<Input name="roleArn" required /></label>}
        </>}
      </div>}
      <details className="space-y-3" open={!!old?.manage || auth !== (type === 'gcp' ? 'service_account' : 'access_key')}>
        <summary className="cursor-pointer text-muted-foreground">{zh ? '高级设置' : 'Advanced settings'}</summary>
      <label>{zh ? '授权方式' : 'Authorization'}<select className={select} value={auth} onChange={e => setAuth(e.target.value)}>
        {type === 'gcp' ? <option value="service_account">Service Account</option> : <>
          <option value="access_key">Access Key</option><option value="token">STS Token</option><option value="assume_role">Assume Role</option></>}
        <option value="ambient">{zh ? 'Server 云身份（需预授权）' : 'Server identity (requires operator grant)'}</option>
      </select></label>
      <label><input type="checkbox" checked={manage} onChange={e => setManage(e.target.checked)} /> {zh ? '允许创建和管理新容器（导入的资源仍为只读）' : 'Allow managed containers (imports stay read-only)'}</label>
      <div key={type} className="grid grid-cols-2 gap-2">
        {options[type].filter(k => manage || k === 'cluster').map(k =>
          <label key={k}>{k}<Input name={k} defaultValue={old?.options?.[k]} required={manage && !['cpu', 'memory'].includes(k)} /></label>)}
      </div>
      </details>
      <Button type="submit">{busy ? (zh ? '验证中…' : 'Verifying…') : (zh ? '验证并保存' : 'Verify and save')}</Button>
    </fieldset>
  </form>;
}

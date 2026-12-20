import { useState, type FormEvent } from 'react';
import { Cloud, Plus, Trash2 } from 'lucide-react';
import { SplitContent } from '@/components/Catalog';
import { navigate, useWorkspaceID, workspaceHref } from '@/lib/workspace';
import { ProviderInventory } from './ProviderInventory';
import { writeResource } from '@/api/client';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useLocale, useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { providerPath, useProviders, useAdapters, type Adapter, type Provider } from '@/services/providers';

const labels: Record<string, string> = {
  access_key: 'Access Key', token: 'STS Token', assume_role: 'Assume Role', service_account: 'Service Account',
  accessKey: 'Access Key ID', secretKey: 'Secret Access Key', roleArn: 'Role ARN', serviceAccount: 'Service Account JSON',
};
function displayName(type: string, name: string, zh: boolean) {
  if (zh && type === 'local') return '本地 Docker';
  if (zh && type === 'aliyun') return '阿里云';
  return name;
}
const select = 'h-9 w-full rounded-md border bg-background px-2 text-sm';
const href = (name?: string) => workspaceHref('/settings/providers' + (name ? '/' + encodeURIComponent(name) : ''));

export function Providers({ selected }: { selected?: string }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const list = useProviders();
  const catalog = useAdapters();
  const adapters = catalog.data ?? [];
  const cloud = (type: string) => displayName(type, adapters.find(a => a.spec.name === type)?.spec.displayName ?? type, zh);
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
  const current = adapters.find(a => a.spec.name === p?.spec.type);
  const name = p?.metadata.name ?? '';
  const sidebar = <>
    <header className="workspace-pane-header sticky top-0 z-10 justify-between bg-background">
      <h1 className="flex items-center gap-2"><Cloud className="size-4 text-muted-foreground" />{t('providers.title')}</h1>
      <Button size="sm" disabled={busy || !adapters.length} onClick={() => { setError(undefined); edit(null); }}><Plus />{add}</Button>
    </header>
    {(list.isLoading || catalog.isLoading) && <Loading />}
    {catalog.error && <ErrorState error={catalog.error} />}
    {list.error && <ErrorState error={list.error} />}
    {list.data?.length === 0 && <p className="p-5 text-sm text-muted-foreground">{zh ? '尚未添加供应商' : 'No providers yet'}</p>}
    <div className="divide-y">
      {list.data?.map(item => {
        const ready = item.status.state === 'Ready';
        return <a key={item.metadata.uid} href={href(item.metadata.name)} aria-current={selected === item.metadata.name ? 'page' : undefined}
          className="flex items-center gap-3 px-4 py-3 hover:bg-muted/60 aria-[current=page]:bg-muted">
          <div className="min-w-0 flex-1">
            <p className="truncate font-medium">{item.metadata.name}</p>
            <p className="truncate text-xs text-muted-foreground">{cloud(item.spec.type)} · {item.spec.account}</p>
          </div>
          <StatusBadge tone={ready ? 'ok' : 'muted'}>{ready ? (zh ? '已验证' : 'Verified') : (zh ? '验证失败' : 'Failed')}</StatusBadge>
        </a>;
      })}
    </div>
  </>;
  const detail = p ? <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm sm:p-6">
    <div className="mb-5 flex flex-wrap items-center gap-3 border-b pb-5">
      <div className="min-w-0 flex-1 basis-60 space-y-1 [overflow-wrap:anywhere]">
        <strong>{cloud(p.spec.type)} · {p.spec.account}</strong>
        <p className="text-xs text-muted-foreground">{p.spec.manage ? (zh ? '允许创建容器' : 'Container creation enabled') : (zh ? '仅发现' : 'Discovery only')}
          {p.status.verifiedAt && ' · ' + (zh ? '验证于 ' : 'Checked ') + fmtTime(p.status.verifiedAt)}</p>
      </div>
        <div className="flex gap-1">
          <Button variant="outline" size="sm" disabled={busy || !current?.status.available} onClick={() => run(() => writeResource(providerPath(name) + '/verify', 'POST'))}>{zh ? '验证' : 'Verify'}</Button>
          <Button variant="ghost" size="sm" disabled={busy || !current} onClick={() => { setError(undefined); edit(p); }}>{t('common.edit')}</Button>
          <Confirm title={(zh ? '删除供应商 ' : 'Delete provider ') + name + '?'} action={t('common.delete')}
            onConfirm={() => run(() => writeResource(providerPath(name), 'DELETE', { preconditions: { uid: p.metadata.uid } }), '')}>
            <Button disabled={busy} variant="ghost" size="icon-sm" aria-label={t('common.delete')} className="text-destructive"><Trash2 /></Button>
          </Confirm>
        </div>
    </div>
    {error && editing === undefined && <ErrorState error={error} />}
    {current && <AdapterStatus adapter={current} />}
    <ProviderInventory adapter={current} key={p.metadata.uid} provider={p} />
  </div> : list.isPending ? <Loading /> : <p className="p-4">{zh ? '未找到供应商' : 'Provider not found'}</p>;
  return <>
    <SplitContent list={sidebar} detailLabel={selected} detail={selected ? detail : undefined} onClose={() => navigate(href())} />
    {editing !== undefined && <Dialog open onOpenChange={open => { if (!open && !busy) { edit(undefined); setError(undefined); } }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader><DialogTitle>{editing ? t('common.edit') + ' · ' + editing.metadata.name : add}</DialogTitle></DialogHeader>
        {adapters.length > 0 && <ProviderForm adapters={adapters} provider={editing} busy={busy} run={run} />}
        {error && <ErrorState error={error} />}
      </DialogContent>
    </Dialog>}
  </>;
}

function AdapterStatus({ adapter }: { adapter: Adapter }) {
  const zh = useLocale() === 'zh';
  if (adapter.status.available) return null;
  return <p role="alert" className="mb-3 rounded-md bg-muted px-3 py-2 text-sm">
    {zh ? 'Server 缺少运行工具，请安装后再验证或刷新资源。' : 'Install the missing tools on Server before verifying or refreshing.'}
    {' '}{adapter.status.missing?.join(', ')}
  </p>;
}

function ProviderForm({ adapters, provider, busy, run }: { adapters: Adapter[]; provider: Provider | null; busy: boolean; run: (action: () => Promise<void>, target?: string) => void }) {
  const zh = useLocale() === 'zh';
  const ns = useWorkspaceID();
  const old = provider?.spec;
  const [type, setType] = useState(old?.type ?? (adapters.find(a => a.status.available) ?? adapters[0]).spec.name);
  const adapter = adapters.find(a => a.spec.name === type);
  const [auth, setAuth] = useState(old?.authType ?? adapter?.spec.authTypes[0].name ?? '');
  const [rotate, setRotate] = useState(false);
  const [manage, setManage] = useState(!!old?.manage);
  if (!adapter) return <p role="alert">{zh ? '找不到对应的云适配器。' : 'Cloud adapter unavailable.'}</p>;
  const { options, authTypes, accountRequired, resources } = adapter.spec;
  const fields = authTypes.find(a => a.name === auth)?.fields ?? [];
  const local = type === 'local';
  const needSecret = fields.length > 0 && (rotate || auth !== old?.authType);
  const manageOption = resources.container?.includes('apply') && <label><input type="checkbox" checked={manage} onChange={e => setManage(e.target.checked)} /> {zh ? '允许创建和管理新容器（导入的资源仍为只读）' : 'Allow managed containers (imports stay read-only)'}</label>;
  // Keep secrets out of query keys, cached mutations and component state.
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const value = (key: string) => String(form.get(key) ?? '').trim();
    const config = Object.fromEntries(options.filter(o => value(o.name)).map(o => [o.name, value(o.name)]));
    const credentials = needSecret ? Object.fromEntries(fields.map(k => [k, value('credential.' + k)])) : undefined;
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
        <label>{zh ? '平台' : 'Platform'}<select className={select} disabled={!!old} value={type} onChange={e => {
          const next = adapters.find(a => a.spec.name === e.target.value)!;
          setType(next.spec.name); setAuth(next.spec.authTypes[0].name); setManage(false);
        }}>{adapters.map(({ spec }) => <option key={spec.name} value={spec.name}>{displayName(spec.name, spec.displayName, zh)}</option>)}</select></label>
      </div>
      <AdapterStatus adapter={adapter} />
      {(accountRequired || auth === 'ambient') && <label>{accountRequired ? 'Project ID' : zh ? '目标账号 ID' : 'Target account ID'}<Input name="account" disabled={!!old} required defaultValue={old?.account} /></label>}
      {local && <p className="break-words text-muted-foreground">
        {zh ? '使用 Server 本机的 Docker，无需密钥。请确保 Server 可访问 Docker 套接字，并在 AGENTUSE_PROVIDER_AMBIENT 中授权 ' :
          'Uses Docker on Server without keys. Grant Server access to the Docker socket and include this entry in AGENTUSE_PROVIDER_AMBIENT '}
        <code>{ns}/local/docker</code>
      </p>}
      {old?.authType === auth && fields.length > 0 && <label><input type="checkbox" checked={rotate} onChange={e => setRotate(e.target.checked)} /> {zh ? '替换已保存的凭据' : 'Replace credentials'}</label>}
      {needSecret && <div key={type + auth} className="grid gap-2">
        {fields.map(field => <label key={field}>{field === 'token' ? 'Session Token' : labels[field] ?? field}
          {field === 'serviceAccount' ? <textarea required name={'credential.' + field} className="block h-28 w-full rounded-md border p-2 font-mono text-xs" spellCheck={false} /> :
            <Input name={'credential.' + field} type={['accessKey', 'roleArn'].includes(field) ? 'text' : 'password'} autoComplete="new-password" required />}
        </label>)}
      </div>}
      {local ? manageOption : <details className="space-y-3" open={!!old?.manage || auth !== authTypes[0].name}>
        <summary className="cursor-pointer text-muted-foreground">{zh ? '高级设置' : 'Advanced settings'}</summary>
        {authTypes.length > 1 && <label>{zh ? '授权方式' : 'Authorization'}<select className={select} value={auth} onChange={e => setAuth(e.target.value)}>
          {authTypes.map(({ name }) => <option key={name} value={name}>{name === 'ambient' ?
            (zh ? 'Server 云身份（需预授权）' : 'Server identity (requires operator grant)') : labels[name] ?? name}</option>)}
        </select></label>}
        {manageOption}
        <div key={type} className="grid grid-cols-2 gap-2">
          {options.filter(o => manage || o.discovery).map(o =>
            <label key={o.name}>{o.name}<Input name={o.name} defaultValue={old?.options?.[o.name]} required={manage && o.required} /></label>)}
        </div>
      </details>}
      <Button type="submit" disabled={!adapter.status.available}>{busy ? (zh ? '验证中…' : 'Verifying…') : (zh ? '验证并保存' : 'Verify and save')}</Button>
    </fieldset>
  </form>;
}

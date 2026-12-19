import { useState, type FormEvent } from 'react';
import { Cloud, Plus, Trash2 } from 'lucide-react';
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

export function Providers() {
  const zh = useLocale() === 'zh';
  const t = useT();
  const list = useProviders();
  const [editing, edit] = useState<Provider | null>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error>();
  const add = zh ? '添加供应商' : 'Add provider';
  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(undefined);
    try { await action(); edit(undefined); }
    catch (e) { setError(e as Error); }
    finally { await list.refetch(); setBusy(false); }
  }
  return <section className="space-y-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="text-muted-foreground">{zh ? '为当前空间登记云账号授权，保存后可在节点页选择资源导入。' : 'Connect a cloud account to import resources from Nodes.'}</p>
      <Button size="sm" disabled={busy} onClick={() => { setError(undefined); edit(null); }}><Plus />{add}</Button>
    </div>
    {list.isLoading && <Loading />}
    {list.error && <ErrorState error={list.error} />}
    {error && editing === undefined && <ErrorState error={error} />}
    {list.data?.length === 0 && <p className="rounded-xl border p-8 text-center text-muted-foreground">{zh ? '尚未添加供应商' : 'No providers yet'}</p>}
    {list.data?.map(p => {
      const name = p.metadata.name;
      const ready = p.status.state === 'Ready';
      return <div key={p.metadata.uid} className="flex flex-wrap items-center gap-3 rounded-xl border p-4">
        <Cloud className="size-5 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-1 break-words">
          <div className="flex flex-wrap items-center gap-2 font-medium">{name}
            <StatusBadge tone={ready ? 'ok' : 'muted'}>{ready ? (zh ? '已验证' : 'Verified') : (zh ? '验证失败' : 'Failed')}</StatusBadge>
          </div>
          <p>{clouds[p.spec.type]} · {p.spec.account} · {p.spec.regions.join(', ')}</p>
          <p className="text-xs text-muted-foreground">{p.spec.manage ? (zh ? '允许创建容器' : 'Container creation enabled') : (zh ? '仅发现' : 'Discovery only')} · {p.status.verifiedAt && fmtTime(p.status.verifiedAt)}</p>
        </div>
        <div className="flex gap-1">
          <Button variant="outline" size="sm" disabled={busy} onClick={() => run(() => writeResource(providerPath(name) + '/verify', 'POST'))}>{zh ? '验证' : 'Verify'}</Button>
          <Button variant="ghost" size="sm" disabled={busy} onClick={() => { setError(undefined); edit(p); }}>{t('common.edit')}</Button>
          <Confirm title={(zh ? '删除供应商 ' : 'Delete provider ') + name + '?'} action={t('common.delete')}
            onConfirm={() => run(() => writeResource(providerPath(name), 'DELETE', { preconditions: { uid: p.metadata.uid } }))}>
            <Button disabled={busy} variant="ghost" size="icon-sm" aria-label={t('common.delete')} className="text-destructive"><Trash2 /></Button>
          </Confirm>
        </div>
      </div>;
    })}
    {editing !== undefined && <Dialog open onOpenChange={open => { if (!open && !busy) { edit(undefined); setError(undefined); } }}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader><DialogTitle>{editing ? t('common.edit') + ' · ' + editing.metadata.name : add}</DialogTitle></DialogHeader>
        <ProviderForm provider={editing} busy={busy} run={run} />
        {error && <ErrorState error={error} />}
      </DialogContent>
    </Dialog>}
  </section>;
}

function ProviderForm({ provider, busy, run }: { provider: Provider | null; busy: boolean; run: (action: () => Promise<void>) => void }) {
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
      spec: { type, account: old?.account ?? value('account'), regions: value('regions').split(/[\s,，]+/),
        authType: auth, credentials, options: config, manage },
    }));
  }
  return <form onSubmit={submit} autoComplete="off">
    <fieldset disabled={busy} className="grid min-w-0 gap-3 text-sm [&_label]:space-y-1">
      <div className="grid grid-cols-2 gap-3">
        <label>{zh ? '授权名称' : 'Name'}<Input name="name" disabled={!!old} required defaultValue={provider?.metadata.name} placeholder="team-prod" maxLength={63} pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" /></label>
        <label>{zh ? '云平台' : 'Cloud'}<select className={select} disabled={!!old} value={type} onChange={e => {
          setType(e.target.value as CloudType); setAuth(e.target.value === 'gcp' ? 'service_account' : 'access_key');
        }}>{Object.entries(clouds).map(([k, label]) => <option key={k} value={k}>{label}</option>)}</select></label>
      </div>
      <label>{type === 'gcp' ? 'Project ID' : zh ? '目标账号 ID' : 'Target account ID'}<Input name="account" disabled={!!old} required defaultValue={old?.account} /></label>
      <label>{zh ? '区域（多个用逗号分隔）' : 'Regions (comma separated)'}<Input name="regions" required defaultValue={old?.regions.join(', ')} placeholder={{ aws: 'us-east-1', gcp: 'us-central1', aliyun: 'cn-hangzhou' }[type]} /></label>
      <label>{zh ? '授权方式' : 'Authorization'}<select className={select} value={auth} onChange={e => setAuth(e.target.value)}>
        {type === 'gcp' ? <option value="service_account">Service Account</option> : <>
          <option value="access_key">Access Key</option><option value="token">STS Token</option><option value="assume_role">Assume Role</option></>}
        <option value="ambient">{zh ? 'Server 云身份（需预授权）' : 'Server identity (requires operator grant)'}</option>
      </select></label>
      {old?.authType === auth && auth !== 'ambient' && <label><input type="checkbox" checked={rotate} onChange={e => setRotate(e.target.checked)} /> {zh ? '替换已保存的凭据' : 'Replace credentials'}</label>}
      {needSecret && <div key={type + auth} className="grid gap-2">
        {type === 'gcp' ? <label>Service Account JSON<textarea required name="serviceAccountKey" className="block h-28 w-full rounded-md border p-2 font-mono text-xs" spellCheck={false} /></label> : <>
          <label>Access Key ID<Input required name="accessKey" autoComplete="off" /></label>
          <label>Secret Access Key<Input type="password" autoComplete="new-password" name="secretKey" required /></label>
          {auth === 'token' && <label>Session Token<Input type="password" autoComplete="new-password" name="token" required /></label>}
          {auth === 'assume_role' && <label>Role ARN<Input name="roleArn" required /></label>}
        </>}
      </div>}
      <label><input type="checkbox" checked={manage} onChange={e => setManage(e.target.checked)} /> {zh ? '允许创建和管理新容器（导入的资源仍为只读）' : 'Allow managed containers (imports stay read-only)'}</label>
      <div key={type} className="grid grid-cols-2 gap-2">
        {options[type].filter(k => manage || k === 'cluster').map(k =>
          <label key={k}>{k}<Input name={k} defaultValue={old?.options?.[k]} required={manage && !['cpu', 'memory'].includes(k)} /></label>)}
      </div>
      <Button type="submit">{busy ? (zh ? '验证中…' : 'Verifying…') : (zh ? '验证并保存' : 'Verify and save')}</Button>
    </fieldset>
  </form>;
}

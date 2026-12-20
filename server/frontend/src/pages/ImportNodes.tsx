import { useState, type ReactNode } from 'react';
import { ArrowLeft, ChevronRight, Cloud, MonitorSmartphone, Plus } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { useLocale, useT } from '@/lib/i18n';
import { navigate, nodeHref, workspaceHref } from '@/lib/workspace';
import { useNodes } from '@/services/nodes';
import { useAdapters, useProviders, type Provider } from '@/services/providers';
import { ProviderInventory } from './ProviderInventory';

type Props = { category?: string; admin: boolean; children: ReactNode; onSetup: (id: string, command: string) => void };

export function ImportNodes({ category, admin, children, onSetup }: Props) {
  const t = useT();
  const zh = useLocale() === 'zh';
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState<'choose' | 'local' | 'cloud'>('choose');
  const [name, setName] = useState('');
  const [create, setCreate] = useState(false);
  const list = useProviders(open && admin && step === 'cloud');
  const adapters = useAdapters(open && admin && step === 'cloud');
  const provider = list.data?.find(p => p.metadata.name === name) ?? list.data?.[0];
  const local = zh ? '自行接入' : 'Connect directly';
  const adapter = adapters.data?.find(a => a.spec.name === provider?.spec.type);
  const cloud = zh ? '使用供应商' : 'Use a provider';
  const choice = 'flex items-center gap-4 rounded-xl border p-4 text-left enabled:hover:bg-muted/60 disabled:opacity-60';
  return <Dialog open={open} onOpenChange={value => {
    if (value) { setStep('choose'); setCreate(false); setName(''); }
    setOpen(value);
  }}>
    <DialogTrigger render={<Button size="sm" />}><Plus />{t('nodes.add')}</DialogTrigger>
    {open && <DialogContent className={'max-h-[90dvh] overflow-y-auto ' + (step === 'cloud' && !create ? 'sm:max-w-3xl' : 'sm:max-w-lg')}>
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          {step !== 'choose' && <Button size="icon-sm" variant="ghost" aria-label={zh ? '返回' : 'Back'} onClick={() => setStep('choose')}><ArrowLeft /></Button>}
          {step === 'local' ? local : step === 'cloud' ? cloud : t('nodes.add')}
        </DialogTitle>
      </DialogHeader>
      {step === 'choose' ? <div className="grid gap-3">
        <button className={choice} onClick={() => setStep('local')}>
          <MonitorSmartphone className="size-5 shrink-0" /><span className="grid flex-1 gap-1">
            <strong>{local}</strong>
            <span className="text-sm text-muted-foreground">{zh ? '在已有机器或容器中运行 Client 安装命令。' : 'Run the Client installer on a machine or in a container.'}</span>
          </span><ChevronRight className="size-4" />
        </button>
        <button disabled={!admin} className={choice} onClick={() => setStep('cloud')}>
          <Cloud className="size-5 shrink-0" /><span className="grid flex-1 gap-1">
            <strong>{cloud}</strong>
            <span className="text-sm text-muted-foreground">{!admin ? (zh ? '需要管理员权限' : 'Administrator access required') :
              zh ? '导入已有云资源，或通过授权创建云容器。' : 'Import cloud resources or provision a cloud container.'}</span>
          </span><ChevronRight className="size-4" />
        </button>
      </div> : step === 'local' ? children : list.isLoading ? <Loading /> : list.error ? <ErrorState error={list.error} /> : provider ? <>
        <select className="w-full min-w-0 rounded-md border bg-background p-2" aria-label={t('providers.title')} value={provider.metadata.name}
          onChange={e => { setName(e.target.value); setCreate(false); }}>
          {list.data?.map(p => <option key={p.metadata.uid} value={p.metadata.name}>{p.metadata.name} · {p.spec.type} · {p.spec.account}</option>)}
        </select>
        <div className="grid grid-cols-2 rounded-lg bg-muted p-1">
          <Button disabled={!adapter?.status.available || !adapter.spec.resources.container?.includes('apply')} variant={create ? 'ghost' : 'outline'} aria-pressed={!create} onClick={() => setCreate(false)}>{zh ? '导入已有资源' : 'Import existing'}</Button>
          <Button disabled={!adapter?.status.available || !adapter.spec.resources.container?.includes('apply')} variant={create ? 'outline' : 'ghost'} aria-pressed={create} onClick={() => setCreate(true)}>{zh ? '创建云资源' : 'Create resource'}</Button>
        </div>
        {adapters.error && <ErrorState error={adapters.error} />}
        {adapter && !adapter.status.available && <p className="text-sm text-muted-foreground">
          {zh ? '仍可导入已保存的资源。创建云容器前请在 Server 安装' : 'Saved imports remain available. Provisioning requires these tools on Server'} {adapter.status.missing?.join(', ')}
        </p>}
        {create && adapter ? <CloudNode defaultRegion={adapter.spec.defaultRegion} key={provider.metadata.uid} provider={provider} category={category} close={() => setOpen(false)} /> :
          <ProviderInventory adapter={adapter} key={provider.metadata.uid} provider={provider} category={category} importing onSetup={onSetup} />}
      </> : <a className="underline" href={workspaceHref('/settings/providers')}>{zh ? '先到设置中新增供应商' : 'Add a provider in Settings'}</a>}
    </DialogContent>}
  </Dialog>;
}

function CloudNode({ defaultRegion, provider, category, close }: { defaultRegion: string; provider: Provider; category?: string; close: () => void }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const { write } = useNodes([], false);
  const regions = provider.spec.regions ?? [];
  if (!provider.spec.manage) return <a href={workspaceHref('/settings/providers/' + provider.metadata.name)} className="text-sm underline">
    {zh ? '当前授权仅支持导入，请先在设置中允许创建和管理云容器。' : 'Enable container management in provider settings first.'}</a>;
  return <form className="grid min-w-0 gap-3 text-sm" onSubmit={e => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const name = String(data.get('name'));
    const spec = { type: 'container', management: 'managed', category, provider: provider.spec.type, providerRef: provider.metadata.name,
      region: data.get('region'), ttlMinutes: Number(data.get('ttl')),
      containers: [{ name: 'app', image: data.get('image'), ports: [{ name: 'http', containerPort: Number(data.get('port')) }] }] };
    write.mutate({ path: '/api/nodes', body: { apiVersion: 'agentuse.net/v1', kind: 'Node', metadata: { name }, spec } },
      { onSuccess: () => { close(); navigate(nodeHref({ id: name, viewKey: '' })); } });
  }}>
    <label className="grid gap-1.5">{t('nodes.name')}<Input name="name" required maxLength={63} pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" placeholder="demo-web" /></label>
    <label className="grid gap-1.5">{zh ? '区域' : 'Region'}{regions.length ?
      <select required name="region" className="h-9 rounded-md border bg-background px-2">{regions.map(r => <option key={r}>{r}</option>)}</select> :
      <Input required name="region" placeholder={defaultRegion} />}</label>
    <label className="grid gap-1.5">{zh ? '容器镜像' : 'Container image'}<Input name="image" required placeholder="nginx:alpine" /></label>
    <div className="grid grid-cols-2 gap-3">
      <label className="grid gap-1.5">{zh ? '容器端口' : 'Container port'}<Input name="port" type="number" min={1} max={65535} defaultValue={80} required /></label>
      <label className="grid gap-1.5">{zh ? '运行时长（分钟）' : 'Duration (minutes)'}<Input name="ttl" type="number" min={1} max={525600} defaultValue={60} required /></label>
    </div>
    <p className="text-muted-foreground">{zh ? '将使用当前授权创建云容器，可能产生费用。到期后系统将请求停止容器。' : 'Provisioning may incur charges. The server requests a stop when the duration expires.'}</p>
    {write.error && <ErrorState error={write.error} />}
    <Button type="submit" disabled={write.isPending}>{zh ? '创建云容器' : 'Create cloud container'}</Button>
  </form>;
}

import { useState, type ReactNode } from 'react';
import { Cloud, MonitorSmartphone, Plus } from 'lucide-react';
import { TypeChoice } from '@/components/TypeChoice';
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs';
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
  const [mode, setMode] = useState<'manual' | 'provider'>('manual');
  const manual = zh ? '手工接入' : 'Connect manually';
  const provider = t('providers.import');
  return <Dialog open={open} onOpenChange={value => {
    if (value) setMode('manual');
    setOpen(value);
  }}>
    <DialogTrigger render={<Button size="sm" />}><Plus />{t('nodes.add')}</DialogTrigger>
    {open && <DialogContent className="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-2xl">
      <DialogHeader><DialogTitle>{t('nodes.add')}</DialogTitle></DialogHeader>
      <fieldset className="min-w-0 text-sm">
        <legend className="mb-2">{zh ? '接入方式' : 'Connection method'}</legend>
        <div className="grid grid-cols-2 gap-1.5">
          <TypeChoice icon={MonitorSmartphone} selected={mode === 'manual'} onClick={() => setMode('manual')}>{manual}</TypeChoice>
          <TypeChoice icon={Cloud} selected={mode === 'provider'} disabled={!admin} onClick={() => setMode('provider')}>{provider}</TypeChoice>
        </div>
        {!admin && <p className="mt-2 text-xs text-muted-foreground">{zh ? '供应商接入需要管理员权限。' : 'Only administrators can use providers.'}</p>}
      </fieldset>
      {/* Preserve drafts and one-time installation commands when switching. */}
      <div hidden={mode !== 'manual'} className="min-w-0">{children}</div>
      {admin && <div hidden={mode !== 'provider'} className="min-w-0">
        <ProviderAccess active={mode === 'provider'} category={category} onSetup={onSetup} close={() => setOpen(false)} />
      </div>}
    </DialogContent>}
  </Dialog>;
}

function ProviderAccess({ active, category, onSetup, close }: Pick<Props, 'category' | 'onSetup'> & { active: boolean; close: () => void }) {
  const t = useT();
  const zh = useLocale() === 'zh';
  const [name, setName] = useState('');
  const [create, setCreate] = useState(false);
  const list = useProviders(active);
  const adapters = useAdapters(active);
  const provider = list.data?.find(p => p.metadata.name === name) ?? list.data?.[0];
  const adapter = adapters.data?.find(a => a.spec.name === provider?.spec.type);
  if (list.isLoading) return <Loading />;
  if (list.error) return <ErrorState error={list.error} />;
  if (!provider) return <a className="text-sm underline" href={workspaceHref('/settings/providers')}>{zh ? '先到设置中新增供应商' : 'Add a provider in Settings'}</a>;
  const canCreate = adapter?.status.available && adapter.spec.resources.container?.includes('apply');
  return <div className="grid min-w-0 gap-3 text-sm">
    <label className="grid min-w-0 gap-1.5">{t('providers.title')}
      <select className="h-9 w-full min-w-0 truncate rounded-md border bg-background px-2" value={provider.metadata.name}
        onChange={e => { setName(e.target.value); setCreate(false); }}>
        {list.data?.map(p => <option key={p.metadata.uid} value={p.metadata.name}>{p.metadata.name} · {p.spec.type} · {p.spec.account}</option>)}
      </select>
    </label>
    {adapters.error && <ErrorState error={adapters.error} />}
    {adapter && !adapter.status.available && <p className="text-muted-foreground">
      {zh ? '仍可导入已保存的资源。创建容器前请在 Server 安装' : 'Saved imports remain available. Provisioning requires these tools on Server'} {adapter.status.missing?.join(', ')}
    </p>}
    <Tabs className="min-w-0 gap-3" value={create && canCreate ? 'create' : 'import'} onValueChange={value => setCreate(value === 'create')}>
      <TabsList className="w-full" aria-label={zh ? '接入操作' : 'Provider action'}>
        <TabsTrigger value="import">{zh ? '导入已有资源' : 'Import existing'}</TabsTrigger>
        <TabsTrigger value="create" disabled={!canCreate}>{zh ? '创建资源' : 'Create resource'}</TabsTrigger>
      </TabsList>
      <TabsContent value="import" keepMounted className="min-w-0">
        <ProviderInventory adapter={adapter} key={provider.metadata.uid} provider={provider} category={category} importing onSetup={onSetup} />
      </TabsContent>
      {adapter && <TabsContent value="create" keepMounted className="min-w-0">
        <ProviderNode defaultRegion={adapter.spec.defaultRegion} key={provider.metadata.uid} provider={provider} category={category} close={close} />
      </TabsContent>}
    </Tabs>
  </div>;
}

function ProviderNode({ defaultRegion, provider, category, close }: { defaultRegion: string; provider: Provider; category?: string; close: () => void }) {
  const zh = useLocale() === 'zh';
  const t = useT();
  const { write } = useNodes([], false);
  const local = provider.spec.type === 'local';
  const regions = provider.spec.regions ?? [];
  if (!provider.spec.manage) return <a href={workspaceHref('/settings/providers/' + provider.metadata.name)} className="text-sm underline">
    {zh ? '当前授权仅支持导入，请先在设置中允许创建和管理容器。' : 'Enable container management in provider settings first.'}</a>;
  return <form className="grid min-w-0 gap-3 text-sm" onSubmit={e => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const name = String(data.get('name'));
    const spec = { type: 'container', management: 'managed', category, provider: provider.spec.type, providerRef: provider.metadata.name,
      region: local ? defaultRegion : data.get('region'), ttlMinutes: Number(data.get('ttl')),
      containers: [{ name: 'app', image: data.get('image'), ports: [{ name: 'http', containerPort: Number(data.get('port')) }] }] };
    write.mutate({ path: '/api/nodes', body: { apiVersion: 'agentuse.net/v1', kind: 'Node', metadata: { name }, spec } },
      { onSuccess: () => { close(); navigate(nodeHref({ id: name, viewKey: '' })); } });
  }}>
    <label className="grid gap-1.5">{t('nodes.name')}<Input name="name" required maxLength={63} pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" placeholder="demo-web" /></label>
    {!local && <label className="grid gap-1.5">{zh ? '区域' : 'Region'}{regions.length ?
      <select required name="region" className="h-9 rounded-md border bg-background px-2">{regions.map(r => <option key={r}>{r}</option>)}</select> :
      <Input required name="region" placeholder={defaultRegion} />}</label>}
    <label className="grid gap-1.5">{zh ? '容器镜像' : 'Container image'}<Input name="image" required placeholder="nginx:alpine" /></label>
    <div className="grid grid-cols-2 gap-3">
      <label className="grid gap-1.5">{zh ? '容器端口' : 'Container port'}<Input name="port" type="number" min={1} max={65535} defaultValue={80} required /></label>
      <label className="grid gap-1.5">{zh ? '运行时长（分钟）' : 'Duration (minutes)'}<Input name="ttl" type="number" min={1} max={525600} defaultValue={60} required /></label>
    </div>
    <p className="text-muted-foreground">{local
      ? (zh ? '容器将在 Server 本机的 Docker 中运行，端口不会自动对外发布。到期后会移除容器。' : 'Runs on Server’s local Docker engine. Ports stay unpublished. The container is removed at expiry.')
      : zh ? '将使用当前授权创建云容器，可能产生费用。到期后系统将请求停止容器。' : 'Provisioning may incur charges. The server requests a stop when the duration expires.'}</p>
    {write.error && <ErrorState error={write.error} />}
    <Button type="submit" disabled={write.isPending}>{zh ? '创建容器' : 'Create container'}</Button>
  </form>;
}

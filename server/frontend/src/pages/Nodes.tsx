import { useState } from 'react';
import { ChevronRight, Plus, RefreshCw, Server, Trash2 } from 'lucide-react';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { useDevices } from '@/services/devices';
import { useNodeEvents, useNodes } from '@/services/nodes';

export function Nodes({ user }: { user: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger render={<Button size="sm" variant="outline" />}><Server />{t('nodes.title')}</DialogTrigger>
    <DialogContent className="sm:max-w-4xl">
      <DialogHeader><DialogTitle>{t('nodes.title')}</DialogTitle></DialogHeader>
      {open && <NodePanel user={user} />}
    </DialogContent>
  </Dialog>;
}

const host = { type: 'machine', provider: 'manual', management: 'observed' };
function NodePanel({ user }: { user: string }) {
  const t = useT();
  const { nodes, write, profiles } = useNodes();
  const devices = useDevices();
  const [selected, select] = useState('');
  const [spec, edit] = useState('');
  const [name, rename] = useState('');
  const [invalid, setInvalid] = useState(false);
  const list = nodes.data ?? [];
  const node = list.find(n => n.metadata.name === selected) ?? list[0];
  const current = node?.metadata.name ?? '';
  const status = node?.status;
  const events = useNodeEvents(status?.owner && !spec ? current : '', status?.phase ?? '');
  const path = '/api/nodes/' + current;
  const busy = write.isPending || ['Pending', 'Deleting'].includes(status?.phase ?? '');
  const connections = status?.connections ?? [];
  const available = devices.data?.filter(d => d.user_id === user && d.status !== 'pending' &&
    !list.some(n => n.status.connections.some(c => c.deviceID === d.id)));
  const create = (value: object) => {
    write.reset(); rename(''); setInvalid(false); edit(JSON.stringify(value, null, 2));
  };
  if (nodes.isLoading) return <Loading />;
  if (nodes.error) return <ErrorState error={nodes.error} />;
  return <div className="grid min-w-0 gap-3 text-sm">
    <div className="flex flex-wrap items-center gap-2">
      <Button size="sm" variant="outline" onClick={() => nodes.refetch()}><RefreshCw />{t('nodes.refresh')}</Button>
      {profiles.data?.map(p => <Button key={p.name} size="sm" variant="outline" disabled={write.isPending}
        onClick={() => write.mutate({ path: '/api/cloudprofiles/' + encodeURIComponent(p.name) + '/sync' })}>
        {t('nodes.sync')} · {p.name} · {p.region}</Button>)}
      <Button size="sm" className="ml-auto" onClick={() => create(host)}><Plus />{t('nodes.add')}</Button>
    </div>
    <div className="grid min-w-0 overflow-hidden rounded-xl border sm:grid-cols-[14rem_minmax(0,1fr)]">
      <div className="max-h-36 overflow-auto border-b bg-muted/30 p-1.5 sm:max-h-[55vh] sm:border-r sm:border-b-0">
        {list.map(n => <button key={n.metadata.uid} type="button" onClick={() => {
          select(n.metadata.name); edit(''); write.reset();
        }} className={`grid w-full gap-1 rounded-lg p-2 text-left hover:bg-muted ${!spec && current === n.metadata.name ? 'bg-muted' : ''}`}>
          <span className="truncate font-medium">{n.metadata.name}</span>
          <span className="truncate text-xs text-muted-foreground">{n.spec.parentRef && <>{n.spec.parentRef} <ChevronRight className="inline size-3" /> </>}{n.spec.provider} · {n.status.phase}</span>
        </button>)}
      </div>
      <div className="grid max-h-[55vh] min-h-56 min-w-0 content-start gap-4 overflow-auto p-4">
        {spec ? <form className="grid min-w-0 gap-3" onSubmit={e => {
          e.preventDefault();
          let value: unknown;
          try { value = JSON.parse(spec); } catch { setInvalid(true); return; }
          write.mutate({ path: '/api/nodes', body: { apiVersion: 'agentuse.net/v1', kind: 'Node', metadata: { name }, spec: value } },
            { onSuccess: () => { select(name); edit(''); } });
        }}>
          <Input required placeholder={t('nodes.name')} aria-label={t('nodes.name')} value={name} maxLength={63}
            pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" onChange={e => rename(e.target.value)} />
          <label className="grid min-w-0 gap-2">spec · JSON
            <textarea className="min-h-48 rounded-lg border bg-background p-3 font-mono text-xs" value={spec}
              onChange={e => { edit(e.target.value || ' '); setInvalid(false); }} />
          </label>
          {invalid && <p className="text-destructive">{t('nodes.invalid')}</p>}
          <div className="flex justify-end gap-2"><Button type="button" variant="outline" onClick={() => edit('')}>{t('common.cancel')}</Button>
            <Button type="submit" disabled={write.isPending}>{t('common.create')}</Button></div>
        </form> : !node ? <p className="text-muted-foreground">{t('nodes.empty')}</p> : <>
          <div className="flex flex-wrap items-center gap-2">
            <strong className="break-all">{current}</strong>
            <StatusBadge tone={status.phase === 'Running' ? 'ok' : 'muted'}>{status.phase}</StatusBadge>
            {status.owner && <Confirm title={t('nodes.remove', { name: current })} action={t('common.delete')}
              description={node.spec.management === 'managed' ? t('nodes.destroy') : t('nodes.unregister')}
              onConfirm={() => write.mutate({ path, method: 'DELETE', body: { preconditions: { uid: node.metadata.uid } } })}>
              <Button size="sm" variant="ghost" className="ml-auto text-destructive" disabled={write.isPending || status.phase === 'Deleting'} aria-label={t('common.delete')}><Trash2 /></Button>
            </Confirm>}
          </div>
          <div className="space-y-1 break-words text-muted-foreground">
            <p>{node.spec.type} · {node.spec.provider} · {node.spec.management}</p>
            {status.sn && <p className="break-all">SN · {status.sn}</p>}
            {status.externalIdentity && <p>{status.externalIdentity.slice(-1)[0]}</p>}
            {status.expiresAt && <p>{t('nodes.expires')} {fmtTime(status.expiresAt)}</p>}
            {status.conditions?.map(c => <p key={c}>{c}</p>)}
            {status.containers.map(c => <p key={c.name}>{c.name} · {c.state}</p>)}
          </div>
          {status.owner && node.spec.management === 'managed' && <div className="flex flex-wrap gap-2">
            {(status.phase === 'Running' ? ['renew', 'restart', 'stop'] as const : status.phase === 'Pending' ? ['stop'] as const : ['start'] as const).map(action =>
              <Button key={action} disabled={action === 'stop' ? write.isPending : busy} size="sm" variant="outline"
                onClick={() => write.mutate({ path: path + '/' + action })}>{t(`nodes.${action}`)}</Button>)}
          </div>}
          {status.owner === user && <div className="grid gap-2 border-t pt-3">
            <strong>{t('nodes.links')}</strong>
            {connections.map(c => <div key={c.deviceID} className="flex items-center justify-between gap-2">
              <span className="truncate">{devices.data?.find(d => d.id === c.deviceID)?.name ?? c.deviceID}</span>
              <Button size="sm" variant="outline" disabled={busy} onClick={() => write.mutate({ path: path + '/connections/' + c.deviceID, method: 'DELETE' })}>{t('nodes.detach')}</Button>
            </div>)}
            {!!available?.length && <select aria-label={t('nodes.attach')} className="min-w-0 rounded-md border bg-background p-2"
              disabled={busy} value="" onChange={e => write.mutate({ path: path + '/connections', body: { deviceID: e.target.value } })}>
              <option value="" disabled>{t('nodes.attach')}</option>
              {available.map(d => <option key={d.id} value={d.id}>{d.name}{d.sn && <> · SN {d.sn}</>} · {d.id}</option>)}
            </select>}
            {Object.keys(status.capabilities).map(provider => <Button size="sm" variant="outline" key={provider}
              onClick={() => create({ type: 'container', management: 'managed', parentRef: current, provider, ttlMinutes: 120,
                containers: [{ name: 'web', image: 'docker.io/library/nginx:alpine', ports: [{ name: 'web', containerPort: 80 }] }] })}>
              <Plus />{t('nodes.child')} · {provider}</Button>)}
          </div>}
          {events.error && <ErrorState error={events.error} />}
          {!!events.data?.length && <div className="grid gap-2 border-t pt-3">
            <strong>{t('nodes.history')}</strong>
            {events.data.map(o => <div key={o.id} className="flex flex-wrap justify-between gap-1 text-xs text-muted-foreground">
              <span title={o.actorID}>{o.actorType} · {o.action} · {o.status}</span><span>{fmtTime(o.createdAt)}</span>
            </div>)}
          </div>}
        </>}
      </div>
    </div>
    {(profiles.error || devices.error || write.error) && <ErrorState error={profiles.error || devices.error || write.error} />}
  </div>;
}

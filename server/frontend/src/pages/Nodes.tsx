import { useState } from 'react';
import { Box, MonitorSmartphone, Plus, RefreshCw, Server, Trash2 } from 'lucide-react';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { SavedResourcePage } from '@/components/SavedResourcePage';
import { useListView } from '@/components/SavedViewPage';
import { deviceHref, navigate, nodeHref } from '@/lib/workspace';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { useDevices } from '@/services/devices';
import { useNodeEvents, useNodes } from '@/services/nodes';

const host = { type: 'machine', provider: 'manual', management: 'observed' };
export function Nodes({ user, viewKey, selected }: { user: string; viewKey: string; selected: string }) {
  const t = useT();
  const state = useListView('node', viewKey);
  const { nodes, inventory, write, profiles, refresh } = useNodes(state.filters, !state.unresolved);
  const href = (id?: string) => nodeHref({ id, viewKey });
  const clients = deviceHref({ viewKey: '' });
  const devices = useDevices(false, [], !!selected);
  const [spec, edit] = useState('');
  const [name, rename] = useState('');
  const [invalid, setInvalid] = useState(false);
  const list = inventory.data ?? [];
  const node = list.find(n => n.metadata.name === selected);
  const current = node?.metadata.name ?? '';
  const status = node?.status;
  const events = useNodeEvents(status?.owner && !spec ? current : '', status?.phase ?? '');
  const path = '/api/nodes/' + current;
  const busy = write.isPending || ['Pending', 'Deleting'].includes(status?.phase ?? '');
  const connections = status?.connections ?? [];
  const available = devices.data?.filter(d => d.user_id === user && !connections.length && d.status === 'pending' &&
    !list.some(n => n.status.connections.some(c => c.deviceID === d.id)));
  const create = (value: object) => {
    write.reset(); rename(''); setInvalid(false); edit(JSON.stringify(value, null, 2));
  };
  const providers = [...new Set(list.map(n => n.spec.provider))].sort();
  const phase = (value: string) => <StatusBadge tone={value === 'Running' ? 'ok' : 'muted'}>{value}</StatusBadge>;
  const actions = <>
    <Button size="sm" variant="ghost" aria-label={t('nodes.refresh')} title={t('nodes.refresh')} onClick={refresh}><RefreshCw /></Button>
    {profiles.data?.map(p => <Button key={p.name} size="sm" variant="outline" disabled={write.isPending}
      onClick={() => write.mutate({ path: '/api/cloudprofiles/' + encodeURIComponent(p.name) + '/sync' })}>
      {t('nodes.sync')} · {p.name} · {p.region}</Button>)}
    <Button size="sm" variant="outline" onClick={() => navigate(clients)}><MonitorSmartphone />{t('nodes.clients')}</Button>
    <Button size="sm" onClick={() => create(host)}><Plus />{t('nodes.add')}</Button>
  </>;
  const close = () => navigate(href());
  const detail = !node || !status ? (inventory.isPending ? <Loading variant="detail" /> : inventory.error
    ? <ErrorState error={inventory.error} /> : <p className="p-6 text-muted-foreground">{t('nodes.notFound')}</p>) :
    <div className="min-h-0 flex-1 overflow-auto p-4 text-sm sm:p-6">
      <div className="grid min-w-0 gap-5">
          <div className="flex flex-wrap items-center gap-2">
            <strong>{t(`nodes.${node.spec.type}`)}</strong>
            <span className="text-muted-foreground">{node.spec.provider} · {t(`nodes.${node.spec.management}`)}</span>
            {phase(status.phase)}
            {status.owner && <Confirm title={t('nodes.remove', { name: current })} action={t('common.delete')}
              description={node.spec.management === 'managed' ? t('nodes.destroy') : t('nodes.unregister')}
              onConfirm={() => write.mutate({ path, method: 'DELETE', body: { preconditions: { uid: node.metadata.uid } } }, { onSuccess: close })}>
              <Button size="sm" variant="ghost" className="ml-auto text-destructive" disabled={write.isPending || status.phase === 'Deleting'} aria-label={t('common.delete')}><Trash2 /></Button>
            </Confirm>}
          </div>
          <div className="space-y-1 break-words text-muted-foreground">
            {node.spec.parentRef && <p>{t('nodes.parent')} · <a className="underline" href={href(node.spec.parentRef)}>{node.spec.parentRef}</a></p>}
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
          {status.owner && <div className="grid gap-2 border-t pt-3">
            <div className="flex items-center justify-between gap-2">
              <strong>{t('nodes.links')} · {connections.length}</strong>
              <a href={clients} className="text-muted-foreground hover:underline">{t('nodes.clients')} ↗</a>
            </div>
            {devices.error && <ErrorState error={devices.error} />}
            {!connections.length && devices.isSuccess && <p className="text-muted-foreground">
              {t(status.owner === user && !available?.length ? 'nodes.noAvailable' : 'nodes.noClients')}
            </p>}
            {status.owner === user && connections.some(c => c.pending) && <p className="break-all text-xs text-muted-foreground">{t('nodes.registrationHint')} <code>AGENTUSE_NODE_SN={status.sn}</code></p>}
            {connections.map(c => <div key={c.deviceID} className="flex items-center justify-between gap-2">
              <a className="min-w-0 flex-1 truncate font-medium hover:underline" href={deviceHref({ id: c.deviceID, viewKey: '' })}>
                {devices.data?.find(d => d.id === c.deviceID)?.name || c.deviceID}
              </a>
              <StatusBadge tone={c.connected ? 'ok' : 'muted'}>{t(c.pending ? 'devices.status.pending' : c.connected ? 'devices.status.online' : 'devices.status.offline')}</StatusBadge>
              {status.owner === user && c.pending && !c.targetLocked && <Button size="sm" variant="outline" disabled={busy} onClick={() => write.mutate({ path: path + '/connections/' + c.deviceID, method: 'DELETE' })}>{t('nodes.detach')}</Button>}
            </div>)}
            {status.owner === user && !!available?.length && <select aria-label={t('nodes.attach')} className="min-w-0 rounded-md border bg-background p-2"
              disabled={busy} value="" onChange={e => write.mutate({ path: path + '/connections', body: { deviceID: e.target.value } })}>
              <option value="" disabled>{t('nodes.attach')}</option>
              {available.map(d => <option key={d.id} value={d.id}>{d.name}{d.sn && <> · SN {d.sn}</>} · {d.id}</option>)}
            </select>}
            {status.owner === user && Object.keys(status.capabilities).map(provider => <Button size="sm" variant="outline" key={provider}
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
          {!spec && write.error && <ErrorState error={write.error} />}
      </div>
    </div>;
  return <>
    <SavedResourcePage state={state} userID={user} list={nodes} selected={selected} href={href}
      pane={selected ? { detailLabel: selected, onClose: close, detail } : undefined}
      name={n => n.id} actions={actions} empty={t('nodes.empty')}
      error={profiles.error || (!selected && !spec ? write.error : null)}
      renderName={(n, name) => <span className="flex items-center gap-2">
        {n.spec.type === 'container' ? <Box className="size-4 shrink-0 text-muted-foreground" /> : <Server className="size-4 shrink-0 text-muted-foreground" />}
        <span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>
      </span>}
      fields={[
        { value: 'type', label: t('nodes.type'), choices: new Map([['machine', t('nodes.machine')], ['container', t('nodes.container')]]) },
        { value: 'provider', label: t('nodes.provider'), choices: new Map(providers.map(p => [p, p])) },
        { value: 'management', label: t('nodes.management'), choices: new Map([['managed', t('nodes.managed')], ['observed', t('nodes.observed')]]) },
      ]}
      columns={[
        { key: 'phase', label: t('item.status'), compact: true, value: n => phase(n.status.phase) },
        { key: 'type', label: t('nodes.type'), value: n => t(`nodes.${n.spec.type}`) },
        { key: 'provider', label: t('nodes.provider'), value: n => n.spec.provider },
        { key: 'parent', label: t('nodes.parent'), value: n => n.spec.parentRef || '—' },
        { key: 'management', label: t('nodes.management'), value: n => t(`nodes.${n.spec.management}`) },
        { key: 'clients', label: t('nodes.links'), value: n => n.status.owner ? n.status.connections.length : '—' },
      ]} />
    <Dialog open={!!spec} onOpenChange={open => { if (!open && !write.isPending) { edit(''); write.reset(); } }}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader><DialogTitle>{t('nodes.add')}</DialogTitle></DialogHeader>
        <form className="grid min-w-0 gap-3" onSubmit={e => {
          e.preventDefault();
          let value: unknown;
          try { value = JSON.parse(spec); } catch { setInvalid(true); return; }
          write.mutate({ path: '/api/nodes', body: { apiVersion: 'agentuse.net/v1', kind: 'Node', metadata: { name }, spec: value } },
            { onSuccess: () => { edit(''); navigate(href(name)); } });
        }}>
          <Input required placeholder={t('nodes.name')} aria-label={t('nodes.name')} value={name} maxLength={63}
            pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" onChange={e => rename(e.target.value)} />
          <label className="grid min-w-0 gap-2">spec · JSON
            <textarea className="min-h-48 rounded-lg border bg-background p-3 font-mono text-xs" value={spec}
              onChange={e => { edit(e.target.value || ' '); setInvalid(false); }} />
          </label>
          {write.error && <ErrorState error={write.error} />}
          {invalid && <p className="text-destructive">{t('nodes.invalid')}</p>}
          <div className="flex justify-end gap-2"><Button type="button" variant="outline" disabled={write.isPending} onClick={() => { edit(''); write.reset(); }}>{t('common.cancel')}</Button>
            <Button type="submit" disabled={write.isPending}>{t('common.create')}</Button></div>
        </form>
      </DialogContent>
    </Dialog>
  </>;
}

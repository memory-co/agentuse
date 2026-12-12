import { useId, useState } from 'react';
import { ExternalLink, Network, Pencil, Plus, Trash2 } from 'lucide-react';
import { Confirm, ErrorState, StatusBadge } from '@/components/Shared';
import { VisibilitySelect } from '@/components/VisibilitySelect';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { useT } from '@/lib/i18n';
import type { Device } from '@/lib/types';
import { workspaceAPIPath, workspaceHref } from '@/lib/workspace';
import { type DevicePort, useChangeDevicePort, useDevicePorts, usePortHistory } from '@/services/devices';

export function DevicePorts({ device, owner, names }: { device: Device; owner: boolean; names: Map<string, string> }) {
  const t = useT();
  const query = useDevicePorts(device.id);
  const change = useChangeDevicePort(device.id);
  const [editing, setEditing] = useState<DevicePort | 'new'>();
  const ports = query.data?.ports ?? [];
  const available = query.data?.available;
  const supported = device.capabilities.includes('device-ports-v1');
  if (!owner && !ports.length) return null;

  return <Card>
    <CardHeader className="flex flex-wrap items-center justify-between gap-2">
      <CardTitle className="flex items-center gap-2"><Network className="size-4" />{t('ports.title')}</CardTitle>
      {owner && available && <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
        <Plus />{t('ports.add')}
      </Button>}
    </CardHeader>
    <CardContent className="grid gap-3">
      {query.isError ? <ErrorState error={query.error} /> : query.isPending
        ? <CardDescription>{t('common.loading')}</CardDescription>
        : !available ? <CardDescription>{t('ports.unavailable')}</CardDescription>
        : owner && device.status === 'online' && !supported
          ? <CardDescription>{t('ports.unsupported')}</CardDescription>
          : !ports.length && <CardDescription>{t('ports.empty')}</CardDescription>}
      {!!ports.length && <ul className="min-w-0 divide-y">
        {ports.map(p => {
          const ready = available && p.online;
          const status = !p.enabled ? 'devices.disabled' : ready ? 'ports.connected'
            : device.status === 'online' && available && supported ? 'ports.waiting' : 'ports.disconnected';
          return <li key={p.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
            <div className="flex min-w-0 items-center gap-3">
              {owner && <Switch checked={p.enabled} disabled={!available || change.isPending}
                aria-label={t('ports.toggle', { port: p.port })}
                onCheckedChange={enabled => change.mutate({ portID: p.id, body: { name: p.name, port: p.port, visibility: p.visibility, enabled } })} />}
              <div className="grid min-w-0 gap-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium [overflow-wrap:anywhere]">{p.name}</span>
                  <StatusBadge tone={ready ? 'ok' : status === 'ports.waiting' ? 'warn' : 'muted'}>{t(status)}</StatusBadge>
                </div>
                <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                  <code>127.0.0.1:{p.port}</code><span>·</span>{t(`agents.visibility.${p.visibility}`)}
                  <span>·</span>
                  {p.ttl_minutes === 0 ? t('ports.permanent') : p.enabled ? t('ports.until', { time: new Date(p.expires_at * 1000).toLocaleString() })
                    : t('ports.duration', { minutes: p.ttl_minutes })}
                  {p.agent_id && <span>· AI {p.agent_id}</span>}
                </div>
              </div>
            </div>
            <div className="ml-auto flex items-center gap-1">
              {p.enabled && <form method="post" target="_blank" rel="noopener"
                action={workspaceAPIPath(`/api/devices/proxy/previews/${p.id}/open`)}>
                <Button type="submit" size="sm" variant="outline" title={p.url} disabled={!ready}>
                  <ExternalLink />{t('ports.open')}
                </Button>
              </form>}
              {owner && <>
                <Button size="icon-sm" variant="ghost" aria-label={t('ports.edit')} title={t('common.edit')}
                  disabled={!available || change.isPending} onClick={() => setEditing(p)}><Pencil /></Button>
                <Confirm title={t('ports.delete', { name: p.name })} description={t('ports.deleteText')} action={t('common.delete')}
                  onConfirm={() => change.mutate({ portID: p.id })}>
                  <Button size="icon-sm" variant="ghost" className="text-destructive" aria-label={t('common.delete')}
                    title={t('common.delete')} disabled={!available || change.isPending}><Trash2 /></Button>
                </Confirm>
              </>}
            </div>
          </li>;
        })}
      </ul>}
      {owner && <PortHistory names={names} key={device.id} deviceID={device.id} />}
    </CardContent>
    {editing && <PortEditor deviceID={device.id} port={editing === 'new' ? undefined : editing} close={() => setEditing(undefined)} />}
  </Card>;
}

function PortEditor({ deviceID, port, close }: { deviceID: string; port?: DevicePort; close: () => void }) {
  const t = useT();
  const change = useChangeDevicePort(deviceID);
  const [value, setValue] = useState(port ? String(port.port) : '');
  const [name, setName] = useState(port?.name ?? '');
  const [visibility, setVisibility] = useState<DevicePort['visibility']>(port?.visibility ?? 'private');
  const [permanent, setPermanent] = useState(port?.ttl_minutes === 0);
  const [ttl, setTTL] = useState(String(port?.ttl_minutes || 60));
  const hint = useId();
  const valid = /^\d{1,5}$/.test(value) && Number(value) >= 1 && Number(value) <= 65535;
  return <Dialog open onOpenChange={open => { if (!open && !change.isPending) close(); }}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{t(port ? 'ports.edit' : 'ports.add')}</DialogTitle>
        <DialogDescription>{t('ports.description')}</DialogDescription>
      </DialogHeader>
      <form className="grid gap-4" onSubmit={event => {
        event.preventDefault();
        if (!valid || change.isPending) return;
        change.mutate({ portID: port?.id, body: { port: Number(value), name: name.trim(), visibility, ttl_minutes: permanent ? 0 : Number(ttl), ...(port ? {} : { enabled: true }) } }, { onSuccess: close });
      }}>
        <div className="grid gap-1.5">
          <label htmlFor={hint + '-port'} className="font-medium">{t('ports.local')}</label>
          <Input autoFocus id={hint + '-port'} aria-invalid={!!value && !valid} aria-describedby={value && !valid ? hint : undefined}
            inputMode="numeric" placeholder="3000" required value={value} onChange={e => setValue(e.target.value)} />
          {value && !valid && <span id={hint} className="text-xs text-destructive">{t('ports.range')}</span>}
        </div>
        <label className="grid gap-1.5 text-sm font-medium">{t('ports.name')}
          <Input value={name} maxLength={128} onChange={e => setName(e.target.value)} />
        </label>
        <div className="grid gap-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-medium">{t('agents.visibility')}</span>
            <VisibilitySelect value={visibility} onChange={setVisibility} />
          </div>
          {visibility === 'workspace' && <p className="text-xs text-muted-foreground">{t('ports.shareHint')}</p>}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <label className="grid gap-1.5 text-sm font-medium">{t('ports.ttl')}
            <Input className="w-36" type="number" min={1} max={525600} required disabled={permanent}
              value={permanent ? '' : ttl} onChange={e => setTTL(e.target.value)} />
          </label>
          <label className="flex items-center gap-2 text-sm">
            <Switch checked={permanent} onCheckedChange={setPermanent} />{t('ports.permanent')}
          </label>
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={close} disabled={change.isPending}>{t('common.cancel')}</Button>
          <Button type="submit" disabled={!valid || change.isPending}>{t(port ? 'common.save' : 'ports.add')}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>;
}

function PortHistory({ deviceID, names }: { deviceID: string; names: Map<string, string> }) {
  const t = useT();
  const [expanded, setExpanded] = useState(false);
  const history = usePortHistory(deviceID, expanded);
  const link = (id: string, label: string, acting?: string) => <a className="hover:underline" href={workspaceHref('/explorer/conversations/' + encodeURIComponent(id))}
    title={id} target="_blank" rel="noopener noreferrer">{label}{id === acting && ` (${t('ports.actor')})`} · {id.slice(0, 8)} ↗</a>;
  return <details className="min-w-0 border-t pt-3" onToggle={event => setExpanded(event.currentTarget.open)}>
    <summary className="cursor-pointer text-sm font-medium">{t('ports.history')}</summary>
    {expanded && (history.isError ? <ErrorState error={history.error} /> : history.isPending ? <CardDescription>{t('common.loading')}</CardDescription>
      : !history.data.length ? <CardDescription>{t('ports.noEvents')}</CardDescription>
      : <ol className="mt-2 max-h-80 divide-y overflow-y-auto text-xs [overflow-wrap:anywhere]">
        {history.data.map(event => <li key={event.id} className="grid gap-1.5 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone="muted">{t(`ports.${event.actor_type}`)}</StatusBadge>
            <span className="font-medium">{event.agent_id ?? names.get(event.user_id ?? '') ?? event.user_id} {t(`ports.event.${event.action}`)}</span>
            <span>{event.name} · {event.port}</span>
            <span className="text-muted-foreground">{event.ttl_minutes ? t('ports.duration', { minutes: event.ttl_minutes }) : t('ports.permanent')}</span>
            <time className="ml-auto text-muted-foreground">{new Date(event.created_at * 1000).toLocaleString()}</time>
          </div>
          {event.conversation_id && <div className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
            {event.parent_conversation_id && link(event.parent_conversation_id, t('ports.parent'), event.actor_conversation_id)}
            {link(event.conversation_id, t('ports.source'), event.actor_conversation_id)}
            {event.actor_device_id && event.actor_device_id !== deviceID && <a className="hover:underline" target="_blank" rel="noopener noreferrer"
              href={workspaceHref('/devices?device_id=' + encodeURIComponent(event.actor_device_id))}>{event.actor_device_id} ↗</a>}
            {event.run_id && <span title={event.run_id}>Run · {event.run_id.slice(0, 8)}</span>}
          </div>}
        </li>)}
      </ol>)}
  </details>;
}

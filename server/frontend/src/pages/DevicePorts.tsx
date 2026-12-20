import { useId, useState } from 'react';
import { ExternalLink, Network, Pencil, Plus, Trash2 } from 'lucide-react';
import { Confirm, ErrorState, StatusBadge } from '@/components/Shared';
import { ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { canUse, type Grant } from '@/services/permissions';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { useT } from '@/lib/i18n';
import type { Device } from '@/lib/types';
import { workspaceAPIPath, workspaceHref } from '@/lib/workspace';
import { type DevicePort, useChangeDevicePort, useDevicePorts, usePortHistory } from '@/services/devices';

// A member can receive a port grant without seeing the underlying device.
export function SharedPorts({ names, compact }: { names: Map<string, string>; compact: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger render={<Button variant={compact ? 'ghost' : 'outline'} size={compact ? 'icon-sm' : 'sm'} title={t('ports.shared')} aria-label={t('ports.shared')} />}><Network />{!compact && <span className="hidden sm:inline">{t('ports.shared')}</span>}</DialogTrigger>
    {open && <DialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-2xl">
      <DialogHeader><DialogTitle>{t('ports.shared')}</DialogTitle><DialogDescription>{t('access.deviceports')}</DialogDescription></DialogHeader>
      <SharedPortList names={names} />
    </DialogContent>}
  </Dialog>;
}

function SharedPortList({ names }: { names: Map<string, string> }) {
  const t = useT();
  const query = useDevicePorts('');
  const [editing, setEditing] = useState<DevicePort>();
  if (query.isError) return <ErrorState error={query.error} />;
  if (query.isPending) return <CardDescription>{t('common.loading')}</CardDescription>;
  const ports = (query.data.ports ?? []).filter(p => p.access_role !== 'owner');
  return <>
    {!ports.length && <CardDescription>{t('ports.noShared')}</CardDescription>}
    <ul className="min-w-0 divide-y">{ports.map(p =>
      <PortRow key={p.id} p={p} available={query.data.available} names={names} onEdit={setEditing} />
    )}</ul>
    {editing && <PortEditor deviceID={editing.device_id} port={editing} names={names} close={() => setEditing(undefined)} />}
  </>;
}

export function DevicePorts({ device, owner, names, nodeID }: { nodeID?: string; device: Device; owner: boolean; names: Map<string, string> }) {
  const t = useT();
  const query = useDevicePorts(device.id);
  const [editing, setEditing] = useState<DevicePort | 'new'>();
  const ports = (query.data?.ports ?? []).filter(p => !nodeID || p.node_id === nodeID);
  const available = query.data?.available;
  const supported = device.capabilities.includes('device-ports-v1');
  if (!owner && !ports.length) return null;

  return <Card>
    <CardHeader className="flex flex-wrap items-center justify-between gap-2">
      <CardTitle className="flex items-center gap-2"><Network className="size-4" />{t('ports.title')}</CardTitle>
      {!nodeID && owner && available && <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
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
        {ports.map(p => <PortRow key={p.id} p={p} device={device} names={names}
          available={!!available} onEdit={setEditing} />)}
      </ul>}
      {owner && !nodeID && <PortHistory names={names} key={device.id} deviceID={device.id} />}
    </CardContent>
    {editing && <PortEditor names={names} ownerID={device.user_id} deviceID={device.id} fixedPort={editing !== 'new' && !!editing.node_id && editing.node_id !== device.sn} port={editing === 'new' ? undefined : editing} close={() => setEditing(undefined)} />}
  </Card>;
}

function PortRow({ p, device, available, names, onEdit }: {
  p: DevicePort; device?: Device; available: boolean; names: Map<string, string>; onEdit: (p: DevicePort) => void;
}) {
  const t = useT();
  const change = useChangeDevicePort(p.device_id);
  const owner = p.access_role === 'owner';
  const editable = owner || (p.access_role === 'editor' && !p.conversation_id);
  const supported = device?.capabilities.includes('device-ports-v1');
  const ready = available && p.online;
  const status = !p.enabled ? 'devices.disabled' : ready ? 'ports.connected'
    : device?.status === 'online' && available && supported ? 'ports.waiting' : 'ports.disconnected';
  return <li key={p.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
    <div className="flex min-w-0 items-center gap-3">
      {editable && <Switch checked={p.enabled} disabled={!available || change.isPending}
        aria-label={t('ports.toggle', { port: p.port })}
        onCheckedChange={enabled => change.mutate({ portID: p.id, body: { name: p.name, port: p.port, enabled } })} />}
      <div className="grid min-w-0 gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="[overflow-wrap:anywhere]">{p.name}</span>
          <StatusBadge tone={ready ? 'ok' : status === 'ports.waiting' ? 'warn' : 'muted'}>{t(status)}</StatusBadge>
        </div>
        <div className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
          <code>{device ? '127.0.0.1' : p.device_id}:{p.port}</code>{!owner && <><span>·</span><RoleLabel resource={p} /></>}
          <span>·</span>
          {p.ttl_minutes === 0 ? t('ports.permanent') : p.enabled ? t('ports.until', { time: new Date(p.expires_at * 1000).toLocaleString() })
            : t('ports.duration', { minutes: p.ttl_minutes })}
          {p.agent_id && <span>· AI {p.agent_id}</span>}
        </div>
      </div>
    </div>
    <div className="ml-auto flex flex-wrap items-center gap-1">
      {owner && device && <ResourceAccess kind="deviceports" names={names} owner={device.user_id} resource={p} />}
      {p.enabled && canUse(p) && <form method="post" target="_blank" rel="noopener"
        action={workspaceAPIPath(`/api/devices/proxy/previews/${p.id}/open`)}>
        <Button type="submit" size="sm" variant="outline" title={p.url} disabled={!ready}>
          <ExternalLink />{t('ports.open')}
        </Button>
      </form>}
      {editable && <Button size="icon-sm" variant="ghost" aria-label={t('ports.edit')} title={t('common.edit')}
          disabled={!available || change.isPending} onClick={() => onEdit(p)}><Pencil /></Button>}
      {owner && <Confirm title={t('ports.delete', { name: p.name })} description={t('ports.deleteText')} action={t('common.delete')}
          onConfirm={() => change.mutate({ portID: p.id })}>
          <Button size="icon-sm" variant="ghost" className="text-destructive" aria-label={t('common.delete')}
            title={t('common.delete')} disabled={!available || change.isPending}><Trash2 /></Button>
        </Confirm>}
    </div>
  </li>;
}

function PortEditor({ deviceID, port, close, names, ownerID, fixedPort }: { fixedPort?: boolean; names: Map<string, string>; ownerID?: string; deviceID: string; port?: DevicePort; close: () => void }) {
  const t = useT();
  const change = useChangeDevicePort(deviceID);
  const [value, setValue] = useState(port ? String(port.port) : '');
  const [name, setName] = useState(port?.name ?? '');
  const [access, setAccess] = useState<Grant[]>([]);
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
        change.mutate({ portID: port?.id, body: { port: Number(value), name: name.trim(), ttl_minutes: permanent ? 0 : Number(ttl), ...(port ? {} : { enabled: true, access }) } }, { onSuccess: close });
      }}>
        <div className="grid gap-1.5">
          <label htmlFor={hint + '-port'}>{t('ports.local')}</label>
          <Input autoFocus disabled={fixedPort || port?.access_role === 'editor'} id={hint + '-port'} aria-invalid={!!value && !valid} aria-describedby={value && !valid ? hint : undefined}
            inputMode="numeric" placeholder="3000" required value={value} onChange={e => setValue(e.target.value)} />
          {value && !valid && <span id={hint} className="text-destructive">{t('ports.range')}</span>}
        </div>
        <label className="grid gap-1.5">{t('ports.name')}
          <Input value={name} maxLength={128} onChange={e => setName(e.target.value)} />
        </label>
        {!port && ownerID && <div className="flex items-center justify-between gap-2">
          <span>{t('access.scope')}</span>
          <ResourceAccess kind="deviceports" names={names} owner={ownerID} value={access} onChange={setAccess} />
        </div>}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <label className="grid gap-1.5">{t('ports.ttl')}
            <Input className="w-36" type="number" min={1} max={525600} required disabled={permanent}
              value={permanent ? '' : ttl} onChange={e => setTTL(e.target.value)} />
          </label>
          <label className="flex items-center gap-2">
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
  const link = (id: string, label: string, acting?: string) => <a className="ui-link" href={workspaceHref('/explorer/conversations/' + encodeURIComponent(id))}
    title={id} target="_blank" rel="noopener noreferrer">{label}{id === acting && ` (${t('ports.actor')})`} · {id.slice(0, 8)} ↗</a>;
  return <details className="min-w-0 border-t pt-3" onToggle={event => setExpanded(event.currentTarget.open)}>
    <summary className="cursor-pointer">{t('ports.history')}</summary>
    {expanded && (history.isError ? <ErrorState error={history.error} /> : history.isPending ? <CardDescription>{t('common.loading')}</CardDescription>
      : !history.data.length ? <CardDescription>{t('ports.noEvents')}</CardDescription>
      : <ol className="mt-2 max-h-80 divide-y overflow-y-auto [overflow-wrap:anywhere]">
        {history.data.map(event => <li key={event.id} className="grid gap-1.5 py-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge tone="muted">{t(`ports.${event.actor_type}`)}</StatusBadge>
            <span>{event.agent_id ?? names.get(event.user_id ?? '') ?? event.user_id} {t(`ports.event.${event.action}`)}</span>
            <span>{event.name} · {event.port}</span>
            <span className="text-muted-foreground">{event.ttl_minutes ? t('ports.duration', { minutes: event.ttl_minutes }) : t('ports.permanent')}</span>
            <time className="ml-auto text-muted-foreground">{new Date(event.created_at * 1000).toLocaleString()}</time>
          </div>
          {event.conversation_id && <div className="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
            {event.parent_conversation_id && link(event.parent_conversation_id, t('ports.parent'), event.actor_conversation_id)}
            {link(event.conversation_id, t('ports.source'), event.actor_conversation_id)}
            {event.actor_device_id && event.actor_device_id !== deviceID && <a className="ui-link" target="_blank" rel="noopener noreferrer"
              href={workspaceHref('/node?device_id=' + encodeURIComponent(event.actor_device_id))}>{event.actor_device_id} ↗</a>}
            {event.run_id && <span title={event.run_id}>Run · {event.run_id.slice(0, 8)}</span>}
          </div>}
        </li>)}
      </ol>)}
  </details>;
}

import { useEffect, useState, type Dispatch, type SetStateAction } from 'react';
import { ArrowUpCircle, LockKeyhole, Plus, RefreshCw, Trash2, Users } from 'lucide-react';
import { CliIcon } from '@/components/CliIcon';
import { SavedResourcePage } from '@/components/SavedResourcePage';
import { useListView } from '@/components/SavedViewPage';
import { useFilterPeople } from '@/services/users';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Confirm, CopyBlock, Empty, ErrorState, StatusBadge } from '@/components/Shared';
import { DeviceMetrics, DeviceUsageSummary } from './DeviceMetrics';
import { DevicePorts, SharedPorts } from './DevicePorts';
import { AccessLabel, ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { type Grant } from '@/services/permissions';
import {
  canUpgradeDevice, isDeviceUpgrading, useClientRelease, useCreateDevice, useDeleteDevice, useDevice, useDevices,
  useResetDevice, useSetDeviceHarnessScope, useUpgradeDevice,
} from '@/services/devices';
import type { Device, User } from '@/lib/types';
import { fmtTime } from '@/lib/utils';
import { deviceHref } from '@/lib/workspace';
import { useT } from '@/lib/i18n';

const TONE = { pending: 'warn', online: 'ok', offline: 'muted' } as const;
const canManageDevice = (me: User, device: Device) => me.role === 'admin' || device.user_id === me.id;

function hasNewerRelease(current: string | undefined, latest: string | undefined) {
  const stable = /^v?(\d+)\.(\d+)\.(\d+)$/;
  const versions = [current, latest].map(v => v?.match(stable)?.slice(1).map(BigInt));
  const [installed, release] = versions;
  if (!installed || !release) return false;
  const different = installed.findIndex((part, index) => part !== release[index]);
  return different !== -1 && installed[different] < release[different];
}

type DevicePageProps = { me: User; id: string; viewKey: string };

export function Devices(props: DevicePageProps) {
  // Switching views resets draft filters, but must not discard a pending setup command.
  const commands = useState<Record<string, string>>({});
  return <DeviceList key={props.viewKey} {...props} commands={commands} />;
}

function DeviceList({ me, id, viewKey, commands }: DevicePageProps & {
  commands: [Record<string, string>, Dispatch<SetStateAction<Record<string, string>>>];
}) {
  const t = useT();
  const state = useListView('device', viewKey);
  const devices = useDevices(true, state.filters, !state.unresolved);
  const detail = useDevice(state.unresolved ? '' : id, devices.data?.find(d => d.id === id));
  const people = useFilterPeople(me);
  const latest = useClientRelease(!!detail.data && canManageDevice(me, detail.data) && canUpgradeDevice(detail.data));
  const [adding, setAdding] = useState(false);
  const [name, setName] = useState('');
  const [access, setAccess] = useState<Grant[]>([]);
  const [createdId, setCreatedId] = useState<string>();
  const [setupCommands, setSetupCommands] = commands;
  const created = useDevice(adding && createdId ? createdId : '').data;
  useEffect(() => {
    // Absence from a filtered result does not mean registration completed.
    const connected = new Set<string>();
    for (const d of [...(devices.data ?? []), detail.data, created]) {
      if (d && d.status !== 'pending') connected.add(d.id);
    }
    if (!connected.size) return;
    setSetupCommands(current => {
      const remaining = Object.entries(current).filter(([id]) => !connected.has(id));
      return remaining.length === Object.keys(current).length ? current : Object.fromEntries(remaining);
    });
  }, [devices.data, detail.data, created, setSetupCommands]);
  const rememberSetup = (id: string, command: string) => setSetupCommands(current => ({ ...current, [id]: command }));
  const forgetSetup = (id: string) => setSetupCommands(current => {
    const next = { ...current };
    delete next[id];
    return next;
  });
  const add = useCreateDevice((id, command) => {
    rememberSetup(id, command);
    setCreatedId(id);
  });
  const label = (device: Device) => device.status in TONE ? t(`devices.status.${device.status}`) : device.status;
  const createdCommand = createdId ? setupCommands[createdId] : undefined;
  return <SavedResourcePage state={state} userID={me.id} list={devices} detail={detail} selected={id}
    href={id => deviceHref({ id, viewKey })} name={device => device.name || t('devices.unnamed')}
    renderName={(device, name) => <>
      <span className="block max-w-[58vw] truncate md:max-w-48 min-[90rem]:max-w-36 2xl:max-w-40" title={name}>{name}</span>
      <DeviceUsageSummary device={device} />
      {device.status !== 'pending' && <span className="mt-1 grid gap-0.5 text-xs font-normal text-muted-foreground [overflow-wrap:anywhere] min-[90rem]:hidden">
        {device.hostname && device.hostname !== name && <span>{t('devices.hostname')} · {device.hostname}</span>}
        <span>{t('devices.localIP')} · {device.local_ip[0] || '—'}{device.local_ip.length > 1 && ` +${device.local_ip.length - 1}`}</span>
        <span>{t('devices.publicIPv4')} · {device.public_ipv4 || '—'}</span>
        <span>{t('devices.publicIPv6')} · {device.public_ipv6 || '—'}</span>
      </span>}
    </>}
    error={people.error} empty={<Empty>{t('devices.empty')}</Empty>}
    fields={[
      { value: 'status', label: t('issue.status'), choices: new Map((['online', 'offline', 'pending'] as const).map(status => [status, t(`devices.status.${status}`)])) },
      { value: 'user_id', label: t('v4.owner'), choices: people.names },
      { value: 'access', label: t('access.scope'), choices: new Map([
        ['private', t('access.private')], ['shared', t('access.shared')], ['namespace', t('access.namespaceUse')],
      ]) },
    ]}
    actions={<><SharedPorts names={people.names} /><Dialog open={adding} onOpenChange={open => {
      if (add.isPending) return;
      if (open) {
        setName('');
        setAccess([]);
        setCreatedId(undefined);
        add.reset();
      }
      setAdding(open);
    }}>
      <DialogTrigger render={<Button size="sm" />}><Plus />{t('devices.add')}</DialogTrigger>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t(createdId ? 'devices.setupTitle' : 'devices.addTitle')}</DialogTitle>
          <DialogDescription>{createdCommand ? t('devices.runSetup') : created ? label(created) : t('devices.addText')}</DialogDescription>
        </DialogHeader>
        {createdId ? createdCommand && <CopyBlock text={createdCommand} copyLabel={t('devices.copySetup')} />
          : <form className="grid gap-3" onSubmit={e => { e.preventDefault(); if (!add.isPending) add.mutate({ name, access }); }}>
            <label className="grid gap-1.5 text-sm">{t('common.name')}
              <Input placeholder={t('devices.namePlaceholder')} value={name} onChange={e => setName(e.target.value)} />
            </label>
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
              <span>{t('devices.infoAccess')}</span>
              <ResourceAccess kind="devices" owner={me.id} names={people.names} value={access} onChange={setAccess} />
            </div>
            {add.isError && <ErrorState error={add.error} />}
            <Button type="submit" className="justify-self-end" disabled={add.isPending}>{t('devices.add')}</Button>
          </form>}
      </DialogContent>
    </Dialog></>}
    columns={[
      { key: 'status', label: t('issue.status'), compact: true, value: device => <StatusBadge tone={TONE[device.status] ?? 'muted'}>{label(device)}</StatusBadge> },
      { key: 'hostname', wide: true, label: t('devices.hostname'), value: device =>
        <span className="block max-w-28 truncate 2xl:max-w-36" title={device.hostname}>{device.hostname || '—'}</span> },
      { key: 'local_ip', wide: true, label: t('devices.localIP'), value: device =>
        <span className="flex items-center gap-1.5 tabular-nums" title={device.local_ip.join(', ')}>
          <span className="max-w-28 truncate 2xl:max-w-32">{device.local_ip[0] || '—'}</span>
          {device.local_ip.length > 1 && <span className="text-xs text-muted-foreground">+{device.local_ip.length - 1}</span>}
        </span> },
      { key: 'public_ipv4', wide: true, label: t('devices.publicIPv4'), value: device =>
        <span className="whitespace-nowrap tabular-nums">{device.public_ipv4 || '—'}</span> },
      { key: 'public_ipv6', wide: true, label: t('devices.publicIPv6'), value: device =>
        <span className="block max-w-28 truncate tabular-nums 2xl:max-w-36" title={device.public_ipv6}>{device.public_ipv6 || '—'}</span> },
      { key: 'access', label: t('access.scope'), value: device =>
        <span className="whitespace-nowrap"><AccessLabel resource={device} /></span> },
      { key: 'version', label: t('v4.version'), value: device =>
        <span className="block max-w-24 truncate 2xl:max-w-40" title={device.client_version}>{device.client_version || '—'}</span> },
      { key: 'owner', label: t('v4.owner'), value: device => people.names.get(device.user_id) ?? device.user_id },
      { key: 'seen', label: t('v4.lastSeen'), value: device => device.last_seen_at ? fmtTime(device.last_seen_at) : '—' },
    ]}
    renderDetail={(device, close) => <DeviceCard key={device.id} names={people.names} d={device} me={me} latest={latest.data?.version} releaseUnavailable={latest.isError}
      setupCommand={setupCommands[device.id]} onSetup={rememberSetup} onDelete={() => { forgetSetup(device.id); close(); }} />} />;
}

function DeviceCard({ d, me, names, latest, releaseUnavailable, setupCommand, onSetup, onDelete }: { d: Device; me: User; names: Map<string, string>; latest?: string; releaseUnavailable: boolean; setupCommand?: string; onSetup: (id: string, command: string) => void; onDelete: () => void }) {
  const t = useT();
  const del = useDeleteDevice(d.id);
  const reset = useResetDevice(d.id, onSetup);
  const upgrade = useUpgradeDevice(d.id);
  const setScope = useSetDeviceHarnessScope(d.id);
  const canManage = canManageDevice(me, d);
  const owner = d.user_id === me.id;
  const scopes = { private: t('devices.harnessPrivate'), namespace: t('devices.harnessNamespace') };
  const tone = TONE[d.status] || 'muted';
  const label = d.status in TONE ? t(`devices.status.${d.status}`) : d.status;
  const meta = [d.id, me.role === 'admin' && d.user_id !== me.id && t('devices.metaUser', { id: d.user_id }), d.last_seen_at && t('devices.metaSeen', { at: fmtTime(d.last_seen_at) })].filter(Boolean).join(' · ');
  return <div className="grid min-w-0 gap-4">
  <Card data-device-id={d.id}>
    <CardHeader className="flex flex-wrap items-start justify-between gap-3">
      <div className="grid min-w-0 gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <StatusBadge tone={tone}>{label}</StatusBadge>
          {d.status !== 'pending' && <span className="text-sm text-muted-foreground">{t('devices.clientVersion', { version: d.client_version || t('devices.versionUnknown') })}</span>}
        </div>
        <CardDescription className="break-words text-xs tabular-nums [overflow-wrap:anywhere]">{meta}</CardDescription>
      </div>
      {canManage && <div className="flex flex-wrap gap-2">
        {canUpgradeDevice(d) && hasNewerRelease(d.client_version, latest) &&
          <Button variant="outline" size="sm" disabled={upgrade.isPending || isDeviceUpgrading(d)} onClick={() => upgrade.mutate()}>
            <ArrowUpCircle />{t('devices.upgradeTo', { version: latest! })}
          </Button>}
        <Confirm title={t(d.status === 'pending' ? 'devices.regenerateSetup' : 'devices.resetTitle')} description={t(d.status === 'pending' ? 'devices.regenerateSetupText' : 'devices.resetText')} onConfirm={() => reset.mutate()}>
          <Button variant="ghost" size="sm" disabled={reset.isPending}><RefreshCw />{t(d.status === 'pending' ? 'devices.regenerateSetup' : 'devices.reset')}</Button>
        </Confirm>
        <Confirm title={t('devices.deleteTitle')} description={t('devices.deleteText')} action={t('common.delete')} onConfirm={() => del.mutate(undefined, { onSuccess: onDelete })}>
          <Button variant="ghost" size="sm" className="text-destructive" disabled={del.isPending}><Trash2 />{t('common.delete')}</Button>
        </Confirm>
      </div>}
    </CardHeader>
    <CardContent>
      {reset.isError && <ErrorState error={reset.error} />}
      {upgrade.isError && <ErrorState error={upgrade.error} />}
      {del.isError && <ErrorState error={del.error} />}
      {d.status !== 'pending' && <dl className="mb-4 grid grid-cols-1 gap-4 border-b pb-4 text-sm [overflow-wrap:anywhere] sm:grid-cols-2">
        <div>
          <dt className="mb-1 text-xs text-muted-foreground">{t('devices.hostname')}</dt>
          <dd>{d.hostname || '—'}</dd>
        </div>
        <div>
          <dt className="mb-1 text-xs text-muted-foreground">{t('devices.sn')}</dt>
          <dd className="break-all font-mono text-[13px]">{d.sn || '—'}</dd>
        </div>
        <div>
          <dt className="mb-1 text-xs text-muted-foreground">{t('devices.localIP')}</dt>
          {d.local_ip.length ? d.local_ip.map(ip => <dd key={ip} className="text-[13px] tabular-nums">{ip}</dd>) : <dd>—</dd>}
        </div>
        <div>
          <dt className="mb-1 text-xs text-muted-foreground">{t('devices.publicIPv4')}</dt>
          <dd className="text-[13px] tabular-nums">{d.public_ipv4 || '—'}</dd>
        </div>
        <div>
          <dt className="mb-1 text-xs text-muted-foreground">{t('devices.publicIPv6')}</dt>
          <dd className="text-[13px] tabular-nums">{d.public_ipv6 || '—'}</dd>
        </div>
      </dl>}
      {d.status !== 'pending' && <DeviceMetrics device={d} />}
      <div className="mb-4 flex flex-wrap items-center justify-between gap-2 text-sm">
        <span className="font-medium">{t('devices.infoAccess')}</span>
        {canManage ? <ResourceAccess kind="devices" owner={d.user_id} names={names} resource={d} /> : <RoleLabel resource={d} />}
      </div>
      {canManage && releaseUnavailable && canUpgradeDevice(d) && <p className="mb-2 text-sm text-muted-foreground">{t('devices.releaseUnavailable')}</p>}
      {d.client_upgrade && <div className="mb-2 space-y-1 text-sm">
        <StatusBadge tone={d.client_upgrade.status === 'failed' ? 'bad' : isDeviceUpgrading(d) ? 'run' : 'ok'}>
          {t(`devices.upgrade.${d.client_upgrade.status}`, { version: d.client_upgrade.target_version })}
        </StatusBadge>
        {d.client_upgrade.error && <p className="break-words text-destructive">{d.client_upgrade.error}</p>}
      </div>}
      {canManage && d.status === 'online' && !d.client_version && <p className="mb-2 text-sm text-muted-foreground">{t('devices.upgradeLegacy')}</p>}
      {d.status === 'pending' ? setupCommand ? <div className="grid min-w-0 gap-3">
        <div className="space-y-1">
          <h3 className="text-sm font-medium">{t('devices.setupTitle')}</h3>
          <p className="text-sm text-muted-foreground">{t('devices.runSetup')}</p>
        </div>
        <CopyBlock text={setupCommand} copyLabel={t('devices.copySetup')} />
      </div> : canManage && <p className="text-sm text-muted-foreground">{t('devices.awaitImport')}</p> : d.harnesses.length ? <div>
        <h3 className="text-sm font-medium">{t('devices.harnessAccess')}</h3>
        {owner && <p className="mt-1 mb-2 text-xs text-muted-foreground">{t('devices.harnessHint')}</p>}
        {setScope.isError && <ErrorState error={setScope.error} />}
        <div className="divide-y">
          {d.harnesses.map(h => <div key={h.harness} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5 text-sm">
            <div className="flex min-w-0 items-center gap-2">
              <CliIcon id={h.harness} />
              <div className="min-w-0 [overflow-wrap:anywhere]">
                <span className="font-medium">{h.harness}</span>
                {h.version && <span className="ml-2 text-xs text-muted-foreground">{h.version}</span>}
                {!h.available && <span className="text-xs text-muted-foreground">{t('devices.notDetected')}</span>}
              </div>
            </div>
            {owner ? <Select items={scopes} value={h.scope} disabled={setScope.isPending}
              onValueChange={scope => { if (scope && scope !== h.scope) setScope.mutate({ harness: h.harness, scope }); }}>
              <SelectTrigger size="sm" aria-label={t('devices.harnessScope', { name: h.harness })}>
                {h.scope === 'private' ? <LockKeyhole /> : <Users />}<SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="private">{scopes.private}</SelectItem>
                <SelectItem value="namespace">{scopes.namespace}</SelectItem>
              </SelectContent>
            </Select> : <span className="text-xs text-muted-foreground">{h.scope === 'private' ? t('access.private') : scopes.namespace}</span>}
          </div>)}
        </div>
      </div> : <p className="text-sm text-muted-foreground">{t('devices.noHarnesses')}</p>}
    </CardContent>
  </Card>
  <DevicePorts device={d} names={names} owner={me.id === d.user_id} />
  </div>;
}

import { useEffect, useState } from 'react';
import { ArrowUpRight, Box, Terminal, MonitorSmartphone, Plus, RefreshCw, Server, Trash2 } from 'lucide-react';
import { ChannelStatus } from '@/components/ChannelStatus';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { SavedResourcePage } from '@/components/SavedResourcePage';
import { useListView } from '@/components/SavedViewPage';
import { deviceHref, navigate, nodeHref, workspaceHref } from '@/lib/workspace';
import { useLocale, useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import type { Device, User } from '@/lib/types';
import { canUseInNamespace } from '@/services/permissions';
import { useFilterPeople } from '@/services/users';
import { ImportNodes } from './ImportNodes';
import { DeviceCard, RegisterClient } from './NodeClient';
import { DevicePorts, SharedPorts } from './DevicePorts';
import { DeviceUsageSummary } from './DeviceMetrics';
import { useCreateDevice, useDevices } from '@/services/devices';
import { type Node, type NodeProcess, useNodeEvents, useNodes, useProcessLogs } from '@/services/nodes';

type Props = { me: User; viewKey: string; selected: string; clientID: string };
type Row = { id: string; node?: Node; device?: Device; category?: string };

function lifecycleActions({ phase, process }: Node['status']): ('start' | 'stop' | 'restart' | 'renew')[] {
  if (phase === 'Running') return process ? ['restart', 'stop'] : ['renew', 'restart', 'stop'];
  if (phase === 'Pending') return ['stop'];
  if (phase === 'Failed' && process) return ['start', 'stop'];
  return ['start'];
}

export function Nodes(props: Props) {
  // Keep credentials in memory across changes to the active saved view.
  const commands = useState<Record<string, string>>({});
  return <NodeList key={props.viewKey} {...props} commands={commands} />;
}

function NodeList({ me, viewKey, selected, clientID, commands: [commands, setCommands] }: Props & {
  commands: [Record<string, string>, React.Dispatch<React.SetStateAction<Record<string, string>>>];
}) {
  const user = me.id;
  const people = useFilterPeople(me);
  const t = useT();
  const state = useListView('node', viewKey);
  const { nodes, inventory, write, refresh } = useNodes(state.filters, !state.unresolved, state.category);
  const devices = useDevices(true, [], !state.unresolved);
  const rememberSetup = (id: string, command: string) => setCommands(current => ({ ...current, [id]: command }));
  const register = useCreateDevice(rememberSetup);
  useEffect(() => {
    if (!devices.data) return;
    const pending = new Set(devices.data.filter(d => d.status === 'pending').map(d => d.id));
    setCommands(current => {
      const keep = Object.entries(current).filter(([id]) => pending.has(id));
      return keep.length === Object.keys(current).length ? current : Object.fromEntries(keep);
    });
  }, [devices.data, setCommands]);
  const href = (id?: string) => id?.startsWith('client:')
    ? deviceHref({ id: id.slice(7), viewKey }) : nodeHref({ id, viewKey });
  const list = inventory.data ?? [];
  // Pending registrations and clients shared without node access have no visible node.
  const byID = new Map(devices.data?.map(d => [d.id, d]));
  const bySN = new Map(devices.data?.filter(d => d.sn).map(d => [d.sn, d]));
  const all: Row[] = list.map(node => {
    const device = byID.get(node.status.connections[0]?.deviceID) ?? bySN.get(node.metadata.uid);
    if (device) byID.delete(device.id);
    return { id: node.metadata.name, node, device, category: node.spec.category };
  });
  const standalone = Array.from(byID.values());
  for (const device of standalone) all.push({ id: 'client:' + device.id, device, category: device.category });
  const visible = new Set(nodes.data?.map(n => n.id));
  const matchesClient = (d: Device) => !state.filters.length || state.filters.some(group => group.every(({ field, value }) => {
    if (field === 'user_id') return d.user_id === value;
    if (field === 'status') return d.status === value;
    if (field === 'access') return value === 'namespace' ? canUseInNamespace(d) : value === 'shared' ? d.shared : !d.shared;
    return false;
  }));
  const rows = all.filter(row => row.node ? visible.has(row.id)
    : row.device && matchesClient(row.device) && (!state.category || row.category === state.category));
  const row = all.find(r => selected ? r.node?.metadata.name === selected : !!clientID && r.device?.id === clientID);
  const { node, device } = row ?? {};
  const title = (r: Row) => r.node?.metadata.name || r.device?.name || t('devices.unnamed');
  const current = node?.metadata.name ?? '';
  const status = node?.status;
  const events = useNodeEvents(status?.owner ? current : '', status?.phase ?? '', status?.process?.pid);
  const path = '/api/nodes/' + encodeURIComponent(current);
  const busy = write.isPending || ['Pending', 'Deleting'].includes(status?.phase ?? '');
  const connection = status?.connections[0];
  const reported = !!(node?.spec.pid || node?.spec.containerID);
  const parentDevice = reported && node?.spec.parentRef ? all.find(r => r.node?.metadata.name === node.spec.parentRef)?.device : undefined;
  const available = standalone.filter(d => d.user_id === user && d.status === 'pending');
  const providers = [...new Set(list.map(n => n.spec.provider))].sort();
  const phase = (value: string) => <StatusBadge tone={value === 'Running' ? 'ok' : 'muted'}>{value}</StatusBadge>;
  const compact = !!(selected || clientID);
  const actions = <>
    <Button size="icon-sm" variant="ghost" aria-label={t('nodes.refresh')} title={t('nodes.refresh')} onClick={() => { void refresh(); void devices.refetch(); }}><RefreshCw /></Button>
    <SharedPorts compact={compact} names={people.names} />
    <ImportNodes category={state.category} admin={me.role === 'admin'} onSetup={rememberSetup}>
      <RegisterClient me={me} names={people.names} commands={commands} onSetup={rememberSetup} />
    </ImportNodes>
  </>;
  const close = () => navigate(href());
  const card = device && <DeviceCard key={device.id} d={device} me={me} names={people.names}
    setupCommand={commands[device.id]} onSetup={rememberSetup} onDelete={() => {
      setCommands(current => {
        const next = { ...current };
        delete next[device.id];
        return next;
      });
      if (!node) close();
      else if (clientID) navigate(href(node.metadata.name));
    }} />;
  const detail = !node || !status ? (inventory.isPending || devices.isPending ? <Loading variant="detail" />
    : card ? <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">{card}</div>
    : inventory.error || devices.error ? <ErrorState error={inventory.error || devices.error} />
    : <p className="p-6 text-muted-foreground">{t('nodes.notFound')}</p>) :
    <div className="min-h-0 flex-1 overflow-auto p-4 text-sm sm:p-6">
      <div className="grid min-w-0 gap-5">
          <div className="flex flex-wrap items-center gap-2">
            <strong>{t(`nodes.${node.spec.type}`)}</strong>
            <span className="text-muted-foreground">{node.spec.provider} · {t(`nodes.${node.spec.management}`)}</span>
            {status.system && node.spec.type !== 'process' && <span>{t('nodes.self')}</span>}
            {phase(status.phase)}
            {status.owner && !status.system && <Confirm title={t('nodes.remove', { name: current })} action={t('common.delete')}
              description={node.spec.management === 'managed' ? t('nodes.destroy') : t('nodes.unregister')}
              onConfirm={() => write.mutate({ path, method: 'DELETE', body: { preconditions: { uid: node.metadata.uid } } }, { onSuccess: close })}>
              <Button size="sm" variant="ghost" className="ml-auto text-destructive" disabled={!!connection || !!device || write.isPending || status.phase === 'Deleting'} title={t('nodes.remove', { name: current })} aria-label={t('common.delete')}><Trash2 /></Button>
            </Confirm>}
          </div>
          <div className="space-y-1 break-words text-muted-foreground">
            {node.spec.parentRef && <p>{t('nodes.parent')} · <a className="rounded px-1 hover:bg-accent hover:text-foreground" href={href(node.spec.parentRef)}>{node.spec.parentRef}</a></p>}
            {node.spec.pid && <p className="break-all">PID · {node.spec.pid}　{node.spec.command}　{node.spec.cwd}</p>}
            {node.spec.containerID && <p className="break-all">ID · {node.spec.containerID}</p>}
            {status.sn && <p className="break-all">SN · {status.sn}</p>}
            {node.spec.providerRef && <p>{t('providers.title')} · {node.spec.providerRef} · {node.spec.region}</p>}
            {(status.externalID || status.externalIdentity) && <p className="break-all">{status.externalID || status.externalIdentity?.slice(-1)[0]}</p>}
            {status.expiresAt && <p>{t('nodes.expires')} {fmtTime(status.expiresAt)}</p>}
            {status.conditions?.map(c => <p key={c}>{c}</p>)}
            {status.containers.map(c => <p key={c.name}>{c.name} · {c.state}</p>)}
          </div>
          {status.process && <ProcessDetails key={node.metadata.uid} name={current} process={status.process} />}
          {status.owner && node.spec.management === 'managed' && <div className="flex flex-wrap gap-2">
            {lifecycleActions(status).map(action =>
              <Button key={action} disabled={action === 'stop' ? write.isPending : busy} size="sm" variant="outline"
                onClick={() => write.mutate({ path: path + '/' + action })}>{t(`nodes.${action}`)}</Button>)}
          </div>}
          {devices.error && <ErrorState error={devices.error} />}
          {status.owner === user && connection?.pending && <div className="flex flex-wrap items-center gap-2">
            <p className="break-all text-xs text-muted-foreground">{t('nodes.registrationHint')} <code>AGENTUSE_NODE_SN={status.sn}</code></p>
            {!connection.targetLocked && <Button size="sm" variant="outline" disabled={busy} onClick={() => write.mutate({ path: path + '/connections/' + connection.deviceID, method: 'DELETE' })}>{t('nodes.detach')}</Button>}
          </div>}
          {card}
          {parentDevice && <DevicePorts device={parentDevice} owner={parentDevice.user_id === user} names={people.names} nodeID={node.metadata.uid} />}
          {status.owner && !status.system && !reported && devices.isSuccess && !device && !connection && <div className="flex flex-wrap items-center gap-3 rounded-xl border p-4">
            <span className="mr-auto text-muted-foreground">{t('nodes.noClients')}</span>
            {status.owner === user && <Button size="sm" variant="outline" disabled={busy || register.isPending}
              onClick={() => register.mutate({ name: current, access: [], targetNodeID: node.metadata.uid })}>
              <Plus />{t('nodes.register')}
            </Button>}
            {register.isError && register.variables.targetNodeID === node.metadata.uid && <ErrorState error={register.error} />}
            {status.owner === user && !!available.length && <select aria-label={t('nodes.attach')} className="min-w-0 max-w-full rounded-md border bg-background p-2"
              disabled={busy || register.isPending} value="" onChange={e => write.mutate({ path: path + '/connections', body: { deviceID: e.target.value } })}>
              <option value="" disabled>{t('nodes.attach')}</option>
              {available.map(d => <option key={d.id} value={d.id}>{d.name} · {d.id}</option>)}
            </select>}
          </div>}
          {events.error && <ErrorState error={events.error} />}
          {!!events.data?.length && <div className="grid gap-2 border-t pt-3">
            <strong>{t('nodes.history')}</strong>
            {events.data.map(o => <div key={o.id} className="flex flex-wrap justify-between gap-1 text-xs text-muted-foreground">
              <span title={o.actorID}>{o.actorType} · {o.action} · {o.status}</span><span>{fmtTime(o.createdAt)}</span>
            </div>)}
          </div>}
          {write.error && <ErrorState error={write.error} />}
      </div>
    </div>;
  return <>
    <SavedResourcePage<Row> state={state} userID={user} list={{ data: rows, isSuccess: nodes.isSuccess && inventory.isSuccess && !devices.isPending,
      isPending: nodes.isPending || inventory.isPending || devices.isPending, isError: nodes.isError || inventory.isError, error: nodes.error || inventory.error }}
      selected={row?.id} href={href}
      pane={compact ? { detailLabel: row ? title(row) : selected || clientID, onClose: close, detail,
        resource: row && { id: row.id, category: row.category, editable: !!status?.owner && !status.system || (!node && (device?.user_id === user || me.role === 'admin')),
          pendingClientID: node ? undefined : device?.id } } : undefined}
      name={title} actions={actions} empty={t('nodes.empty')}
      error={people.error || (!row ? write.error || devices.error : null)}
      renderName={({ node, device }, name) => <>
        <span className="flex items-center gap-2">
          {!node ? <MonitorSmartphone className="size-4 shrink-0 text-muted-foreground" /> : node.spec.type === 'container'
            ? <Box className="size-4 shrink-0 text-muted-foreground" /> : node.spec.type === 'process' ? <Terminal className="size-4 shrink-0 text-muted-foreground" /> : <Server className="size-4 shrink-0 text-muted-foreground" />}
          <span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>
        </span>
        {node?.status.process?.kind === 'channel' && node.status.process.state && <ChannelStatus state={node.status.process.state} />}
        {device && <DeviceUsageSummary device={device} />}
      </>}
      fields={[
        { value: 'type', label: t('nodes.type'), choices: new Map([['machine', t('nodes.machine')], ['container', t('nodes.container')], ['process', t('nodes.process')]]) },
        { value: 'status', label: t('nodes.links'), choices: new Map((['online', 'offline', 'pending'] as const).map(status => [status, t(`devices.status.${status}`)])) },
        { value: 'user_id', label: t('v4.owner'), choices: people.names },
        { value: 'access', label: t('access.scope'), choices: new Map([
          ['private', t('access.private')], ['shared', t('access.shared')], ['namespace', t('access.namespaceUse')],
        ]) },
        { value: 'provider', label: t('nodes.provider'), choices: new Map(providers.map(p => [p, p])) },
        { value: 'management', label: t('nodes.management'), choices: new Map([['managed', t('nodes.managed')], ['observed', t('nodes.observed')]]) },
      ]}
      columns={[
        { key: 'phase', label: t('item.status'), compact: true, value: ({ node, device }) => <div className="flex flex-wrap items-center gap-1.5">
          {node && phase(node.status.phase)}
          {device && <StatusBadge tone={device.status === 'online' ? 'ok' : device.status === 'pending' ? 'warn' : 'muted'}>
            {t(`devices.status.${device.status}`)}
          </StatusBadge>}
        </div> },
        { key: 'type', label: t('nodes.type'), value: ({ node }) => node ? t(`nodes.${node.spec.type}`) : '—' },
        { key: 'provider', label: t('nodes.provider'), value: ({ node }) => node?.spec.provider || '—' },
        { key: 'parent', label: t('nodes.parent'), wide: true, value: ({ node }) => node?.spec.parentRef || '—' },
        { key: 'management', label: t('nodes.management'), value: ({ node }) => node ? t(`nodes.${node.spec.management}`) : '—' },
        { key: 'local_ip', label: t('devices.localIP'), wide: true, value: ({ device }) => device?.local_ip.join(', ') || '—' },
        { key: 'version', label: t('nodes.links'), value: ({ device }) => device?.client_version || '—' },
        { key: 'owner', label: t('v4.owner'), wide: true, value: ({ node, device }) => people.names.get(device?.user_id || node?.status.owner || '') || '—' },
      ]} />
  </>;
}

function ProcessDetails({ name, process }: { name: string; process: NodeProcess }) {
  const zh = useLocale() === 'zh';
  const [open, setOpen] = useState(false);
  const logs = useProcessLogs(name, open);
  return <div className="grid min-w-0 gap-3">
    {process.kind === 'channel' && <div className="flex flex-wrap items-center gap-2">
      <a className="-ml-2 inline-flex items-center gap-1 rounded-md px-2 py-1 hover:bg-accent" href={workspaceHref('/settings/channels/' + encodeURIComponent(process.name))}>
        {zh ? '聊天渠道' : 'Chat channel'} · {process.name}<ArrowUpRight className="size-4" />
      </a>
      {process.state && <ChannelStatus state={process.state} />}
    </div>}
    <div className="flex flex-wrap gap-x-5 gap-y-2">
      <span>PID · {process.pid ?? '—'}</span>
      <span>CPU · {process.cpuPercent == null ? '—' : process.cpuPercent.toFixed(1) + '%'}</span>
      <span>RSS · {process.rssBytes == null ? '—' : (process.rssBytes / 1048576).toFixed(1) + ' MiB'}</span>
      <span>{zh ? '重启次数' : 'Restarts'} · {process.restarts}</span>
      {process.startedAt && <span>{zh ? '启动于' : 'Started'} · {fmtTime(process.startedAt)}</span>}
    </div>
    <details onToggle={e => setOpen(e.currentTarget.open)}>
      <summary className="cursor-pointer">{zh ? '进程日志' : 'Process logs'}</summary>
      {open && (logs.isPending ? <Loading /> : logs.error ? <ErrorState error={logs.error} />
        : <pre className="mt-2 max-h-56 overflow-auto rounded-lg bg-muted p-3">{logs.data || (zh ? '暂无日志' : 'No logs yet')}</pre>)}
    </details>
  </div>;
}

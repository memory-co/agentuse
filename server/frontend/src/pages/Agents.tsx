import { useMemo, useRef, useState, type ReactNode } from 'react';
import { AgentAvatar } from '@/components/AgentAvatar';
import { AgentAvatarPicker } from '@/components/AgentAvatarPicker';
import { SavedViewPage, useListView } from '@/components/SavedViewPage';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { runSummaryStyles } from '@/components/runStatus';
import { agentHref, navigate, workspaceHref } from '@/lib/workspace';
import { useFilterPeople } from '@/services/users';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { ArrowUpRight, ChevronDown, History, Layers, Plus, Trash2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandInput, CommandList, CommandItem, CommandEmpty } from '@/components/ui/command';
import { RuntimeModelInput } from '@/components/RuntimeModelInput';
import { RuntimePicker, type RuntimeOptions } from '@/components/RuntimePicker';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { AccessLabel, ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { canUseInNamespace, canUse, type Grant } from '@/services/permissions';
import type { Agent, AgentVersion, User, RuntimeDevice, AssetRef } from '@/lib/types';
import { useLocale, useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { useAgent, useAgents, useAgentVersions, useRecentAgentRuns, useDeleteAgent, useSaveAgent, type AgentRuntime } from '@/services/agents';
import { useRuntimeDevices } from '@/services/devices';
import { useAssets, useAssetVersions, type Asset } from '@/services/assets';

let runtimeRowID = 0;
const runtimeRow = (runtime?: AgentRuntime) => ({ id: ++runtimeRowID, device_id: runtime?.device_id ?? '', harness: runtime?.harness ?? '', model: runtime?.model ?? '' });
type RuntimeRow = ReturnType<typeof runtimeRow>;
function agentForm(agent?: Agent, version?: AgentVersion) {
  const config = version ?? agent;
  return {
    id: agent?.id ?? '', name: config?.name ?? '', avatar: config?.avatar ?? '', description: config?.description ?? '',
    manager: runtimeRow(config?.manager), executors: config?.executors?.map(runtimeRow) ?? [runtimeRow()],
    instructions: config?.instructions ?? '', assets: config?.assets ?? [],
    access: [] as Grant[],
  };
}
type AgentForm = ReturnType<typeof agentForm>;

function RuntimeFields({ row, onChange, options, label }: {
  row: RuntimeRow; onChange: (row: RuntimeRow) => void; options: RuntimeOptions; label: string;
}) {
  const t = useT();
  return <div className="grid min-w-0 flex-1 grid-cols-1 gap-2 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
    <RuntimePicker label={label} value={row} options={options}
      onChange={runtime => onChange({ ...row, ...runtime, model: '' })} />
    <RuntimeModelInput key={`${row.device_id}/${row.harness}`} label={`${label} · ${t('run.model')}`}
      disabled={!row.device_id || !row.harness}
      runtime={options.devices?.find(d => d.id === row.device_id)?.harnesses.find(h => h.harness === row.harness)}
      value={row.model} onChange={model => onChange({ ...row, model })} />
  </div>;
}

function AgentSidebar({ agentID, children }: { agentID: string; children?: ReactNode }) {
  const t = useT();
  const locale = useLocale();
  const runs = useRecentAgentRuns(agentID);
  const time = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
  return <aside className="min-w-0 border-t pt-5 @min-[56rem]:border-t-0 @min-[56rem]:border-l @min-[56rem]:pt-0 @min-[56rem]:pl-5">
    <h2 className="mb-2 flex h-8 items-center gap-2"><History className="size-4 text-muted-foreground" />{t('agents.recentRuns')}</h2>
    {runs.isPending ? <Loading variant="list" /> : runs.isError ? <ErrorState error={runs.error} />
      : !runs.data.length ? <p className="text-muted-foreground">{t('agents.noRuns')}</p>
      : <ol className="-mx-2 max-h-96 divide-y overflow-y-auto px-2">{runs.data.slice(0, 10).map(run => {
        const { Icon, className } = runSummaryStyles[run.status];
        const title = run.conversation_title || t('agents.untitled');
        const started = new Date(run.created_at * 1000);
        const href = workspaceHref('/explorer/conversations/' + encodeURIComponent(run.conversation_id) + '?message=' + encodeURIComponent(run.first_message_id));
        return <li key={run.id}>
          <a href={href} target="_blank" rel="noopener noreferrer" title={title + ' · ' + t('agents.openRun')}
            className="group -mx-2 grid gap-1.5 rounded-lg px-2 py-3 hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring">
            <span className="flex min-w-0 items-center justify-between gap-2">
              <span className="truncate">{title}</span>
              <ArrowUpRight className="size-4 shrink-0 text-muted-foreground group-hover:text-foreground" />
              <span className="sr-only">{t('agents.openRun')}</span>
            </span>
            <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-muted-foreground">
              <span className={cn('inline-flex items-center gap-1 rounded', className)}><Icon className="size-3.5" />{t(`run.status.${run.status}`)}</span>
              <span className="min-w-0 flex-1 truncate" title={run.harness}>{run.harness}</span>
              <time dateTime={started.toISOString()} className="tabular-nums">{time.format(started)}</time>
            </span>
          </a>
        </li>;
      })}</ol>}
    {children}
  </aside>;
}

function AgentConfiguration({ agent, devices, assets }: {
  agent: Agent | AgentVersion; devices?: RuntimeDevice[]; assets?: Asset[];
}) {
  const t = useT();
  const runtimeName = (runtime: AgentRuntime) => [
    devices?.find(device => device.id === runtime.device_id)?.name ?? runtime.device_id,
    runtime.harness, runtime.model,
  ].filter(Boolean).join(' · ');
  return <div className="grid min-w-0 gap-2 [overflow-wrap:anywhere]">
    {agent.description && <p>{agent.description}</p>}
    {agent.manager && <div className="grid gap-2">
      <div><h3>{t('agents.manager')}</h3><p>{runtimeName(agent.manager)}</p></div>
      <div><h3>{t('agents.executors')}</h3>
        <ul>{agent.executors?.map((runtime, index) => <li key={index}>{runtimeName(runtime)}</li>)}</ul>
      </div>
    </div>}
    {agent.instructions && <div>
      <h3>{t('agents.instructions')}</h3>
      <p className="max-h-32 overflow-auto whitespace-pre-wrap">{agent.instructions}</p>
    </div>}
    {!!agent.assets?.length && <div><h3 className="mb-2">{t('agents.assets')}</h3><ul className="space-y-1">
      {agent.assets.map(ref => <li key={ref.asset_id}>{assets?.find(item => item.id === ref.asset_id)?.name ?? ref.asset_id} · v{ref.asset_version}</li>)}
    </ul></div>}
  </div>;
}

function AgentOverview({ agent, devices }: { agent: Agent; devices?: RuntimeDevice[] }) {
  const t = useT();
  const assets = useAssets();
  return <section className="grid max-w-3xl gap-4 [overflow-wrap:anywhere]">
    <p className="flex items-center gap-2 break-all text-muted-foreground">
      <AgentAvatar avatar={agent.avatar} size={40} />@{agent.id} · v{agent.version}
    </p>
    <AgentConfiguration agent={agent} devices={devices} assets={assets.data} />
    <div className="flex items-center justify-between gap-2 border-y py-3">
      <span>{t('access.scope')}</span><RoleLabel resource={agent} />
    </div>
  </section>;
}

function AgentHistory({ agent, devices, assets, disabled, onUse }: {
  devices?: RuntimeDevice[]; assets?: Asset[];
  agent: Agent; disabled: boolean; onUse: (version: AgentVersion) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const history = useAgentVersions(open ? agent.id : '');
  return <section className="mt-4 border-t pt-3">
    <h2>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}
        className="-mx-2 flex w-[calc(100%+1rem)] items-center gap-2 rounded-lg px-2 py-2 font-semibold hover:bg-muted">
        <Layers className="size-4 text-muted-foreground" />{t('agents.history')}
        <span aria-live="polite" className="ml-auto font-normal text-muted-foreground tabular-nums">v{agent.version}</span>
        <ChevronDown className={cn('size-4 text-muted-foreground', open && 'rotate-180')} />
      </button>
    </h2>
    {open && (history.isPending ? <Loading /> : history.isError ? <ErrorState error={history.error} /> :
      <div className="max-h-96 divide-y overflow-auto">
        {history.data.map(version => <details key={version.id} className="group py-2">
          <summary className="flex list-none items-center gap-2 rounded-md p-1 hover:bg-muted">
            <AgentAvatar avatar={version.avatar} size={28} />
            <span className="min-w-0">
              <span className="block truncate">v{version.version} · {version.name}</span>
              <span className="block text-muted-foreground">{new Date(version.created_at * 1000).toLocaleString()}</span>
            </span>
            <ChevronDown className="ml-auto size-4 text-muted-foreground group-open:rotate-180" />
          </summary>
          <div className="my-2 rounded-md bg-panel p-2">
            <AgentConfiguration agent={version} devices={devices} assets={assets} />
          </div>
          <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={() => {
            onUse(version);
            setOpen(false);
          }}>{t('agents.useVersion')}</Button>
        </details>)}
      </div>)}
  </section>;
}

function AgentEditor({ agent, canManage = true, userID, devices, names, onClose }: RuntimeOptions & {
  agent?: Agent; canManage?: boolean; onClose: () => void;
}) {
  const t = useT();
  const latestForm = useMemo(() => agentForm(agent), [agent]);
  const [draft, setDraft] = useState<{ base: Agent | null; form: AgentForm }>();
  const editor = useRef<HTMLElement>(null);
  const [processingPhoto, setProcessingPhoto] = useState(false);
  const save = useSaveAgent();
  const remove = useDeleteAgent();
  const assets = useAssets();
  const form = draft?.form ?? latestForm;
  const owner = agent?.user_id ?? userID;
  // The picker API already checks the editor. A new binding must also be usable by the agent owner.
  const options = { userID, names, devices: userID === owner ? devices : devices?.map(d => ({
    ...d, harnesses: d.harnesses.filter(h => h.scope === 'namespace'),
  })).filter(d => d.harnesses.length) };
  const busy = save.isPending || remove.isPending || processingPhoto;
  const canSubmit = (!agent || !!draft) && !!form.name.trim() && !!form.manager.harness
    && form.executors.length > 0 && form.executors.every(row => row.harness) && !busy && !assets.isPending;

  function changeForm(update: (current: AgentForm) => AgentForm) {
    setDraft(current => ({
      base: current?.base ?? agent ?? null,
      form: update(current?.form ?? latestForm),
    }));
  }

  function setField<Key extends keyof AgentForm>(key: Key, value: AgentForm[Key]) {
    changeForm(current => ({ ...current, [key]: value }));
  }

  function resetDraft() {
    setDraft(undefined);
    save.reset();
  }

  function submit() {
    const { manager, executors, ...fields } = form;
    const runtime = (row: RuntimeRow) => ({ device_id: row.device_id, harness: row.harness, model: row.model.trim() });
    save.mutate({
      draft: { ...fields, manager: runtime(manager), executors: executors.map(runtime) },
      editing: draft?.base ?? null,
    }, { onSuccess: () => agent ? resetDraft() : onClose() });
  }

  const settings = <section ref={editor} className="grid w-full max-w-3xl min-w-0 gap-4">
    {assets.isLoading && <Loading />}
    {agent && <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="break-all text-muted-foreground">@{agent.id}</p>
        {canManage && <Confirm title={t('agents.deleteTitle', { name: agent.name })} description={t('agents.deleteText')} action={t('common.delete')}
          onConfirm={() => remove.mutate(agent.id, { onSuccess: onClose })}>
          <Button variant="ghost" size="icon-sm" className="text-destructive" aria-label={t('common.delete')} disabled={busy}><Trash2 /></Button>
        </Confirm>}
      </div>
      {remove.isError && <ErrorState error={remove.error} />}
    </>}
    <form className="grid gap-4" onSubmit={event => {
      event.preventDefault();
      if (canSubmit) submit();
    }}>
      <fieldset disabled={busy} className="grid min-w-0 gap-3">
        <AgentAvatarPicker value={form.avatar} onChange={value => setField('avatar', value)} onBusy={setProcessingPhoto} />
        <div className={cn('grid gap-3', !agent && 'sm:grid-cols-2')}>
          {!agent && <label className="grid gap-1">
            {t('agents.id')}
            <Input placeholder={t('agents.idPlaceholder')} value={form.id} onChange={event => setField('id', event.target.value)} />
          </label>}
          <label className="grid gap-1">
            {t('common.name')}
            <Input placeholder={t('agents.namePlaceholder')} required value={form.name} onChange={event => setField('name', event.target.value)} />
          </label>
        </div>
        <label className="grid gap-1">
          {t('common.description')}
          <Input value={form.description} onChange={event => setField('description', event.target.value)} />
        </label>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span>{t('access.title')}</span>
          {!agent ? <ResourceAccess kind="agents" owner={owner} names={names} value={form.access} onChange={value => setField('access', value)} />
            : canManage ? <ResourceAccess kind="agents" owner={owner} names={names} resource={agent} />
              : <RoleLabel resource={agent} />}
        </div>
        <fieldset className="grid min-w-0 gap-2 rounded-lg border px-3 pb-3">
          <legend className="px-1">{t('agents.manager')}</legend>
          <p className="text-muted-foreground">{t('agents.managerHint')}</p>
          <RuntimeFields row={form.manager} label={t('agents.manager')} options={options}
            onChange={manager => setField('manager', manager)} />
        </fieldset>
        <fieldset className="grid min-w-0 gap-2 rounded-lg border px-3 pb-3">
          <legend className="px-1">{t('agents.executors')}</legend>
          <p className="text-muted-foreground">{t('agents.executorsHint')}</p>
          {form.executors.map((row, index) => <div className="flex items-start gap-2" key={row.id}>
            <RuntimeFields row={row} label={`${t('agents.executors')} ${index + 1}`} options={options}
              onChange={updated => changeForm(current => ({
                ...current, executors: current.executors.map(item => item.id === row.id ? updated : item),
              }))} />
            <Button type="button" variant="ghost" size="icon" aria-label={t('agents.removeExecutor')} disabled={form.executors.length === 1}
              onClick={() => changeForm(current => ({ ...current, executors: current.executors.filter(item => item.id !== row.id) }))}><Trash2 /></Button>
          </div>)}
          <Button type="button" variant="outline" size="sm" className="w-fit" disabled={form.executors.length >= 64}
            onClick={() => { const row = runtimeRow(); changeForm(current => ({ ...current, executors: [...current.executors, row] })); }}>
            <Plus />{t('agents.addExecutor')}
          </Button>
        </fieldset>
        <label className="grid gap-1">
          {t('agents.instructions')}
          <Textarea rows={6} value={form.instructions} onChange={event => setField('instructions', event.target.value)} />
        </label>
        <Popover>
          <PopoverTrigger render={<Button type="button" variant="outline" className="w-fit justify-start" />}>{t('agents.assetCount', { count: form.assets.length })}</PopoverTrigger>
          <PopoverContent align="start" className="w-96 max-w-[calc(100vw-2rem)]">
            <Command><CommandInput placeholder={t('agents.searchAssets')} /><CommandList>
              <CommandEmpty>{t('agents.noAssets')}</CommandEmpty>
              {assets.data?.filter(a => userID === owner ? canUse(a) : a.owner === owner || canUseInNamespace(a)).map(a => {
                const selected = form.assets.some(ref => ref.asset_id === a.id);
                return <CommandItem key={a.id} value={`${a.name} ${a.id} ${t(`asset.${a.kind}`)}`}
                  disabled={!selected && form.assets.length >= 64}
                  onSelect={() => changeForm(f => ({ ...f, assets: selected ? f.assets.filter(ref => ref.asset_id !== a.id)
                    : [...f.assets, { asset_id: a.id, asset_version: a.current_version }] }))}>
                  <span>{selected ? '✓' : '○'}</span>{a.name}<span className="ml-auto text-muted-foreground">{t(`asset.${a.kind}`)} · v{a.current_version}</span>
                </CommandItem>;
              })}
            </CommandList></Command>
          </PopoverContent>
        </Popover>
        {form.assets.length > 0 && <p className="text-muted-foreground">{t('agents.assetHint')}</p>}
        {assets.isError && <ErrorState error={assets.error} />}
        {form.assets.map(ref => <AssetBinding key={ref.asset_id} binding={ref} asset={assets.data?.find(a => a.id === ref.asset_id)}
          onChange={version => changeForm(f => ({ ...f, assets: version === undefined ? f.assets.filter(a => a.asset_id !== ref.asset_id)
            : f.assets.map(a => a.asset_id === ref.asset_id ? { ...a, asset_version: version } : a) }))} />)}
      </fieldset>
      {save.isError && <ErrorState error={save.error} />}
      <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
        {agent && <p className="text-muted-foreground">{t('agents.versionHint')}</p>}
        <div className="ml-auto flex gap-2">
          <Button type="button" variant="outline" disabled={busy || (!!agent && !draft)} onClick={agent ? resetDraft : onClose}>{t('common.cancel')}</Button>
          <Button type="submit" disabled={!canSubmit}>{t(agent ? 'agents.publish' : 'common.create')}</Button>
        </div>
      </div>
    </form>
  </section>;

  if (!agent) return settings;
  return <>
    {settings}
    <AgentSidebar agentID={agent.id}>
      <AgentHistory agent={agent} devices={devices} assets={assets.data} disabled={busy} onUse={version => {
        setDraft({ base: agent, form: agentForm(agent, version) });
        save.reset();
        editor.current?.scrollIntoView({ block: 'start' });
      }} />
    </AgentSidebar>
  </>;
}

function agentHarnesses(agent: Agent) {
  const runtimes = [...(agent.manager ? [agent.manager] : []), ...(agent.executors ?? [])];
  return [...new Set(runtimes.map(runtime => runtime.harness))];
}

export function Agents({ me, id, viewKey }: { me: User; id: string; viewKey: string }) {
  const t = useT();
  const state = useListView('agent', viewKey);
  const agents = useAgents(state.filters, !state.unresolved, state.category);
  const rows = agents.data ?? [];
  const detail = useAgent(state.unresolved ? '' : id, rows.find(agent => agent.id === id));
  const agent = detail.data;
  const canManage = me.role === 'admin' || agent?.user_id === me.id;
  const people = useFilterPeople(me);
  const devices = useRuntimeDevices();
  const [creating, setCreating] = useState(false);
  const harnesses = new Set([
    ...rows.flatMap(agentHarnesses),
    ...(devices.data ?? []).flatMap(device => device.harnesses.map(runtime => runtime.harness)),
  ]);
  const exit = () => navigate(agentHref({ viewKey }));
  const deviceStatus = devices.isLoading ? <Loading /> : devices.isError ? <ErrorState error={devices.error} /> : null;

  return <>
    <SavedViewPage state={state} userID={me.id}
      fields={[
        { value: 'user_id', label: t('item.creator'), choices: people.names },
        { value: 'access', label: t('access.scope'), choices: new Map([
          ['private', t('access.private')], ['shared', t('access.shared')], ['namespace', t('access.namespaceUse')],
        ]) },
        { value: 'harness', label: t('v4.harness'), choices: new Map([...harnesses].sort().map(name => [name, name])) },
      ]}
      actions={<Button size="sm" onClick={() => setCreating(true)}><Plus />{t('agents.newTitle')}</Button>}
      results={agents.isSuccess && <span className="tabular-nums">{t('v4.results', { count: rows.length })}</span>}
      resource={agent && { id: agent.id, category: agent.category, editable: canManage }}
      detailLabel={agent?.name || id} onClose={exit}
      detail={id ? detail.isPending ? <Loading variant="detail" /> : detail.isError ? <ErrorState error={detail.error} />
        : agent && <div className="@container min-h-0 flex-1 overflow-auto p-4 sm:p-6">
          {deviceStatus}
          <div className="grid grid-cols-1 items-start gap-6 @min-[56rem]:grid-cols-[minmax(0,48rem)_minmax(18rem,1fr)]">
            {canManage || agent.access_role === 'editor'
              ? <AgentEditor key={agent.id} canManage={canManage} agent={agent} userID={me.id} names={people.names} devices={devices.data} onClose={exit} />
              : <>
                <AgentOverview agent={agent} devices={devices.data} />
                {canUse(agent) && <AgentSidebar agentID={agent.id} />}
              </>}
          </div>
        </div> : undefined}>
      {people.error && <ErrorState error={people.error} />}
      {agents.isPending ? <Loading variant="list" /> : agents.isError ? <ErrorState error={agents.error} /> : !rows.length
        ? <p className="p-4 text-muted-foreground">{t(state.filters.length ? 'v4.empty' : 'agents.empty')}</p>
        : <Table className="workspace-table">
          <TableHeader><TableRow>
            <TableHead>{t('common.name')}</TableHead>
            <TableHead>{t('v4.harness')}</TableHead>
            {!id && <>
              <TableHead className="hidden md:table-cell">{t('v4.version')}</TableHead>
              <TableHead className="hidden md:table-cell">{t('access.scope')}</TableHead>
              <TableHead className="hidden md:table-cell">{t('item.creator')}</TableHead>
            </>}
          </TableRow></TableHeader>
          <TableBody>{rows.map(row => {
            const href = agentHref({ id: row.id, viewKey });
            return <TableRow key={row.id} data-state={id === row.id ? 'selected' : undefined} className="cursor-pointer"
              onClick={event => { if (!(event.target as HTMLElement).closest('a')) navigate(href); }}>
              <TableCell className="whitespace-normal">
                <a href={href} aria-current={id === row.id ? 'page' : undefined} className="flex min-h-8 items-center gap-2 focus-visible:outline-ring">
                  <AgentAvatar avatar={row.avatar} size={32} />
                  <span className="min-w-0 break-words">{row.name || row.id}<span className="block font-normal text-muted-foreground">@{row.id}</span></span>
                </a>
              </TableCell>
              <TableCell className="whitespace-normal break-words">{agentHarnesses(row).join(', ') || '—'}</TableCell>
              {!id && <>
                <TableCell className="hidden md:table-cell">v{row.version}</TableCell>
                <TableCell className="hidden md:table-cell"><AccessLabel resource={row} /></TableCell>
                <TableCell className="hidden md:table-cell">{people.names.get(row.user_id) ?? row.user_id}</TableCell>
              </>}
            </TableRow>;
          })}</TableBody>
        </Table>}
    </SavedViewPage>
    <Dialog open={creating} onOpenChange={setCreating}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl" aria-describedby={undefined}>
        <DialogTitle>{t('agents.newTitle')}</DialogTitle>
        {deviceStatus}
        <AgentEditor userID={me.id} names={people.names} devices={devices.data} onClose={() => setCreating(false)} />
      </DialogContent>
    </Dialog>
  </>;
}

function AssetBinding({ binding, asset, onChange }: { binding: AssetRef; asset?: Asset; onChange: (version?: number) => void }) {
  const t = useT();
  const name = asset?.name ?? binding.asset_id;
  const readable = !!asset && asset.access_role !== 'viewer';
  const versions = useAssetVersions(binding.asset_id, readable);
  return <div className="flex flex-wrap items-center gap-2">
    <span className="min-w-0 flex-1 truncate">{name}</span>
    {readable && versions.isPending && <Loading />}
    {versions.isError && <ErrorState error={versions.error} />}
    <select className="rounded-md border px-2 py-1" disabled={!readable} aria-label={name + ' · ' + t('v4.version')} value={binding.asset_version}
      onChange={event => onChange(Number(event.target.value))}>
      {!versions.data?.some(v => v.version === binding.asset_version) && <option value={binding.asset_version}>v{binding.asset_version}</option>}
      {versions.data?.map(v => <option key={v.id} value={v.version}>v{v.version}</option>)}
    </select>
    <Button variant="ghost" size="icon-sm" type="button" aria-label={t('agents.removeAsset') + ' ' + name} onClick={() => onChange()}><Trash2 /></Button>
  </div>;
}

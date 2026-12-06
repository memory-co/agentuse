import { useState } from 'react';
import { Catalog } from '@/components/Catalog';
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog';
import { Trash2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandInput, CommandList, CommandItem, CommandEmpty } from '@/components/ui/command';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import type { Agent, AgentVersion, User, Device } from '@/lib/types';
import { t, useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { useAgents, useAgentVersions, useDeleteAgent, useSaveAgent, useUpdateAgentVisibility } from '@/services/agents';
import { useDevices } from '@/services/devices';
import { useSkillCatalogVersions, useSkills } from '@/services/skills';

// 运行时 = 某台 device + 上面可用并已开启的某个 harness,下拉框的值写成 "device_id/harness"。
type Runtime = { device_id: string; harness: string };
const rtKey = (r: Runtime) => `${r.device_id}/${r.harness}`;
const parseRt = (k: string): Runtime => { const i = k.indexOf('/'); return { device_id: k.slice(0, i), harness: k.slice(i + 1) }; };
const runtimesOf = (devices: Device[] | undefined, userId: string) =>
  (devices || []).filter(d => d.user_id === userId).flatMap(d => d.harnesses.filter(h => h.available && h.enabled).map(h => ({
    key: rtKey({ device_id: d.id, harness: h.harness }),
    label: `${d.name} · ${h.harness}${d.status === 'online' ? '' : t('agents.offline')}`,
  })));

function VisibilitySelect({ value, onChange, disabled }: { value: Agent['visibility']; onChange: (value: Agent['visibility']) => void; disabled?: boolean }) {
  const t = useT();
  const items = [
    { value: 'private' as const, label: t('agents.visibility.private') },
    { value: 'workspace' as const, label: t('agents.visibility.workspace') },
  ];
  return <Select value={value} items={items} onValueChange={next => { if (next) onChange(next); }} disabled={disabled}>
    <SelectTrigger aria-label={t('agents.visibility')} className="w-full sm:w-auto"><SelectValue /></SelectTrigger>
    <SelectContent alignItemWithTrigger={false}>
      {items.map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
    </SelectContent>
  </Select>;
}

function RuntimeSelect({ value, onChange, devices, userId, className }: { value: string; onChange: (v: string) => void; devices?: Device[]; userId: string; className?: string }) {
  const t = useT();
  const options = runtimesOf(devices, userId);
  // 当前选的运行时已经不能用了(harness 被关掉或本机没了):照样显示出来，标成不可用，不能再选
  const stale = value && devices && !options.some(o => o.key === value) ? (() => {
    const rt = parseRt(value);
    return { key: value, label: `${devices.find(d => d.id === rt.device_id)?.name ?? rt.device_id} · ${rt.harness}${t('agents.unavailable')}` };
  })() : null;
  const items = [...(stale ? [stale] : []), ...options].map(option => ({ value: option.key, label: option.label }));
  return <Select value={value || null} items={items} onValueChange={next => onChange(next ?? '')}>
    <SelectTrigger className={cn("w-full", className, stale && 'text-destructive')} title={stale ? t('agents.unavailableHint') : undefined}><SelectValue placeholder={t('agents.pickRuntime')} /></SelectTrigger>
    <SelectContent alignItemWithTrigger={false}>
      {stale && <SelectItem value={stale.key} disabled>{stale.label}</SelectItem>}
      {options.map(o => <SelectItem key={o.key} value={o.key}>{o.label}</SelectItem>)}
      {!options.length && <p className="px-2 py-1.5 text-sm text-muted-foreground">{t('agents.noRuntimes')}</p>}
    </SelectContent>
  </Select>;
}


export function Agents({ me }: { me: User }) {
 const t = useT();
 const agents = useAgents();
 const devices = useDevices();
 const skills = useSkills();
 const [editorOpen, setEditorOpen] = useState(false);
 const versions = useSkillCatalogVersions(editorOpen ? skills.data : []);
 const empty = {id:'',name:'',description:'',runtime:'',model:'',instructions:'',skills:[] as string[],visibility:'private' as Agent['visibility']};
 const [form,setForm] = useState(empty);
 const [editing,setEditing] = useState<Agent|null>(null);
 const [historyID,setHistoryID] = useState('');
 const history = useAgentVersions(historyID);
 function load(a:Agent,v?:AgentVersion){setEditorOpen(true);setEditing(a);setForm({id:a.id,name:v?.name??a.name,description:v?.description??a.description,runtime:rtKey({device_id:v?.device_id??a.device_id??'',harness:v?.harness??a.harness}),model:v?.model??a.model??'',instructions:v?.instructions??a.instructions??'',skills:(v?.skills??a.skills??[]).map(s=>s.skill_version_id),visibility:a.visibility});}
 const save = useSaveAgent();
 const del = useDeleteAgent();
 const updateVisibility = useUpdateAgentVisibility();
 const canManage = (agent: Agent) => me.role === 'admin' || agent.user_id === me.id;
 const submit = () => {
  const { runtime, skills: skillVersionIds, ...fields } = form;
  const draft = { ...fields, ...parseRt(runtime), skillVersionIds };
  save.mutate({ draft, editing, versions: versions.data }, { onSuccess: () => { setForm(empty); setEditing(null); setEditorOpen(false); } });
 };
 const name = (agent: Agent) => agent.name || agent.id;
 const entries = agents.data ?? [];
 const harnesses = [...new Set(entries.map(agent => agent.harness))].filter(Boolean).sort();
 return <>
  <Catalog title={t('nav.rail.agents')} helpSection="agents" entries={entries} identify={agent => agent.id} name={name}
    empty={agents.isPending ? <Loading /> : agents.isError ? <ErrorState error={agents.error} /> : entries.length === 0 ? t('agents.empty') : undefined}
    badges={agent => <span className="block text-xs font-normal text-muted-foreground">@{agent.id}</span>}
    actions={<Button size="sm" onClick={() => { save.reset(); setForm(empty); setEditing(null); setEditorOpen(true); }}>{t('agents.newTitle')}</Button>}
    personal={[{ id: 'mine', label: t('v4.mine'), matches: agent => agent.user_id === me.id }]}
    shared={[{ id: 'all', label: t('v4.all'), matches: () => true }, ...harnesses.map(harness => ({
      id: 'harness:' + harness, label: harness, matches: (agent: Agent) => agent.harness === harness,
    }))]}
    columns={[
      { key: 'harness', label: t('v4.harness'), value: agent => agent.harness, compact: true },
      { key: 'version', label: t('v4.version'), value: agent => 'v' + agent.version },
      { key: 'visibility', label: t('agents.visibility'), value: agent => t(`agents.visibility.${agent.visibility}`) },
      { key: 'owner', label: t('v4.owner'), value: agent => agent.user_id === me.id ? t('v4.me') : agent.user_id },
    ]}
    detail={agent => <section className="grid gap-4">
      <div className="grid gap-1 text-sm"><p className="break-all text-muted-foreground">@{agent.id} · v{agent.version}</p>
        <p>{agent.description}</p><p>{agent.device_id && <>{devices.data?.find(device => device.id === agent.device_id)?.name || agent.device_id} · </>}{agent.harness}</p>
        {agent.model && <p>{t('run.model')} · {agent.model}</p>}
      </div>
      <div className="grid gap-2 border-y py-3 text-sm">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="font-medium">{t('agents.visibility')}</span>
          {canManage(agent) ? <VisibilitySelect value={agent.visibility} disabled={updateVisibility.isPending}
            onChange={visibility => updateVisibility.mutate({ id: agent.id, visibility })} /> : t(`agents.visibility.${agent.visibility}`)}
        </div>
        {canManage(agent) && <p className="text-muted-foreground">{t('agents.visibilityHint')}</p>}
        {updateVisibility.isError && updateVisibility.variables?.id === agent.id && <ErrorState error={updateVisibility.error} />}
      </div>
      {!!agent.skills?.length && <div><h3 className="mb-2 font-medium">{t('agents.skills')}</h3><ul className="space-y-1 text-sm">
        {agent.skills?.map(skill => <li key={skill.skill_version_id}>{skills.data?.find(item => item.id === skill.skill_id)?.current_version.name ?? skill.skill_id}</li>)}
      </ul></div>}
      <div className="flex flex-wrap gap-1">
        {canManage(agent) && <><Button variant="outline" size="sm" onClick={() => { save.reset(); load(agent); }}>{t('common.edit')}</Button>
          <Confirm title={t('agents.deleteTitle', { name: agent.name })} description={t('agents.deleteText')} action={t('common.delete')} onConfirm={() => del.mutate(agent.id)}>
            <Button variant="ghost" size="icon" className="size-8 text-destructive" aria-label={t('common.delete')}><Trash2 /></Button>
          </Confirm>
          <Button variant="outline" size="sm" aria-expanded={historyID === agent.id} onClick={() => setHistoryID(historyID === agent.id ? '' : agent.id)}>{t('agents.history')}</Button>
        </>}
      </div>
      {del.isError && <ErrorState error={del.error} />}
      {canManage(agent) && historyID === agent.id && (history.isPending ? <Loading /> : history.isError ? <ErrorState error={history.error} /> : <div className="grid gap-2">
        {history.data.map(version => <details key={version.id} className="rounded-md border p-2 text-sm">
          <summary>v{version.version} · {version.name} · {new Date(version.created_at * 1000).toLocaleString()}</summary>
          <pre className="my-2 max-h-64 overflow-auto whitespace-pre-wrap break-words text-xs">{JSON.stringify(version, null, 2)}</pre>
          <Button variant="outline" size="sm" onClick={() => load(agent, version)}>{t('agents.useVersion')}</Button>
        </details>)}
      </div>)}
    </section>}
  />
  <Dialog open={editorOpen} onOpenChange={setEditorOpen}><DialogContent className="sm:max-w-3xl">
    <DialogTitle>{editing ? t('agents.publishTitle') : t('agents.newTitle')}</DialogTitle>
    <DialogDescription>{t('agents.newText')}</DialogDescription>
  <form className="grid gap-3" onSubmit={e=>{e.preventDefault();submit();}}>
   <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)_minmax(0,1.5fr)]">
    <Input aria-label={t('agents.id')} placeholder={t('agents.idPlaceholder')} value={form.id} disabled={!!editing} onChange={e=>setForm({...form,id:e.target.value})}/>
    <Input aria-label={t('common.name')} placeholder={t('agents.namePlaceholder')} required value={form.name} onChange={e=>setForm({...form,name:e.target.value})}/>
    <RuntimeSelect className="min-w-0" value={form.runtime} onChange={runtime=>setForm({...form,runtime})} devices={devices.data} userId={editing?.user_id??me.id}/>
   </div>
   {!editing && <div className="grid gap-1 text-sm">
    <div className="flex flex-wrap items-center justify-between gap-2">
     <span className="font-medium">{t('agents.visibility')}</span>
     <VisibilitySelect value={form.visibility} onChange={visibility => setForm({ ...form, visibility })} />
    </div>
    <p className="text-muted-foreground">{t('agents.visibilityHint')}</p>
   </div>}
   <Input aria-label={t('common.description')} placeholder={t('common.description')} value={form.description} onChange={e=>setForm({...form,description:e.target.value})}/>
   <Input aria-label={t('run.model')} placeholder={t('agents.optionalModel')} value={form.model} onChange={e=>setForm({...form,model:e.target.value})}/>
   <Textarea aria-label={t('agents.instructions')} placeholder="AGENTS.md" rows={6} value={form.instructions} onChange={e=>setForm({...form,instructions:e.target.value})}/>
   <Popover><PopoverTrigger render={<Button type="button" variant="outline" className="w-fit justify-start" />}>{t('agents.skillCount', { count: form.skills.length })}</PopoverTrigger><PopoverContent align="start" className="w-96 max-w-[calc(100vw-2rem)]"><Command><CommandInput placeholder={t('agents.searchSkills')}/><CommandList><CommandEmpty>{t('agents.noSkills')}</CommandEmpty>{versions.data?.filter(v=>skills.data?.find(s=>s.id===v.skill_id)?.user_id===(editing?.user_id??me.id)).map(v=><CommandItem key={v.id} value={`${v.name} v${v.version} ${v.id}`} onSelect={()=>setForm(f=>({...f,skills:f.skills.includes(v.id)?f.skills.filter(id=>id!==v.id):[...f.skills.filter(id=>versions.data?.find(x=>x.id===id)?.skill_id!==v.skill_id),v.id]}))}><span className="mr-2">{form.skills.includes(v.id)?'✓':'○'}</span>{v.name} · v{v.version} <span className="ml-2 text-xs text-muted-foreground">{v.skill_id.slice(0,8)}</span></CommandItem>)}</CommandList></Command></PopoverContent></Popover>
   {form.skills.map(id=><div key={id} className="text-sm">{versions.data?.find(v=>v.id===id)?.name??id} · v{versions.data?.find(v=>v.id===id)?.version??'?'} <Button variant="ghost" type="button" onClick={()=>setForm({...form,skills:form.skills.filter(x=>x!==id)})}>×</Button></div>)}
   {versions.isError&&<ErrorState error={versions.error}/>}
   {save.isError&&<ErrorState error={save.error}/>}
   <div className="flex gap-2"><Button type="submit" disabled={!form.runtime||save.isPending||versions.isPending}>{editing?t('agents.publish'):t('common.create')}</Button><Button type="button" variant="outline" onClick={()=>setEditorOpen(false)}>{t('common.cancel')}</Button></div>
  </form>
  </DialogContent></Dialog>
 </>;
}

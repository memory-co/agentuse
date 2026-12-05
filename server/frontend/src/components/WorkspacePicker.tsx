import { useState } from 'react';
import { Check, ChevronDown, Layers, Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ErrorState } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { navigate, workspaceHref } from '@/lib/workspace';
import { useCreateWorkspace, type Workspace } from '@/services/workspaces';

type WorkspaceOptionsProps = {
  active?: Workspace;
  workspaces: Workspace[];
  canCreate: boolean;
};

export function WorkspacePicker({ compact, ...options }: WorkspaceOptionsProps & { compact?: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { active } = options;
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button variant="outline" size={compact ? 'icon-sm' : 'sm'} className={compact ? 'shrink-0 font-semibold' : 'max-w-[40%] shrink-0'} aria-label={t('workspace.switch')} />}>
      {compact ? active?.name.slice(0, 1).toUpperCase() || <Layers /> : <><Layers /><span className="truncate">{active?.name ?? t('workspace.switch')}</span><ChevronDown /></>}
    </PopoverTrigger>
    <PopoverContent align="end" className="w-64 max-w-[calc(100vw-1.5rem)] p-2">
      <WorkspaceOptions {...options} onPick={() => setOpen(false)} />
    </PopoverContent>
  </Popover>;
}

export function WorkspaceOptions({ active, workspaces, canCreate, onPick }: WorkspaceOptionsProps & { onPick: () => void }) {
  const t = useT();
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const create = useCreateWorkspace();
  const choose = (id: string) => {
    onPick();
    if (id !== active?.workspace_id) navigate(workspaceHref('/explorer', id));
  };
  return <div>
    <div className="max-h-48 overflow-auto sm:max-h-64">
      {workspaces.map(workspace => <Button key={workspace.workspace_id} variant="ghost" size="sm"
        className="w-full justify-start" onClick={() => choose(workspace.workspace_id)}>
        <Check className={workspace.workspace_id === active?.workspace_id ? '' : 'invisible'} />
        <span className="truncate">{workspace.name}</span>
      </Button>)}
    </div>
    {canCreate && (creating
      ? <form className="grid gap-2 border-t p-2" onSubmit={event => {
        event.preventDefault();
        if (name.trim() && !create.isPending) create.mutate(name.trim(), { onSuccess: workspace => { setName(''); setCreating(false); choose(workspace.workspace_id); } });
      }}>
        <Input value={name} onChange={event => setName(event.target.value)} aria-label={t('workspace.name')} placeholder={t('workspace.name')} maxLength={191} />
        <Button type="submit" size="sm" disabled={!name.trim() || create.isPending}>{t('workspace.create')}</Button>
        {create.isError && <ErrorState error={create.error} />}
      </form>
      : <Button variant="ghost" size="sm" className="w-full justify-start" onClick={() => setCreating(true)}><Plus />{t('workspace.create')}</Button>)}
  </div>;
}

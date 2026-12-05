import { useId, useState } from 'react';
import { Building2, Check, ChevronDown, Plus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ErrorState } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { navigate, workspaceHref } from '@/lib/workspace';
import { useCreateWorkspace, type Workspace } from '@/services/workspaces';

type WorkspacePickerProps = {
  active?: Workspace;
  workspaces: Workspace[];
  canCreate: boolean;
  onPick: () => void;
};

export function WorkspacePicker(options: WorkspacePickerProps) {
  const t = useT();
  const optionsId = useId();
  const [expanded, setExpanded] = useState(false);
  const name = options.active?.name;
  return <div>
    <Button variant="ghost" size="sm" className="h-9 w-full justify-start gap-2 px-2.5"
      aria-label={name ? t('workspace.switchCurrent', { name }) : t('workspace.switch')}
      aria-controls={expanded ? optionsId : undefined} aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>
      <Building2 className="text-muted-foreground" />
      <span>{t('workspace.title')}</span>
      <span className="ml-auto min-w-0 truncate text-xs text-muted-foreground" title={name}>{name}</span>
      <ChevronDown className={expanded ? 'rotate-180 text-muted-foreground' : 'text-muted-foreground'} />
    </Button>
    {expanded && <div id={optionsId} className="mx-0.5 mt-0.5 rounded-lg border bg-panel p-1">
      <WorkspaceOptions {...options} />
    </div>}
  </div>;
}

function WorkspaceOptions({ active, workspaces, canCreate, onPick }: WorkspacePickerProps) {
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
        className="w-full justify-start" aria-current={workspace.workspace_id === active?.workspace_id ? 'true' : undefined}
        onClick={() => choose(workspace.workspace_id)}>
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

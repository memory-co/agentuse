import { useState } from 'react';
import { Building2, Check, ChevronRight, Plus } from 'lucide-react';
import { profileFlyoutPosition } from '@/components/profile-flyout';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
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
  const name = options.active?.name;
  return <Popover>
    <PopoverTrigger openOnHover delay={150} closeDelay={120}
      aria-label={name ? t('workspace.switchCurrent', { name }) : t('workspace.switch')}
      render={<Button variant="ghost" size="sm" className="h-8 w-full justify-start gap-2 rounded-md px-2.5 data-[popup-open]:bg-accent" />}>
      <Building2 className="text-muted-foreground" />
      <span>{t('workspace.title')}</span>
      <span className="ml-auto min-w-0 truncate text-xs text-muted-foreground" title={name}>{name}</span>
      <ChevronRight className="text-muted-foreground" />
    </PopoverTrigger>
    <PopoverContent {...profileFlyoutPosition} className="max-h-[min(60dvh,24rem)] w-48 max-w-[calc(100vw-1rem)] overflow-y-auto p-1">
      <PopoverTitle className="sr-only">{t('workspace.switch')}</PopoverTitle>
      <WorkspaceOptions {...options} />
    </PopoverContent>
  </Popover>;
}

export function WorkspaceOptions({ active, workspaces, canCreate, onPick }: WorkspacePickerProps) {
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

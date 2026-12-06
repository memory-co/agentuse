import { useState } from 'react';
import { LogOut } from 'lucide-react';
import { ProfileLanguageMenu } from '@/components/ProfileLanguageMenu';
import { WorkspacePicker } from '@/components/WorkspacePicker';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';
import { useNavigationSurface } from '@/lib/navigation';
import type { User } from '@/lib/types';
import { useLogout } from '@/services/session';
import type { Workspace } from '@/services/workspaces';

export function ProfileAvatar({ name }: { name: string }) {
  const initial = Array.from(name.trim())[0]?.toUpperCase() || '?';
  return <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full bg-secondary text-xs font-semibold text-secondary-foreground">{initial}</span>;
}

export function ProfileMenu({ me, workspace, workspaces, canCreate }: {
  me: User; workspace?: Workspace; workspaces: Workspace[]; canCreate: boolean;
}) {
  const t = useT();
  const mobile = useNavigationSurface() === 'mobile';
  const [open, setOpen] = useState(false);
  const logout = useLogout();
  const avatar = <ProfileAvatar name={me.name.trim() || me.id} />;
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="ghost" className="rounded-full border border-input bg-background p-0 hover:bg-accent data-[popup-open]:bg-accent"
      aria-label={t('v4.profile')} title={t('v4.profile')} />}>
      {avatar}
    </PopoverTrigger>
    <PopoverContent className="max-h-[min(70dvh,29rem)] w-64 max-w-[calc(100vw-1.5rem)] gap-1 overflow-y-auto rounded-xl p-1.5"
      side={mobile ? 'bottom' : 'right'} align="end" sideOffset={8}>
      <div className="flex items-center gap-2.5 border-b px-2.5 py-2.5">
        {avatar}<PopoverTitle className="min-w-0 truncate font-semibold">{me.name || me.id}</PopoverTitle>
      </div>
      <WorkspacePicker active={workspace} workspaces={workspaces} canCreate={canCreate} onPick={() => setOpen(false)} />
      <ProfileLanguageMenu />
      <div className="mt-0.5 border-t pt-1">
        <Button size="sm" variant="ghost" className="w-full justify-start" onClick={() => logout.mutate()}><LogOut />{t('nav.logout')}</Button>
      </div>
    </PopoverContent>
  </Popover>;
}

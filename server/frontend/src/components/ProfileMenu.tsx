import { useState } from 'react';
import { useDecisions } from '@/services/decisions';
import { ListChecks, Building2, ChevronDown, ChevronRight, Globe, LogOut, Settings } from 'lucide-react';
import { ProfileLanguageMenu } from '@/components/ProfileLanguageMenu';
import { WorkspaceOptions, WorkspacePicker } from '@/components/WorkspacePicker';
import { Button, buttonVariants } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { locales, setLocale, useLocale, useT } from '@/lib/i18n';
import { useNavigationSurface } from '@/lib/navigation';
import type { User } from '@/lib/types';
import { workspaceHref } from '@/lib/workspace';
import { useLogout } from '@/services/session';
import type { Workspace } from '@/services/workspaces';

function ProfileAvatar({ name }: { name: string }) {
  const initial = Array.from(name.trim())[0]?.toUpperCase() || '?';
  return <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full bg-secondary text-secondary-foreground">{initial}</span>;
}

type ProfileMenuProps = {
  me: User; workspace?: Workspace; workspaces: Workspace[]; canCreate: boolean;
};

export function ProfileMenu({ me, workspace, workspaces, canCreate, settingsActive }: ProfileMenuProps & { settingsActive?: boolean }) {
  const t = useT();
  const mobile = useNavigationSurface() === 'mobile';
  const [open, setOpen] = useState(false);
  const logout = useLogout();
  const close = () => setOpen(false);
  const workspaceOptions = { active: workspace, workspaces, canCreate, onPick: close };
  const count = useDecisions(me.id, 'count').data?.total ?? 0;
  const decisions = workspace && <div className="border-b pb-1">
    <a href={workspaceHref('/explorer/decisions?view_key=pending')} onClick={close}
      className="flex min-h-9 items-center gap-2 rounded-md px-2.5 text-sm hover:bg-accent">
      <ListChecks className="size-4 text-muted-foreground" />{t('decision.mine')}
      <span className="ml-auto" />
      {count > 0 && <span className="rounded-full bg-amber-500/15 px-2 text-xs font-semibold text-amber-800 dark:text-amber-300">{count}</span>}
      <ChevronRight className="size-4 text-muted-foreground" />
    </a>
  </div>;
  const avatar = <ProfileAvatar name={me.name.trim() || me.id} />;
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="ghost" className="rounded-full border border-input bg-background p-0 hover:bg-accent data-[popup-open]:bg-accent max-sm:size-11"
      aria-label={t('v4.profile')} title={t('v4.profile')} />}>
      <span className="relative">{avatar}
        {count > 0 && <span className="absolute -right-0.5 -top-0.5 size-2.5 rounded-full border-2 border-background bg-red-500" />}
      </span>
    </PopoverTrigger>
    <PopoverContent className="max-h-[min(70dvh,29rem)] w-64 max-w-[calc(100vw-1.5rem)] gap-1 overflow-y-auto rounded-xl p-1.5 max-sm:max-h-[min(70dvh,var(--available-height))] max-sm:w-72 max-sm:rounded-2xl max-sm:p-2"
      side={mobile ? 'bottom' : 'right'} align="end" sideOffset={8}>
      {mobile ? <MobileProfileOptions me={me} workspace={workspace} workspaces={workspaces} canCreate={canCreate} onSelect={close} decisions={decisions} /> : <>
        <div className="flex items-center gap-2.5 border-b px-2.5 py-2.5">
          {avatar}<PopoverTitle className="min-w-0 truncate">{me.name || me.id}</PopoverTitle>
        </div>
        {decisions}
        <WorkspacePicker {...workspaceOptions} />
      </>}
      {workspace && <a href={workspaceHref('/settings')} onClick={close} aria-current={settingsActive ? 'page' : undefined}
        className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'h-8 w-full justify-start gap-2 rounded-md px-2.5 aria-[current=page]:bg-nav-active max-sm:min-h-9' })}>
        <Settings className="text-muted-foreground" aria-hidden="true" />{t('nav.settings')}
      </a>}
      {mobile ? <MobileProfileLanguage /> : <ProfileLanguageMenu />}
      <div className="mt-0.5 border-t pt-1">
        <Button size="sm" variant="ghost" className="w-full justify-start max-sm:min-h-9" disabled={logout.isPending} onClick={() => logout.mutate()}><LogOut />{t('nav.logout')}</Button>
      </div>
    </PopoverContent>
  </Popover>;
}

function MobileProfileOptions({ me, workspace, workspaces, canCreate, onSelect, decisions }: ProfileMenuProps & { decisions: React.ReactNode; onSelect: () => void }) {
  const t = useT();
  const identity = <>
    <ProfileAvatar name={me.name.trim() || me.id} />
    <span className="grid min-w-0 flex-1">
      <span className="truncate font-semibold">{me.name || me.id}</span>
      <span className="truncate text-muted-foreground">{me.email}</span>
    </span>
  </>;
  return <>
    <PopoverTitle className="sr-only">{t('v4.profile')}</PopoverTitle>
    {workspace ? <a href={workspaceHref('/settings/profile')} onClick={onSelect}
      className="flex min-h-12 items-center gap-2.5 rounded-lg px-2.5 py-1.5 hover:bg-accent focus-visible:outline-ring">
      {identity}<ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    </a> : <div className="flex min-h-12 items-center gap-2.5 px-2.5 py-1.5">{identity}</div>}
    {decisions}
    <details className="group rounded-lg open:bg-muted/50">
      <summary className="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-lg px-2.5 hover:bg-accent focus-visible:outline-ring [&::-webkit-details-marker]:hidden"
        aria-label={workspace ? t('workspace.switchCurrent', { name: workspace.name }) : t('workspace.switch')}>
        <Building2 className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span>{t('workspace.title')}</span>
        <span className="ml-auto min-w-0 truncate text-muted-foreground">{workspace?.name}</span>
        <ChevronDown className="size-4 shrink-0 text-muted-foreground group-open:rotate-180" aria-hidden="true" />
      </summary>
      <div className="px-1 pb-1 [&_button]:min-h-9">
        <WorkspaceOptions active={workspace} workspaces={workspaces} canCreate={canCreate} onPick={onSelect} />
      </div>
    </details>
  </>;
}

function MobileProfileLanguage() {
  const t = useT();
  const locale = useLocale();
  return <div role="group" aria-label={t('profile.language')} className="flex flex-wrap items-center justify-between gap-1 px-2.5">
    <span className="flex items-center gap-2"><Globe className="size-4 text-muted-foreground" aria-hidden="true" />{t('profile.language')}</span>
    <div className="flex items-center gap-0.5">
      {locales.map(language => <Button key={language.value} size="sm" variant={locale === language.value ? 'secondary' : 'ghost'}
        className="min-h-9" aria-pressed={locale === language.value} lang={language.value === 'zh' ? 'zh-CN' : 'en'}
        onClick={() => setLocale(language.value)}>{language.label}</Button>)}
    </div>
  </div>;
}

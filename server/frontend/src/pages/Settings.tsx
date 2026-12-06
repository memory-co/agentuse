import { useState } from 'react';
import { ArrowUpCircle, BookOpen, Building2, ChevronDown, ChevronRight, Globe, ListOrdered, LogOut, Settings2, Settings as SettingsIcon, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { DocumentTopics } from '@/components/DocumentTopics';
import { ProfileAvatar } from '@/components/ProfileMenu';
import { WorkspaceOptions } from '@/components/WorkspacePicker';
import { platformDocs } from '@/help/platform';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Input } from '@/components/ui/input';
import { ErrorState } from '@/components/Shared';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import { useLogout } from '@/services/session';
import { useRenameWorkspace, type Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { workspaceHref } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import { locales, setLocale, useLocale, useT } from '@/lib/i18n';

export type SettingsSection = 'profile' | 'navigation' | 'general' | 'members' | 'harnesses' | 'server' | 'design';

type SettingsGroup = { title: string; pages: { id: SettingsSection; label: string; icon: LucideIcon }[] };

function useSettingsNavigation(section: string | undefined, workspaceAdmin: boolean, instanceAdmin: boolean) {
  const t = useT();
  const groups: SettingsGroup[] = [
    { title: t('v4.personalSettings'), pages: [
      { id: 'profile', label: t('v4.profile'), icon: UserRound },
      { id: 'navigation', label: t('navigation.title'), icon: ListOrdered },
    ] },
    { title: t('workspace.title'), pages: [
      { id: 'general', label: t('v4.general'), icon: Settings2 },
      ...(workspaceAdmin ? [{ id: 'members' as const, label: t('workspace.membersNav'), icon: UsersRound }] : []),
    ] },
    { title: t('v4.connection'), pages: [{ id: 'harnesses', label: t('nav.harnesses'), icon: Terminal }] },
    { title: t('v4.platform'), pages: [
      ...(instanceAdmin ? [{ id: 'server' as const, label: t('nav.upgrades'), icon: ArrowUpCircle }] : []),
      { id: 'design', label: t('platform.designDocs'), icon: BookOpen },
    ] },
  ];
  const pages = groups.flatMap(group => group.pages);
  return {
    groups,
    active: pages.find(page => page.id === section) ?? pages.find(page => page.id === (workspaceAdmin ? 'members' : 'profile'))!,
  };
}

function SettingsLinks({ groups, active, onSelect }: { groups: SettingsGroup[]; active?: SettingsSection; onSelect?: () => void }) {
  return <div className="space-y-3 sm:space-y-5">
    {groups.map(group => <section key={group.title} className="space-y-0.5">
      <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{group.title}</h2>
      {group.pages.map(({ id, label, icon: Icon }) => <a key={id}
        className={buttonVariants({ variant: id === active ? 'secondary' : 'ghost', size: 'sm', className: 'w-full justify-start max-sm:min-h-9' })}
        href={workspaceHref(id === 'design' ? '/settings/design/view' : '/settings/' + id)}
        onClick={onSelect} aria-current={id === active ? 'page' : undefined}>
        <Icon strokeWidth={1.75} />{label}
      </a>)}
    </section>)}
  </div>;
}

export function MobileSettingsMenu({ displayed, section, me, workspace, workspaces, instanceAdmin }: {
  displayed: boolean; section?: string; me: User; workspace: Workspace; workspaces: Workspace[]; instanceAdmin: boolean;
}) {
  const t = useT();
  const locale = useLocale();
  const logout = useLogout();
  const [open, setOpen] = useState(false);
  const { groups, active } = useSettingsNavigation(section, me.role === 'admin', instanceAdmin);
  const close = () => setOpen(false);
  const profileActive = displayed && active.id === 'profile';
  const links = groups.map(group => ({ ...group, pages: group.pages.filter(page => page.id !== 'profile') }));
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="outline" className={cn('size-11 rounded-full', displayed && 'bg-accent')}
      aria-label={t('nav.settings')} title={t('nav.settings')} />}>
      <SettingsIcon className="size-5" strokeWidth={1.9} />
    </PopoverTrigger>
    <PopoverContent align="end" sideOffset={8} className="max-h-[min(80dvh,var(--available-height))] w-72 max-w-[calc(100vw-1.5rem)] gap-2 overflow-y-auto rounded-2xl p-2">
      <PopoverTitle className="sr-only">{t('nav.settings')}</PopoverTitle>
      <a href={workspaceHref('/settings/profile')} onClick={close} aria-current={profileActive ? 'page' : undefined}
        className="flex min-h-12 items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left hover:bg-accent focus-visible:outline-ring aria-[current=page]:bg-accent">
        <ProfileAvatar name={me.name.trim() || me.id} />
        <span className="grid min-w-0 flex-1">
          <span className="truncate font-semibold">{me.name || me.id}</span>
          <span className="truncate text-xs text-muted-foreground">{me.email}</span>
        </span>
        <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      </a>
      <details className="group rounded-lg open:bg-muted/50">
        <summary className="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-lg px-2.5 text-sm hover:bg-accent focus-visible:outline-ring [&::-webkit-details-marker]:hidden"
          aria-label={t('workspace.switchCurrent', { name: workspace.name })}>
          <Building2 className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span>{t('workspace.title')}</span>
          <span className="ml-auto min-w-0 truncate text-xs text-muted-foreground">{workspace.name}</span>
          <ChevronDown className="size-4 shrink-0 text-muted-foreground group-open:rotate-180" aria-hidden="true" />
        </summary>
        <div className="px-1 pb-1 [&_button]:min-h-9">
          <WorkspaceOptions active={workspace} workspaces={workspaces} canCreate={instanceAdmin} onPick={close} />
        </div>
      </details>
      <div className="border-y py-2">
        <SettingsLinks groups={links} active={displayed ? active.id : undefined} onSelect={close} />
      </div>
      <div role="group" aria-label={t('profile.language')} className="flex flex-wrap items-center justify-between gap-1 px-2.5">
        <span className="flex items-center gap-2"><Globe className="size-4 text-muted-foreground" aria-hidden="true" />{t('profile.language')}</span>
        <div className="flex items-center gap-0.5">
          {locales.map(language => <Button key={language.value} size="sm" variant={locale === language.value ? 'secondary' : 'ghost'}
            className="min-h-9" aria-pressed={locale === language.value} lang={language.value === 'zh' ? 'zh-CN' : 'en'}
            onClick={() => setLocale(language.value)}>{language.label}</Button>)}
        </div>
      </div>
      <Button size="sm" variant="ghost" className="min-h-9 w-full justify-start" disabled={logout.isPending} onClick={() => logout.mutate()}>
        <LogOut />{t('nav.logout')}
      </Button>
    </PopoverContent>
  </Popover>;
}

export function Settings({ section, designTopic, me, instanceAdmin, workspace }: {
  section?: string; designTopic?: string; me: User; instanceAdmin: boolean; workspace: Workspace;
}) {
  const t = useT();
  const locale = useLocale();
  const { groups, active } = useSettingsNavigation(section, me.role === 'admin', instanceAdmin);
  const showDesign = active.id === 'design';
  const content = active.id === 'harnesses' ? <Harnesses />
    : active.id === 'members' ? <Users me={me} />
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral key={workspace.workspace_id} workspace={workspace} admin={me.role === 'admin'} />
    : <div className="grid gap-3">
      <p className="font-medium">{me.name}</p>
      <p className="break-all text-sm text-muted-foreground">{me.id}</p>
      <p className="break-all text-sm text-muted-foreground">{me.email}</p>
      <select className="w-fit rounded-md border p-2 text-sm" aria-label={t('profile.language')} value={locale} onChange={event => setLocale(event.target.value === 'zh' ? 'zh' : 'en')}>
        {locales.map(language => <option key={language.value} value={language.value}>{language.label}</option>)}
      </select>
    </div>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <aside className="workspace-subnav hidden sm:block">
      <div className="workspace-pane-header bg-sidebar text-sm font-semibold">{t('nav.settings')}</div>
      <div className="p-2.5 pt-4"><SettingsLinks groups={groups} active={active.id} /></div>
    </aside>
    <section className={cn('min-h-0 min-w-0 flex-1', showDesign ? 'flex flex-col overflow-hidden' : 'overflow-auto')}>
      <header className={cn("workspace-pane-header justify-between", !showDesign && "hidden sm:flex")}>
        <div className="inline-flex items-center gap-2 text-sm font-medium">
          <Building2 className="size-4 text-muted-foreground" strokeWidth={1.75} />{workspace.name}
          {showDesign && <><span className="text-muted-foreground" aria-hidden="true">/</span><h1 className="font-semibold">{active.label}</h1></>}
        </div>
      </header>
      {showDesign ? <DocumentTopics label={t('platform.designTopics')} topicID={designTopic} topics={platformDocs[locale]}
        hrefFor={id => workspaceHref('/settings/design/' + id)} /> : <div className="mx-auto grid max-w-5xl gap-5 p-4 sm:px-8 sm:py-7">
        {active.id !== 'members' && <h1 className="text-lg font-semibold tracking-tight">{active.label}</h1>}{content}
      </div>}
    </section>
  </div>;
}

function WorkspaceGeneral({ workspace, admin }: { workspace: Workspace; admin: boolean }) {
  const t = useT();
  const [name, setName] = useState(workspace.name);
  const rename = useRenameWorkspace(workspace.workspace_id);
  return <form className="grid max-w-lg gap-3" onSubmit={event => {
    event.preventDefault();
    if (name.trim()) rename.mutate(name.trim());
  }}>
    <label className="grid gap-2 text-sm">{t('workspace.name')}
      <Input maxLength={191} value={name} readOnly={!admin} onChange={event => setName(event.target.value)} />
    </label>
    {admin && <Button type="submit" size="sm" className="w-fit" disabled={rename.isPending || !name.trim() || name.trim() === workspace.name}>{t('workspace.rename')}</Button>}
    {rename.isError && <ErrorState error={rename.error} />}
  </form>;
}

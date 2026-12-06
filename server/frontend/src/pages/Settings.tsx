import { useState, type ReactNode } from 'react';
import { ArrowUpCircle, BookOpen, Building2, ListOrdered, Settings2, Settings as SettingsIcon, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { DocumentTopics } from '@/components/DocumentTopics';
import { platformDocs } from '@/help/platform';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Input } from '@/components/ui/input';
import { ErrorState } from '@/components/Shared';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import { useRenameWorkspace, type Workspace } from '@/services/workspaces';
import { useSetUpPassword } from '@/services/session';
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

export function MobileSettingsMenu({ displayed, section, workspaceAdmin, instanceAdmin, account }: {
  displayed: boolean; section?: string; workspaceAdmin: boolean; instanceAdmin: boolean; account: ReactNode;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { groups, active } = useSettingsNavigation(section, workspaceAdmin, instanceAdmin);
  return <Popover open={open} onOpenChange={setOpen}>
    <PopoverTrigger render={<Button size="icon-lg" variant="outline" className={cn('size-11 rounded-full', displayed && 'bg-accent')}
      aria-label={t('nav.settings')} title={t('nav.settings')} />}>
      <SettingsIcon className="size-5" strokeWidth={1.9} />
    </PopoverTrigger>
    <PopoverContent align="end" sideOffset={8} className="max-h-[min(80dvh,37rem)] w-64 max-w-[calc(100vw-1.5rem)] overflow-y-auto rounded-2xl p-2">
      <div className="flex items-center justify-between gap-2 border-b px-2 pb-1">
        <PopoverTitle className="font-semibold">{t('nav.settings')}</PopoverTitle>{account}
      </div>
      <SettingsLinks groups={groups} active={displayed ? active.id : undefined} onSelect={() => setOpen(false)} />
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
      {me.email ? <p className="break-all text-sm text-muted-foreground">{me.email}</p> : <SetUpEmailSignIn />}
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

function SetUpEmailSignIn() {
  const t = useT();
  const setup = useSetUpPassword();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  return <form className="grid max-w-sm gap-3 rounded-xl border p-4" onSubmit={event => {
    event.preventDefault();
    if (!setup.isPending) setup.mutate({ email: email.trim(), password });
  }}>
    <h2 className="text-sm font-semibold">{t('login.setup')}</h2>
    <label className="grid gap-1.5 text-sm">{t('login.email')}
      <Input type="email" autoComplete="username" maxLength={254} required value={email} onChange={event => setEmail(event.target.value)} />
    </label>
    <label className="grid gap-1.5 text-sm">{t('login.newPassword')}
      <Input type="password" autoComplete="new-password" minLength={8} required value={password} onChange={event => setPassword(event.target.value)} />
      <span className="text-xs text-muted-foreground">{t('login.passwordRules')}</span>
    </label>
    {setup.isError && <ErrorState error={setup.error} />}
    <Button type="submit" size="sm" className="w-fit" disabled={setup.isPending || !email.trim() || !password}>{t('login.save')}</Button>
  </form>;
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

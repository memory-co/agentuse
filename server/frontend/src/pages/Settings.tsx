import { useState } from 'react';
import { ArrowUpCircle, BookOpen, Building2, ListOrdered, Settings2, Terminal, UserRound, UsersRound } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { DocumentTopics } from '@/components/DocumentTopics';
import { platformDocs } from '@/help/platform';
import { Input } from '@/components/ui/input';
import { ErrorState } from '@/components/Shared';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import { useRenameWorkspace, type Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { workspaceHref } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import { locales, setLocale, useLocale, useT } from '@/lib/i18n';

export type SettingsSection = 'profile' | 'navigation' | 'general' | 'members' | 'harnesses' | 'server' | 'design';

export function Settings({ section, designTopic, me, instanceAdmin, workspace }: {
  section?: string; designTopic?: string; me: User; instanceAdmin: boolean; workspace: Workspace;
}) {
  const t = useT();
  const locale = useLocale();
  const groups = [
    { title: t('v4.personalSettings'), pages: [
      { id: 'profile', label: t('v4.profile'), icon: UserRound },
      { id: 'navigation', label: t('navigation.title'), icon: ListOrdered },
    ] },
    { title: t('workspace.title'), pages: [
      { id: 'general', label: t('v4.general'), icon: Settings2 },
      ...(me.role === 'admin' ? [{ id: 'members', label: t('workspace.membersNav'), icon: UsersRound }] : []),
    ] },
    { title: t('v4.connection'), pages: [{ id: 'harnesses', label: t('nav.harnesses'), icon: Terminal }] },
    { title: t('v4.platform'), pages: [
      ...(instanceAdmin ? [{ id: 'server', label: t('nav.upgrades'), icon: ArrowUpCircle }] : []),
      { id: 'design', label: t('platform.designDocs'), icon: BookOpen },
    ] },
  ];
  const pages = groups.flatMap(group => group.pages);
  const active = pages.find(page => page.id === section) ?? pages.find(page => page.id === (me.role === 'admin' ? 'members' : 'profile'))!;
  const showDesign = active.id === 'design';
  const content = active.id === 'harnesses' ? <Harnesses />
    : active.id === 'members' ? <Users me={me} />
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral key={workspace.workspace_id} workspace={workspace} admin={me.role === 'admin'} />
    : <div className="grid gap-3">
      <p className="font-medium">{me.name}</p>
      <p className="break-all text-sm text-muted-foreground">{me.id}</p>
      <select className="w-fit rounded-md border p-2 text-sm" aria-label={t('profile.language')} value={locale} onChange={event => setLocale(event.target.value === 'zh' ? 'zh' : 'en')}>
        {locales.map(language => <option key={language.value} value={language.value}>{language.label}</option>)}
      </select>
    </div>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <aside className="workspace-subnav max-h-40 sm:max-h-none">
      <div className="workspace-pane-header hidden bg-sidebar text-sm font-semibold sm:flex">{t('nav.settings')}</div>
      <div className="flex flex-wrap gap-2 p-2.5 sm:block sm:space-y-5 sm:pt-4">
        {groups.map(group => <section key={group.title} className="space-y-0.5">
          <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{group.title}</h2>
          {group.pages.map(({ id, label, icon: Icon }) => <a key={id}
            className={buttonVariants({ variant: id === active.id ? 'secondary' : 'ghost', size: 'sm', className: 'w-full justify-start' })}
            href={workspaceHref(id === 'design' ? '/settings/design/view' : '/settings/' + id)} aria-current={id === active.id ? 'page' : undefined}>
            <Icon strokeWidth={1.75} />{label}
          </a>)}
        </section>)}
      </div>
    </aside>
    <section className={cn('min-h-0 min-w-0 flex-1', showDesign ? 'flex flex-col overflow-hidden' : 'overflow-auto')}>
      <header className="workspace-pane-header justify-between">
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

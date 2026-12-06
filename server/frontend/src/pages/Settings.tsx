import { ArrowLeft, ArrowUpCircle, BookOpen, Building2, ListOrdered, Settings2, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { buttonVariants } from '@/components/ui/button';
import { DocumentArticle, DocumentTopicLinks } from '@/components/DocumentTopics';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { platformDocs } from '@/help/platform';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import type { Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { workspaceHref } from '@/lib/workspace';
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

function PlatformDesignDocs({ topicID, workspaceName }: { topicID?: string; workspaceName: string }) {
  const t = useT();
  const topics = platformDocs[useLocale()];
  const active = topics.find(topic => topic.id === topicID) ?? topics[0];

  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <WorkspaceSidebar className="p-3 pt-4">{close =>
      <DocumentTopicLinks label={t('platform.designTopics')} activeID={active.id} topics={topics}
        hrefFor={id => workspaceHref('/settings/design/' + id)} onSelect={close} />
    }</WorkspaceSidebar>
    <section className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <header className="workspace-pane-header">
        <a href={workspaceHref('/settings')} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'text-muted-foreground' })}>
          <ArrowLeft />{t('help.back', { page: t('nav.settings') })}
        </a>
        <div className="inline-flex min-w-0 items-center gap-2 text-sm font-medium">
          <Building2 className="size-4 text-muted-foreground" strokeWidth={1.75} /><span className="truncate">{workspaceName}</span>
          <span className="text-muted-foreground" aria-hidden="true">/</span><h1 className="shrink-0 font-semibold">{t('platform.designDocs')}</h1>
        </div>
      </header>
      <DocumentArticle key={active.id} topic={active} />
    </section>
  </div>;
}

export function Settings({ section, designTopic, me, instanceAdmin, workspace }: {
  section?: string; designTopic?: string; me: User; instanceAdmin: boolean; workspace: Workspace;
}) {
  const t = useT();
  const locale = useLocale();
  const { groups, active } = useSettingsNavigation(section, me.role === 'admin', instanceAdmin);
  if (active.id === 'design') return <PlatformDesignDocs topicID={designTopic} workspaceName={workspace.name} />;
  const content = active.id === 'harnesses' ? <Harnesses />
    : active.id === 'members' ? <Users me={me} />
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral workspace={workspace} />
    : <div className="grid gap-3">
      <p className="font-medium">{me.name}</p>
      <p className="break-all text-sm text-muted-foreground">{me.id}</p>
      <p className="break-all text-sm text-muted-foreground">{me.email}</p>
      <select className="w-fit rounded-md border p-2 text-sm" aria-label={t('profile.language')} value={locale} onChange={event => setLocale(event.target.value === 'zh' ? 'zh' : 'en')}>
        {locales.map(language => <option key={language.value} value={language.value}>{language.label}</option>)}
      </select>
    </div>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <WorkspaceSidebar>{onSelect => <>
      <div className="workspace-pane-header hidden bg-sidebar text-sm font-semibold sm:flex">{t('nav.settings')}</div>
      <div className="p-2.5 sm:pt-4"><SettingsLinks groups={groups} active={active.id} onSelect={onSelect} /></div>
    </>}</WorkspaceSidebar>
    <section className="min-h-0 min-w-0 flex-1 overflow-auto">
      <header className="workspace-pane-header hidden justify-between sm:flex">
        <div className="inline-flex items-center gap-2 text-sm font-medium">
          <Building2 className="size-4 text-muted-foreground" strokeWidth={1.75} />{workspace.name}
        </div>
      </header>
      <div className="mx-auto grid max-w-5xl gap-5 p-4 sm:px-8 sm:py-7">
        {active.id !== 'members' && <h1 className="text-lg font-semibold tracking-tight">{active.label}</h1>}{content}
      </div>
    </section>
  </div>;
}

function WorkspaceGeneral({ workspace }: { workspace: Workspace }) {
  const t = useT();
  return <div className="grid max-w-lg gap-2">
    <dl className="divide-y rounded-lg border text-sm">
      <div className="grid gap-1 px-4 py-3 sm:grid-cols-[auto_minmax(0,1fr)] sm:gap-4">
        <dt className="font-medium">{t('workspace.name')}</dt>
        <dd className="break-words sm:text-right">{workspace.name}</dd>
      </div>
      <div className="grid gap-1 px-4 py-3 sm:grid-cols-[auto_minmax(0,1fr)] sm:gap-4">
        <dt className="font-medium">{t('workspace.identifier')}</dt>
        <dd className="break-all font-mono sm:text-right">{workspace.workspace_id}</dd>
      </div>
    </dl>
    <p className="text-xs text-muted-foreground">{t('workspace.identityFixed')}</p>
  </div>;
}

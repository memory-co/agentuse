import { useState, type ReactNode } from 'react';
import { FileArchive, RotateCcw, ArrowLeft, ArrowUpCircle, BookOpen, ListOrdered, Settings2, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ItemIconPicker } from '@/components/ItemIconPicker';
import { ErrorState } from '@/components/Shared';
import { DocumentArticle, DocumentTopicLinks } from '@/components/DocumentTopics';
import { LoadingScope } from '@/components/PaneLoading';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { HelpLink } from '@/components/PageHelp';
import { platformDocs } from '@/help/platform';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { AddMember, Users } from '@/pages/Users';
import { Exports } from '@/pages/Exports';
import { Upgrades } from '@/pages/Upgrades';
import { useUpdateItemDefinition, type Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { defaultItemCode, defaultItemName, webSegment, workspaceHref } from '@/lib/workspace';
import { t as defaultLabel, locales, setLocale, useLocale, useT } from '@/lib/i18n';
import { destinations, type NavigationEntry } from '@/lib/navigation';
import { defaultItemIcon } from '@/lib/item-icons';

export type SettingsSection = 'profile' | 'navigation' | 'general' | 'members' | 'harnesses' | 'server' | 'exports' | 'design';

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
      ...(instanceAdmin ? [
        { id: 'server' as const, label: t('nav.upgrades'), icon: ArrowUpCircle },
        { id: 'exports' as const, label: t('nav.exports'), icon: FileArchive },
      ] : []),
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
      <h2 className="mb-1 px-2 text-muted-foreground">{group.title}</h2>
      {group.pages.map(({ id, label, icon: Icon }) => <a key={id}
        className={buttonVariants({ variant: id === active ? 'secondary' : 'ghost', size: 'sm', className: 'w-full justify-start max-sm:min-h-9' })}
        href={workspaceHref(id === 'design' ? '/settings/design/view' : '/settings/' + id)}
        onClick={onSelect} aria-current={id === active ? 'page' : undefined}>
        <Icon strokeWidth={1.75} />{label}
      </a>)}
    </section>)}
  </div>;
}

function SettingsHeader({ title, icon: Icon, leading, action }: {
  title: string; icon: LucideIcon; leading?: ReactNode; action?: ReactNode;
}) {
  return <header className="workspace-pane-header flex-nowrap">
    {leading}
    <h1 className="mr-auto flex min-w-0 items-center gap-2">
      <Icon className="size-4 shrink-0 text-muted-foreground" strokeWidth={1.75} aria-hidden="true" />
      <span className="truncate">{title}</span>
    </h1>
    {action}
  </header>;
}

function PlatformDesignDocs({ topicID }: { topicID?: string }) {
  const t = useT();
  const topics = platformDocs[useLocale()];
  const id = topicID === 'issue' ? 'item' : topicID === 'device' || topicID === 'instance' ? 'node' : topicID;
  const active = topics.find(topic => topic.id === id) ?? topics[0];

  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <WorkspaceSidebar className="p-3 pt-4">{close =>
      <DocumentTopicLinks label={t('platform.designTopics')} activeID={active.id} topics={topics}
        hrefFor={id => workspaceHref('/settings/design/' + id)} onSelect={close} />
    }</WorkspaceSidebar>
    <section className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <SettingsHeader title={t('platform.designDocs')} icon={BookOpen} leading={
        <a href={workspaceHref('/settings')} className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'shrink-0 text-muted-foreground' })}>
          <ArrowLeft />{t('help.back', { page: t('nav.settings') })}
        </a>
      } />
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
  if (active.id === 'design') return <PlatformDesignDocs topicID={designTopic} />;
  const isMembers = active.id === 'members';
  const content = active.id === 'harnesses' ? <Harnesses canManage={workspace.role === 'admin'} />
    : active.id === 'members' ? <Users me={me} />
    : active.id === 'exports' ? <Exports />
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral workspace={workspace} canEdit={me.role === 'admin'} />
    : <div className="grid gap-3">
      <p>{me.name}</p>
      <p className="break-all text-muted-foreground">{me.id}</p>
      <p className="break-all text-muted-foreground">{me.email}</p>
      <select className="w-fit rounded-md border p-2" aria-label={t('profile.language')} value={locale} onChange={event => setLocale(event.target.value === 'zh' ? 'zh' : 'en')}>
        {locales.map(language => <option key={language.value} value={language.value}>{language.label}</option>)}
      </select>
    </div>;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <WorkspaceSidebar>{onSelect => <>
      <div className="workspace-pane-header hidden bg-sidebar font-semibold sm:flex">{t('nav.settings')}</div>
      <div className="p-2.5 sm:pt-4"><SettingsLinks groups={groups} active={active.id} onSelect={onSelect} /></div>
    </>}</WorkspaceSidebar>
    <section className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <LoadingScope>
        <SettingsHeader title={isMembers ? t('workspace.members') : active.label} icon={active.icon}
          action={isMembers ? <AddMember /> : active.id === 'harnesses' ? <HelpLink section="harnesses" iconOnly /> : undefined} />
        <div className="min-h-0 flex-1 overflow-auto">
          <div className="mx-auto max-w-5xl p-4 sm:px-8 sm:py-7">{content}</div>
        </div>
      </LoadingScope>
    </section>
  </div>;
}

const settingsCard = 'divide-y rounded-xl border bg-card text-card-foreground';
const settingsRow = 'grid items-center gap-x-6 gap-y-2 px-4 py-3.5 @lg:grid-cols-[minmax(0,1fr)_minmax(0,15rem)] @lg:px-5';

function WorkspaceGeneral({ workspace, canEdit }: { workspace: Workspace; canEdit: boolean }) {
  const t = useT();
  return <div className="@container mx-auto grid max-w-3xl gap-8">
    <section className="grid gap-3">
      <div className="space-y-1">
        <h2>{t('workspace.title')}</h2>
        <p className="text-muted-foreground">{t('workspace.identityFixed')}</p>
      </div>
      <dl className={settingsCard}>
        <div className={settingsRow}>
          <dt>{t('workspace.name')}</dt>
          <dd className="break-words text-muted-foreground @lg:text-right">{workspace.name}</dd>
        </div>
        <div className={settingsRow}>
          <dt>{t('workspace.identifier')}</dt>
          <dd className="break-all font-mono text-muted-foreground @lg:text-right">{workspace.workspace_id}</dd>
        </div>
      </dl>
    </section>
    <MenuAliasesForm workspace={workspace} canEdit={canEdit} />
  </div>;
}

type MenuID = NavigationEntry['id'];
type MenuFields = { name: string; code: string; icon: string };
const emptyMenu = { name: '', code: '', icon: '' };

function menuFields(workspace: Workspace, id: MenuID): MenuFields {
  if (id === 'issues') return {
    name: workspace.item_name === defaultItemName ? '' : workspace.item_name,
    code: workspace.item_code === defaultItemCode ? '' : workspace.item_code,
    icon: workspace.item_icon === defaultItemIcon ? '' : workspace.item_icon,
  };
  const entry = workspace.navigation?.find(alias => alias.id === id);
  return { name: entry?.name ?? '', code: entry?.code ?? '', icon: entry?.icon ?? '' };
}

function MenuAliasesForm({ workspace, canEdit }: { workspace: Workspace; canEdit: boolean }) {
  const t = useT();
  const update = useUpdateItemDefinition(workspace.workspace_id);
  const [draft, setDraft] = useState<Partial<Record<MenuID, MenuFields>>>({});
  const editable = canEdit && !update.isPending;
  const rows = destinations.map(entry => {
    const current = menuFields(workspace, entry.id);
    const fields = draft[entry.id] ?? current;
    const code = fields.code === webSegment(entry.id) ? '' : fields.code;
    const name = fields.name.trim();
    const changed = code !== current.code || name !== current.name || fields.icon !== current.icon;
    return { ...entry, fields, changed, alias: { name, code, icon: fields.icon } };
  });
  const changed = rows.some(row => row.changed);
  const invalid = rows.filter(({ id, alias: { code } }) => code && (
    !/^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(code) ||
    rows.some(other => other.id !== id && (other.alias.code === code || webSegment(other.id) === code))
  ));

  return <form className="grid min-w-0 gap-3" onSubmit={event => {
    event.preventDefault();
    if (!editable || !changed || invalid.length) return;
    const item = rows.find(row => row.id === 'issues')!.alias;
    update.mutate({
      item_name: item.name || defaultItemName, item_code: item.code || defaultItemCode,
      item_icon: item.icon || defaultItemIcon,
      navigation: rows.flatMap(({ id, alias }) => id !== 'issues' && (alias.name || alias.code || alias.icon)
        ? [{ id, ...alias }] : []),
    }, { onSuccess: () => setDraft({}) });
  }}>
    <div className="space-y-1">
      <h2>{t('workspace.menuAliases')}</h2>
      <p className="text-muted-foreground">{t('workspace.menuHint')}</p>
    </div>
    <div className={settingsCard}>
      <div aria-hidden="true" className="hidden items-center gap-3 px-4 py-2.5 text-muted-foreground @lg:grid @lg:grid-cols-[6rem_4rem_1fr_1fr_2rem]">
        <span /><span>{t('workspace.menuIcon')}</span><span>{t('workspace.menuName')}</span><span>{t('workspace.menuCode')}</span>
      </div>
      {rows.map(row => {
        const { id, fields } = row;
        const label = defaultLabel(row.label);
        const reset = label + ' · ' + t('workspace.menuReset');
        const set = (patch: Partial<MenuFields>) => setDraft({ ...draft, [id]: { ...fields, ...patch } });
        return <div key={id} className="grid grid-cols-[minmax(0,1fr)_4rem_auto] items-center gap-2 px-4 py-3 @lg:grid-cols-[6rem_4rem_minmax(0,1fr)_minmax(0,1fr)_2rem] @lg:gap-3">
          <label htmlFor={`nav-${id}-name`}>{label}</label>
          <ItemIconPicker id={`nav-${id}-icon`} value={fields.icon} fallback={row.icon}
            label={label + ' · ' + t('workspace.menuIcon')} disabled={!editable} onChange={icon => set({ icon })} />
          <label className="col-span-full row-start-2 flex min-w-0 items-center @lg:col-auto @lg:row-auto">
            <span className="w-20 shrink-0 text-muted-foreground @lg:hidden">{t('workspace.menuName')}</span>
            <Input id={`nav-${id}-name`} aria-label={label + ' · ' + t('workspace.menuName')}
              placeholder={label} maxLength={40} readOnly={!editable}
              value={fields.name} onChange={event => set({ name: event.target.value })} />
          </label>
          <label className="col-span-full row-start-3 flex min-w-0 items-center @lg:col-auto @lg:row-auto">
            <span className="w-20 shrink-0 text-muted-foreground @lg:hidden">{t('workspace.menuCode')}</span>
            <Input id={`nav-${id}-code`} className="font-mono"
              aria-label={label + ' · ' + t('workspace.menuCode')} placeholder={webSegment(id)} maxLength={32}
              aria-invalid={invalid.includes(row)} title={`/${workspace.workspace_id}/${fields.code || webSegment(id)}`}
              autoCapitalize="none" spellCheck={false} readOnly={!editable}
              value={fields.code} onChange={event => set({ code: event.target.value })} />
          </label>
          {canEdit && <Button type="button" size="icon" variant="ghost" className="size-8 text-muted-foreground"
            aria-label={reset} title={reset} disabled={!editable || !(fields.name || fields.code || fields.icon)}
            onClick={() => set(emptyMenu)}><RotateCcw /></Button>}
        </div>;
      })}
    </div>
    {!!invalid.length && <p role="alert" className="text-destructive">{t('workspace.menuInvalid')}</p>}
    {update.isError && <ErrorState error={update.error} />}
    {canEdit && <div className="flex items-center justify-end gap-3">
      {update.isSuccess && !changed && <p role="status" className="text-muted-foreground">{t('workspace.menuSaved')}</p>}
      <Button size="sm" type="submit" disabled={!editable || !changed || !!invalid.length}>{t('common.save')}</Button>
    </div>}
  </form>;
}

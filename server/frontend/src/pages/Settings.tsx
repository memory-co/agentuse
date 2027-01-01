import { useState, type ReactNode } from 'react';
import { Channels } from './Channels';
import { Providers } from './Providers';
import { Cloud, Radio, FileArchive, RotateCcw, Plus, Trash2, Pencil, Pin, ArrowLeft, ArrowUpCircle, BookOpen, ListOrdered, Route as RouteIcon, Settings2, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ItemIconPicker } from '@/components/ItemIconPicker';
import { Confirm, ErrorState } from '@/components/Shared';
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
import { useSaveRoute, useDeleteCategory, type Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { moduleMenus, webSegment, workspaceHref, type Route } from '@/lib/workspace';
import { t as defaultLabel, locales, setLocale, useLocale, useT } from '@/lib/i18n';
import { destinations } from '@/lib/navigation';
import { navigationItemIcon } from '@/lib/item-icons';

export type SettingsSection = 'profile' | 'navigation' | 'general' | 'members' | 'routes' | 'providers' | 'channels' | 'harnesses' | 'server' | 'exports' | 'design';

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
      { id: 'routes', label: t('workspace.menuAliases'), icon: RouteIcon },
      ...(workspaceAdmin ? [{ id: 'providers' as const, label: t('providers.title'), icon: Cloud }] : []),
    ] },
    { title: t('v4.connection'), pages: [
      { id: 'harnesses', label: t('nav.harnesses'), icon: Terminal },
      ...(workspaceAdmin ? [{ id: 'channels' as const, label: t('channels.title'), icon: Radio }] : []),
    ] },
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
  const id = topicID === 'item' ? 'item' : topicID === 'instance' ? 'node' : topicID;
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
    : active.id === 'channels' ? <Channels key={workspace.workspace_id} selected={designTopic} />
    : active.id === 'members' ? <Users me={me} />
    : active.id === 'exports' ? <Exports />
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral workspace={workspace} />
    : active.id === 'routes' ? <RouteSettings workspace={workspace} canEdit={me.role === 'admin'} />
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
      {active.id === 'providers' ? <Providers selected={designTopic} /> : <LoadingScope>
        <SettingsHeader title={isMembers ? t('workspace.members') : active.label} icon={active.icon}
          action={isMembers ? <AddMember /> : active.id === 'harnesses' ? <HelpLink section="harnesses" iconOnly /> : undefined} />
        <div className="min-h-0 flex-1 overflow-auto">
          <div className="mx-auto max-w-5xl p-4 sm:px-8 sm:py-7">{content}</div>
        </div>
      </LoadingScope>}
    </section>
  </div>;
}

const settingsCard = 'divide-y rounded-xl border bg-card text-card-foreground';
const settingsRow = 'grid items-center gap-x-6 gap-y-2 px-4 py-3.5 @lg:grid-cols-[minmax(0,1fr)_minmax(0,15rem)] @lg:px-5';

function WorkspaceGeneral({ workspace }: { workspace: Workspace }) {
  const t = useT();
  return <section className="@container mx-auto grid max-w-3xl gap-3">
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
  </section>;
}

const routeColumns = 'items-center gap-x-3 grid-cols-[minmax(0,1fr)_auto] @lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_10rem]';

function RouteSettings({ workspace, canEdit }: { workspace: Workspace; canEdit: boolean }) {
  const t = useT();
  const [adding, setAdding] = useState<string>();
  const routes = workspace.routes ?? [];
  return <section className="@container mx-auto min-w-0 max-w-3xl">
    <div className={settingsCard}>
      <div className={routeColumns + ' hidden px-4 py-2 text-muted-foreground @lg:grid'}>
        <span>{t('workspace.menuName')}</span><span>ID</span>
      </div>
      {routes.filter(r => !r.category).map(root => {
        const entry = destinations.find(item => item.id === moduleMenus[root.module])!;
        const label = defaultLabel(entry.label);
        const children = routes.filter(r => r.module === root.module && r.category);
        const shared = { canEdit, namespace: workspace.workspace_id, label, fallback: entry.icon, root };
        const creating = adding === root.module;
        return <section key={root.module} className="grid min-w-0 gap-1 px-4 py-2">
          <RouteRow {...shared} route={root} onAdd={root.supports_category && !creating ? () => setAdding(root.module) : undefined} />
          {(creating || children.length > 0) && <div className="grid min-w-0 gap-1 pb-1">
            <h3 className="sr-only">{t('router.categories')}</h3>
            {creating && <RouteRow {...shared} route={{ module: root.module, supports_category: true }}
              existing={children} onFinish={() => setAdding(undefined)} />}
            {children.map(route => <RouteRow {...shared} key={route.category} route={route} />)}
          </div>}
        </section>;
      })}
    </div>
  </section>;
}

function RouteRow({ namespace, root, route, canEdit, label, fallback, existing, onAdd, onFinish }: {
  namespace: string; root: Route; route: Route; canEdit: boolean; label: string;
  fallback: LucideIcon; existing?: Route[]; onAdd?: () => void; onFinish?: () => void;
}) {
  const t = useT();
  const save = useSaveRoute(namespace);
  const remove = useDeleteCategory(namespace);
  const category = !!route.category || !!existing;
  const id = route.category || route.path || '';
  const fields = { id, name: route.name ?? '', icon: route.icon ?? '' };
  const [draft, setDraft] = useState(existing ? fields : undefined);
  const title = route.name || (category ? t('router.add') : label);
  const Fallback = category && root.icon ? navigationItemIcon(root.icon) : fallback;
  const Icon = route.icon ? navigationItemIcon(route.icon) : Fallback;
  const pending = save.isPending || remove.isPending;
  const close = () => { setDraft(undefined); onFinish?.(); };
  const duplicate = existing?.some(r => r.category === draft?.id);
  const previous = route.aliases?.filter(alias => alias !== id) ?? [];
  const pinLabel = t(route.path ? 'router.unpin' : 'router.pin');
  return <div className="min-w-0">
    {draft ? <form className="grid gap-3 rounded-lg bg-muted/40 p-3" onSubmit={event => {
      event.preventDefault();
      if (pending || duplicate) return;
      save.mutate({ module: root.module, name: draft.name.trim(), icon: draft.icon,
        category: category ? draft.id : undefined, path: category ? route.path : draft.id }, { onSuccess: close });
    }}>
      <div className="flex items-center justify-between gap-2">
        <h3 className="min-w-0 break-words">{title}</h3>
        <Button type="button" variant="ghost" size="sm" disabled={pending}
          onClick={() => setDraft(category ? { ...draft, icon: '' } : { icon: '', id: '', name: '' })}>
          <RotateCcw />{t(category ? 'router.inherit' : 'workspace.menuReset')}
        </Button>
      </div>
      <div className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-end gap-3 @xl:grid-cols-[4.5rem_minmax(0,1fr)_minmax(0,1fr)]">
        <div className="grid gap-1.5">
          <span>{t('workspace.menuIcon')}</span>
          <ItemIconPicker id={'route-' + root.module + (category ? '-category-' + id : '') + '-icon'} value={draft.icon} fallback={Fallback}
            label={title + ' · ' + t('workspace.menuIcon')} disabled={pending} onChange={icon => setDraft({ ...draft, icon })} />
        </div>
        <label className="grid gap-1.5">{t('workspace.menuName')}
          <Input maxLength={40} required={category} placeholder={category ? t('router.name') : label} disabled={pending}
            value={draft.name} onChange={event => setDraft({ ...draft, name: event.target.value })} />
        </label>
        <label className="col-span-full grid gap-1.5 @xl:col-auto">ID
          <Input autoCapitalize="none" spellCheck={false} required={category} readOnly={!!route.category}
            className="read-only:text-muted-foreground" placeholder={category ? 'bug' : webSegment(moduleMenus[root.module])}
            maxLength={32} disabled={pending} pattern="[a-z][a-z0-9]*(-[a-z0-9]+)*" title={t('workspace.menuInvalid')}
            value={draft.id} onChange={event => setDraft({ ...draft, id: event.target.value })} />
        </label>
      </div>
      {duplicate && <span className="text-destructive">{t('router.duplicate')}</span>}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" disabled={pending} onClick={close}>{t('common.cancel')}</Button>
        <Button type="submit" size="sm" disabled={pending || duplicate || (category && (!draft.name.trim() || !draft.id))}>{t('common.save')}</Button>
      </div>
    </form> : <div className={routeColumns + ' grid min-h-10'}>
      <div className={'flex min-w-0 items-center gap-2 ' + (category ? 'ml-2 border-l py-1 pl-4' : 'font-semibold')}>
        <Icon className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 break-words">{title}</span>
      </div>
      <div className={'col-start-1 min-w-0 break-all text-muted-foreground @lg:col-start-2 @lg:pl-0 @lg:text-foreground ' + (category ? 'pl-12' : 'pl-6')}>
        <div>{id}</div>
        {previous.length > 0 && <div className="flex flex-wrap gap-x-2 text-muted-foreground">
          <span>{t('router.aliases')}</span>
          {previous.map(alias => <span key={alias}>{alias}</span>)}
        </div>}
      </div>
      {canEdit && <div className="col-start-2 row-span-2 row-start-1 flex items-center justify-end gap-1 @lg:col-start-3 @lg:row-span-1">
        {onAdd && <Button type="button" variant="ghost" size="sm" className="text-muted-foreground"
          title={t('router.categories')}
          aria-label={title + ' · ' + t('router.add')} onClick={onAdd}>
          <Plus />{t('router.add')}
        </Button>}
        {route.category && <Button type="button" size="icon-sm" variant="ghost" title={pinLabel} disabled={pending}
          aria-label={title + ' · ' + pinLabel} aria-pressed={!!route.path}
          onClick={() => save.mutate({ module: root.module, category: route.category, name: route.name,
            icon: route.icon, path: route.path ? '' : route.category })}>
          <Pin className={route.path ? 'fill-current' : 'text-muted-foreground'} />
        </Button>}
        <Button type="button" size="icon-sm" variant="ghost" aria-label={title + ' · ' + t('common.edit')}
          disabled={pending} onClick={() => { save.reset(); setDraft(fields); }}><Pencil /></Button>
        {route.category && <Confirm title={t('router.delete', { name: title })} action={t('common.delete')}
          onConfirm={() => remove.mutate({ module: route.module, category: route.category! })}>
          <Button type="button" variant="ghost" size="icon-sm" disabled={pending} aria-label={title + ' · ' + t('common.delete')}><Trash2 /></Button>
        </Confirm>}
      </div>}
    </div>}
    {save.isError && <ErrorState error={save.error} />}
    {remove.isError && <ErrorState error={remove.error} />}
  </div>;
}

import { useId, useState, type ReactNode } from 'react';
import { ArrowLeft, ArrowUpCircle, BookOpen, ListOrdered, Settings2, Terminal, UserRound, UsersRound, type LucideIcon } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ErrorState } from '@/components/Shared';
import { DocumentArticle, DocumentTopicLinks } from '@/components/DocumentTopics';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { platformDocs } from '@/help/platform';
import { NavigationSettings } from '@/pages/NavigationSettings';
import { Harnesses } from '@/pages/Harnesses';
import { AddMember, Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import { useUpdateItemDefinition, type ItemDefinition, type Workspace } from '@/services/workspaces';
import type { User } from '@/lib/types';
import { defaultItemCode, defaultItemName, workspaceHref } from '@/lib/workspace';
import { locales, setLocale, useLocale, useT } from '@/lib/i18n';
import { itemIconName, itemIcons } from '@/lib/item-icons';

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

function SettingsHeader({ title, icon: Icon, leading, action }: {
  title: string; icon: LucideIcon; leading?: ReactNode; action?: ReactNode;
}) {
  return <header className="workspace-pane-header flex-nowrap">
    {leading}
    <h1 className="mr-auto flex min-w-0 items-center gap-2 text-sm font-semibold">
      <Icon className="size-4 shrink-0 text-muted-foreground" strokeWidth={1.75} aria-hidden="true" />
      <span className="truncate">{title}</span>
    </h1>
    {action}
  </header>;
}

function PlatformDesignDocs({ topicID }: { topicID?: string }) {
  const t = useT();
  const topics = platformDocs[useLocale()];
  const active = topics.find(topic => topic.id === (topicID === 'issue' ? 'item' : topicID)) ?? topics[0];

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
    : active.id === 'server' ? <Upgrades />
    : active.id === 'navigation' ? <NavigationSettings />
    : active.id === 'general' ? <WorkspaceGeneral workspace={workspace} canEdit={me.role === 'admin'} />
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
    <section className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <SettingsHeader title={isMembers ? t('workspace.members') : active.label} icon={active.icon}
        action={isMembers ? <AddMember /> : undefined} />
      <div className="min-h-0 flex-1 overflow-auto">
        <div className="mx-auto max-w-5xl p-4 sm:px-8 sm:py-7">{content}</div>
      </div>
    </section>
  </div>;
}

const settingsCard = 'divide-y rounded-xl border bg-card text-card-foreground';
const settingsRow = 'grid items-center gap-x-6 gap-y-2 px-4 py-3.5 text-sm @lg:grid-cols-[minmax(0,1fr)_minmax(0,15rem)] @lg:px-5';

function WorkspaceGeneral({ workspace, canEdit }: { workspace: Workspace; canEdit: boolean }) {
  const t = useT();
  return <div className="@container mx-auto grid max-w-3xl gap-8">
    <section className="grid gap-3">
      <div className="space-y-1">
        <h2 className="text-sm font-semibold">{t('workspace.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('workspace.identityFixed')}</p>
      </div>
      <dl className={settingsCard}>
        <div className={settingsRow}>
          <dt className="font-medium">{t('workspace.name')}</dt>
          <dd className="break-words text-muted-foreground @lg:text-right">{workspace.name}</dd>
        </div>
        <div className={settingsRow}>
          <dt className="font-medium">{t('workspace.identifier')}</dt>
          <dd className="break-all font-mono text-muted-foreground @lg:text-right">{workspace.workspace_id}</dd>
        </div>
      </dl>
    </section>
    <ItemDefinitionForm workspace={workspace} canEdit={canEdit} />
  </div>;
}

function ItemDefinitionForm({ workspace, canEdit }: { workspace: Workspace; canEdit: boolean }) {
  const t = useT();
  const update = useUpdateItemDefinition(workspace.workspace_id);
  const fieldID = useId();
  const [draft, setDraft] = useState<Required<ItemDefinition>>();
  const current = {
    item_code: workspace.item_code || defaultItemCode,
    item_name: workspace.item_name || defaultItemName,
    item_icon: itemIconName(workspace.item_icon),
  };
  const values = draft ?? current;
  const name = values.item_name.trim();
  const validCode = /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(values.item_code);
  const changed = values.item_code !== current.item_code || name !== current.item_name || values.item_icon !== current.item_icon;
  const Icon = itemIcons[values.item_icon].icon;
  const iconOptions = Object.entries(itemIcons).map(([value, option]) => ({
    value, icon: option.icon, label: t(option.label),
  }));
  const editable = canEdit && !update.isPending;
  return <form className="grid gap-3" onSubmit={event => {
    event.preventDefault();
    if (editable && changed && name && validCode) {
      update.mutate({ ...values, item_name: name }, { onSuccess: () => setDraft(undefined) });
    }
  }}>
    <h2 className="text-sm font-semibold">{t('workspace.itemDefinition')}</h2>
    <div className={settingsCard}>
      <div className={settingsRow}>
        <label className="font-medium" htmlFor={`${fieldID}-name`}>{t('workspace.itemName')}</label>
        <Input id={`${fieldID}-name`} required maxLength={40} value={values.item_name} readOnly={!editable}
          onChange={event => setDraft({ ...values, item_name: event.target.value })} />
      </div>
      <div className={settingsRow}>
        <div className="space-y-1">
          <label className="font-medium" htmlFor={`${fieldID}-code`}>{t('workspace.itemCode')}</label>
          <p id={`${fieldID}-hint`} className="text-xs text-muted-foreground">{t('workspace.itemCodeHint')}</p>
        </div>
        <div className="grid min-w-0 gap-1.5">
          <Input id={`${fieldID}-code`} aria-describedby={`${fieldID}-hint`} required maxLength={32}
            autoCapitalize="none" spellCheck={false} value={values.item_code} readOnly={!editable}
            onChange={event => setDraft({ ...values, item_code: event.target.value })} />
          <code className="w-fit max-w-full break-all rounded-md bg-muted px-2 py-1 text-xs text-muted-foreground @lg:justify-self-end">/{workspace.workspace_id}/{values.item_code}</code>
        </div>
      </div>
      <div className={settingsRow}>
        <label id={`${fieldID}-icon-label`} className="font-medium" htmlFor={`${fieldID}-icon`}>{t('workspace.itemIcon')}</label>
        <Select value={values.item_icon} items={iconOptions} disabled={!editable}
          onValueChange={value => { if (value) setDraft({ ...values, item_icon: value }); }}>
          <SelectTrigger id={`${fieldID}-icon`} aria-labelledby={`${fieldID}-icon-label`} className="w-full">
            <Icon aria-hidden="true" /><SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            {iconOptions.map(({ value, icon: OptionIcon, label }) =>
              <SelectItem key={value} value={value}><OptionIcon aria-hidden="true" />{label}</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
    </div>
    {update.isError && <ErrorState error={update.error} />}
    {canEdit && <div className="flex items-center justify-end gap-3">
      {update.isSuccess && !changed && <p role="status" className="text-xs text-muted-foreground">{t('workspace.itemSaved')}</p>}
      <Button size="sm" type="submit" disabled={!editable || !changed || !name || !validCode}>{t('common.save')}</Button>
    </div>}
  </form>;
}

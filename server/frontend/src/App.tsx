import { QueryClientProvider } from '@tanstack/react-query';
import { useEffect, useState, type ReactNode } from 'react';
import { ArrowLeft, ArrowLeftRight, Bot, Boxes, Check, Compass, Cpu, Globe, ListChecks, LogOut, MonitorSmartphone, Settings as SettingsIcon } from 'lucide-react';
import { WorkspacePicker } from '@/components/WorkspacePicker';
import { ConversationRename } from '@/components/ConversationRename';
import { Button } from '@/components/ui/button';
import { ErrorState, Loading } from '@/components/Shared';
import { PageHelp } from '@/components/PageHelp';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useBrowserNotifications } from '@/hooks/use-browser-notifications';
import { exploreHelp } from '@/help/explore';
import { setActAs, useActAs } from '@/lib/actas';
import { locales, setLocale, useLocale, useT } from '@/lib/i18n';
import { createQueryClient } from '@/lib/query';
import { lastWorkspace, rememberWorkspace, useWorkspaceID, workspaceHref, workspaceRoute, workspaceFromHash } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import type { User } from '@/lib/types';
import { useWorkspaces, type Workspace } from '@/services/workspaces';
import { useConversation } from '@/services/conversations';
import { useCurrentUser, useLogout } from '@/services/session';
import { useUsers } from '@/services/users';
import { Agents } from '@/pages/Agents';
import { Assets } from '@/pages/Assets';
import { ConversationView } from '@/pages/Conversations';
import { Devices } from '@/pages/Devices';
import { Explore } from '@/pages/Explore';
import { Issues } from '@/pages/Issues';
import { Login } from '@/pages/Login';
import { Models } from '@/pages/Models';
import { Settings, type SettingsSection } from '@/pages/Settings';

// 进门先问 GET /api/me:401 显示登录页，否则是壳。admin 和普通用户共用这一套，只是导航项不同。
export function App() {
  const me = useCurrentUser();
  if (me.isPending) return <div className="flex min-h-dvh items-center justify-center"><Loading /></div>;
  if (!me.data) return <Login />;
  return <WorkspaceGate key={me.data.id} me={me.data} />;
}

function WorkspaceGate({ me }: { me: User }) {
  const t = useT();
  const workspaces = useWorkspaces();
  const workspaceID = useWorkspaceID();
  const actingAs = useActAs();
  const atRoot = location.hash === '' || location.hash === '#/';
  const remembered = atRoot ? workspaces.data?.find(item => item.workspace_id === lastWorkspace()) : undefined;
  const active = workspaces.data?.find(item => item.workspace_id === workspaceID);
  const fallback = remembered ?? (atRoot && !active ? workspaces.data?.[0] : undefined);
  useEffect(() => {
    if (fallback && fallback.workspace_id !== workspaceID) {
      location.replace(workspaceHref('/', fallback.workspace_id));
    } else if (active) {
      rememberWorkspace(active.workspace_id);
      if (active.role !== 'admin' && actingAs) setActAs('');
    }
  }, [active, actingAs, fallback, workspaceID]);
  if (workspaces.isPending || (fallback && fallback.workspace_id !== workspaceID)) {
    return <div className="grid min-h-dvh place-items-center"><Loading /></div>;
  }
  if (workspaces.isError) return <div className="grid min-h-dvh place-items-center"><ErrorState error={workspaces.error} /></div>;
  if (!active) return <div className="grid min-h-dvh place-items-center">
    <div className="grid justify-items-center gap-3">
      <p className="text-sm text-muted-foreground">{t('workspace.unavailable')}</p>
      <WorkspacePicker workspaces={workspaces.data} canCreate={me.role === 'admin'} />
    </div>
  </div>;
  if (active.role !== 'admin' && actingAs) return null;
  const picker = <WorkspacePicker active={active} workspaces={workspaces.data} canCreate={me.role === 'admin'} compact />;
  return <WorkspaceScope key={JSON.stringify([active.workspace_id, me.id, actingAs])}>
      <Shell me={{ ...me, role: active.role }} instanceAdmin={me.role === 'admin'} workspace={active} picker={picker} />
    </WorkspaceScope>;
}

function WorkspaceScope({ children }: { children: ReactNode }) {
  const [client] = useState(createQueryClient);
  useEffect(() => () => { void client.cancelQueries(); }, [client]);
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

const destinations = [
  { id: 'explore', icon: Compass, label: 'nav.explore' },
  { id: 'issues', icon: ListChecks, label: 'nav.rail.issues' },
  { id: 'agents', icon: Bot, label: 'nav.rail.agents' },
  { id: 'devices', icon: MonitorSmartphone, label: 'nav.rail.devices' },
  { id: 'models', icon: Cpu, label: 'nav.models' },
  { id: 'assets', icon: Boxes, label: 'nav.assets' },
] as const;
type Destination = typeof destinations[number]['id'] | 'settings';

function usePath() {
  const read = () => workspaceRoute();
  const [path, setPath] = useState(read);
  useEffect(() => {
    const sync = () => setPath(read());
    addEventListener('hashchange', sync);
    sync();
    return () => removeEventListener('hashchange', sync);
  }, []);
  return path;
}

function Shell({ me, instanceAdmin, workspace, picker }: { me: User; instanceAdmin: boolean; workspace: Workspace; picker: ReactNode }) {
  useBrowserNotifications(me.id, workspace.workspace_id);
  const t = useT();
  const locale = useLocale();
  const acting = useActAs();
  const effective: User = acting ? { ...me, id: acting, name: acting, role: 'user' } : me;
  const [path, query] = usePath().split('?');
  const params = new URLSearchParams(query);
  const [head, tail] = path.split('/');
  const legacySettings: Record<string, SettingsSection> = { users: 'members', upgrades: 'server', harnesses: 'devices' };
  const root = destinations.find(item => item.id === head)?.id;
  const section: Destination = head === 'settings' || legacySettings[head] ? 'settings' : head === 'skills' ? 'assets' : root ?? 'explore';
  const issueId = section === 'issues' && /^[1-9]\d{7}$/.test(tail ?? '') ? Number(tail) : undefined;
  const encoded = /^(?:explore\/)?conversations\/([^/]+)$/.exec(path)?.[1];
  let conversationId: string | undefined;
  try { if (encoded) conversationId = decodeURIComponent(encoded); } catch { /* malformed deep link */ }
  const roundParam = params.get('round');
  const round = roundParam === null ? undefined : Number(roundParam);
  const summary = useConversation(conversationId ?? '', round);
  const current = summary.data?.conversation;
  const onCreated = (id: string) => {
    if (workspace.workspace_id === workspaceFromHash()) location.hash = workspaceHref('/explore/conversations/' + encodeURIComponent(id));
  };

  let content: ReactNode;
  switch (section) {
    case 'issues': content = <Issues id={issueId} compact={params.get('view') === 'conversation'} update={params.get('update') ?? undefined} />; break;
    case 'agents': content = <Agents me={effective} />; break;
    case 'devices': content = <Devices me={effective} />; break;
    case 'models': content = <Models />; break;
    case 'assets': content = <Assets me={effective} />; break;
    case 'settings': content = <Settings section={legacySettings[head] ?? tail} me={effective} instanceAdmin={instanceAdmin} workspace={workspace} />; break;
    default: {
      const showingHelp = params.get('help') === '1';
      const explorePath = '/' + (path || 'explore');
      params.delete('help');
      const backHref = workspaceHref(explorePath + (params.size ? '?' + params : ''));
      const selectedMessage = params.get('message') ?? undefined;
      params.set('help', '1');
      const helpHref = workspaceHref(explorePath + '?' + params);
      content = <>
        {/* Keep the conversation draft and overview state available when returning from Help. */}
        <div className={showingHelp ? 'hidden' : 'contents'}>
          <Explore helpHref={helpHref} active={current?.parent_conversation_id || conversationId} onCreated={onCreated} conversationHeader={conversationId ? <>
            {current?.parent_conversation_id && <Button variant="ghost" size="sm" nativeButton={false}
              render={<a href={workspaceHref('/explore/conversations/' + encodeURIComponent(current.parent_conversation_id))} />}>
              <ArrowLeft />{t('nest.parent')}
            </Button>}
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">{current?.title || t('nav.explore')}</span>
            {current && round === undefined && <ConversationRename key={current.id} conversation={current} />}
          </> : undefined}>
            {conversationId && <ConversationView key={conversationId} id={conversationId} selectedRound={round} selectedMessage={selectedMessage}
              onDeleted={() => { location.hash = workspaceHref(current?.parent_conversation_id ? '/explore/conversations/' + encodeURIComponent(current.parent_conversation_id) : '/explore'); }} />}
          </Explore>
        </div>
        {showingHelp && <PageHelp page={t('nav.explore')} backHref={backHref} topics={exploreHelp[locale]} />}
      </>;
    }
  }

  return <div className="flex h-dvh min-w-0 flex-col overflow-hidden bg-canvas sm:flex-row">
    <nav aria-label={t('nav.main')} className="flex min-h-12 shrink-0 items-center gap-1 border-b px-1.5 sm:w-[3.75rem] sm:flex-col sm:border-none sm:py-3">
      <div className="shrink-0 sm:mb-2">{picker}</div>
      <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto sm:w-full sm:flex-col sm:overflow-y-auto">
        {destinations.map(({ id, icon: Icon, label }) => <a key={id} href={workspaceHref('/' + id)} title={t(label)} aria-current={section === id ? 'page' : undefined}
          className="grid min-w-10 shrink-0 place-items-center gap-1 rounded-md px-1 py-1.5 text-[10px] font-medium text-muted-foreground transition-colors hover:bg-accent focus-visible:outline-ring aria-[current=page]:bg-accent aria-[current=page]:text-foreground sm:w-full">
          <Icon className="size-[17px]" strokeWidth={1.75} /><span>{t(label)}</span>
        </a>)}
      </div>
      <div className="flex shrink-0 items-center gap-0.5 sm:w-full sm:flex-col">
        <a href={workspaceHref('/settings')} aria-current={section === 'settings' ? 'page' : undefined} title={t('nav.settings')}
          className="grid min-w-9 place-items-center gap-1 rounded-md py-1.5 text-[10px] text-muted-foreground hover:bg-accent aria-[current=page]:bg-accent sm:w-full">
          <SettingsIcon className="size-4" /><span className="hidden sm:inline">{t('nav.settings')}</span>
        </a>
        <ProfileMenu me={me} acting={acting} />
      </div>
    </nav>
    <main id="main-content" tabIndex={-1} className="workspace-frame">{content}</main>
  </div>;
}

function ProfileMenu({ me, acting }: { me: User; acting: string }) {
  const t = useT();
  const locale = useLocale();
  const logout = useLogout();
  const initial = Array.from(me.name.trim() || me.id)[0]?.toUpperCase() || '?';
  const avatar = <span aria-hidden="true" className="grid size-7 shrink-0 place-items-center rounded-full bg-secondary text-xs font-semibold text-secondary-foreground">{initial}</span>;
  return <Popover>
    <PopoverTrigger render={<Button size="icon-lg" variant="ghost" className="rounded-full border border-input bg-background p-0 hover:bg-accent data-[popup-open]:bg-accent"
      aria-label={t('v4.profile')} title={t('v4.profile')} />}>
      {avatar}
    </PopoverTrigger>
    <PopoverContent className="w-64 max-w-[calc(100vw-1.5rem)] gap-1 rounded-xl p-1.5" side="right" align="end" sideOffset={8}>
      <div className="flex items-center gap-2.5 border-b px-2.5 py-2.5">{avatar}<p className="truncate font-semibold">{me.name || me.id}</p></div>
      <ActAsPicker me={me} value={acting} />
      <Select value={locale} items={locales} onValueChange={language => { if (language) setLocale(language); }}>
        <SelectTrigger aria-label={t('profile.language')} className="w-full justify-start gap-2 border-transparent px-2.5 hover:bg-accent dark:bg-transparent">
          <Globe className="size-4 text-muted-foreground" />
          <span>{t('profile.language')}</span>
          <SelectValue className="ml-auto flex-none text-xs text-muted-foreground" />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false} align="end">
          {locales.map(language => <SelectItem key={language.value} value={language.value} lang={language.value === 'zh' ? 'zh-CN' : language.value}>{language.label}</SelectItem>)}
        </SelectContent>
      </Select>
      <div className="mt-0.5 border-t pt-1">
        <Button size="sm" variant="ghost" className="w-full justify-start" onClick={() => logout.mutate()}><LogOut />{t('nav.logout')}</Button>
      </div>
    </PopoverContent>
  </Popover>;
}

/** 当前身份：灰色的名字;管理员旁边多一个切换按钮，点开是可搜索的用户列表。 */
function ActAsPicker({ me, value }: { me: User; value: string }) {
  const t = useT();
  const admin = me.role === 'admin';
  const [open, setOpen] = useState(false);
  const users = useUsers(admin);
  const acting = value ? users.data?.find(u => u.id === value) : undefined;
  const name = value ? acting?.name || value : admin ? t('actAs.self', { name: me.name }) : me.name;
  const pick = (id: string) => { setOpen(false); if (id !== value) { setActAs(id); location.hash = workspaceHref('/explore'); } };
  return <div className="p-2">
    <div className="text-xs text-muted-foreground">{t('actAs.label')}</div>
    <div className="flex h-8 items-center gap-1 px-2">
      <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground" title={value || me.id}>{name}</span>
      {admin && <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger render={<Button variant="ghost" size="icon-sm" className="text-muted-foreground" title={t('actAs.switch')} aria-label={t('actAs.switch')} />}>
          <ArrowLeftRight />
        </PopoverTrigger>
        <PopoverContent align="start" side="bottom" className="w-64 p-0">
          <Command>
            <CommandInput placeholder={t('actAs.search')} />
            <CommandList>
              <CommandEmpty>{users.isPending ? t('common.loading') : t('actAs.empty')}</CommandEmpty>
              <CommandGroup>
                <CommandItem value={`__self__ ${me.name} ${me.id}`} onSelect={() => pick('')}>
                  <Check className={cn(value && 'invisible')} /><span className="truncate">{t('actAs.self', { name: me.name })}</span>
                </CommandItem>
                {users.data?.filter(u => u.id !== me.id).map(u => <CommandItem key={u.id} value={`${u.name} ${u.id}`} onSelect={() => pick(u.id)}>
                  <Check className={cn(value !== u.id && 'invisible')} />
                  <span className="truncate">{u.name}</span>
                  {u.name !== u.id && <span className="ml-auto truncate font-mono text-xs text-muted-foreground">{u.id}</span>}
                </CommandItem>)}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>}
    </div>
  </div>;
}

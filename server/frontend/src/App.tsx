import { QueryClientProvider } from '@tanstack/react-query';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { ArrowLeft } from 'lucide-react';
import { MobileNavigation, MorePage } from '@/components/MobileNavigation';
import { preloadMarkdownEditor } from '@/components/MarkdownEditor';
import { InboxIndicator } from '@/components/InboxIndicator';
import { MobilePageMenu, PageMenuScope } from '@/components/MobilePageMenu';
import { ProfileMenu } from '@/components/ProfileMenu';
import { ConversationTitle } from '@/components/ConversationTitle';
import { Button } from '@/components/ui/button';
import { ErrorState, Loading } from '@/components/Shared';
import { LoadingScope } from '@/components/PaneLoading';
import { PageHelp } from '@/components/PageHelp';
import { useBrowserNotifications } from '@/hooks/use-browser-notifications';
import { featureHelp } from '@/help/content';
import { WorkspaceLabelsContext, useLocale, useT } from '@/lib/i18n';
import { destinations, useMenuLinks, NavigationContext, useNavigationSurface, type NavigationEntry } from '@/lib/navigation';
import { createQueryClient } from '@/lib/query';
import { canonicalWorkspaceHref, currentRoute, categoryHref, currentWorkspaceID, defaultItemCode, defaultItemName, helpBackHref, helpRoute, lastWorkspace, navigate, rememberWorkspace, useAppPath, useWorkspaceID, workspaceHref, workspaceRoute } from '@/lib/workspace';
import { cn } from '@/lib/utils';
import type { User } from '@/lib/types';
import { useWorkspaces, type Workspace } from '@/services/workspaces';
import { useConversation } from '@/services/conversations';
import { takeLoginActivation, useCurrentUser, type LoginActivation } from '@/services/session';
import { useNavigationView } from '@/services/views';
import { Agents } from '@/pages/Agents';
import { Pages } from '@/pages/Pages';
import { Assets } from '@/pages/Assets';
import { ConversationView } from '@/pages/Conversations';
import { Nodes } from '@/pages/Nodes';
import { MyDecisions } from '@/pages/MyDecisions';
import { Explore } from '@/pages/Explore';
import { Items } from '@/pages/Items';
import { Login } from '@/pages/Login';
import { Models } from '@/pages/Models';
import { Settings, type SettingsSection } from '@/pages/Settings';

// 进门先问 GET /api/me:401 显示登录页，否则是壳。admin 和普通用户共用这一套，只是导航项不同。
export function App({ initialActivation }: { initialActivation: LoginActivation | null }) {
  const me = useCurrentUser();
  const [activation, setActivation] = useState(initialActivation);
  useEffect(() => {
    const handleActivation = () => {
      const next = takeLoginActivation();
      if (next) setActivation(next);
    };
    window.addEventListener('hashchange', handleActivation);
    return () => window.removeEventListener('hashchange', handleActivation);
  }, []);
  if (activation) {
    return <Login activation={activation} onSignedIn={() => setActivation(null)} onBack={() => setActivation(null)} />;
  }
  if (me.isPending) return <div className="grid min-h-dvh place-items-center"><Loading /></div>;
  if (!me.data) return <Login />;
  return <WorkspaceGate key={me.data.id} me={me.data} />;
}

function WorkspaceGate({ me }: { me: User }) {
  const t = useT();
  const locale = useLocale();
  const workspaces = useWorkspaces();
  const workspaceID = useWorkspaceID();
  const atRoot = useAppPath().split('?')[0] === '/';
  const remembered = atRoot ? workspaces.data?.find(item => item.workspace_id === lastWorkspace()) : undefined;
  const active = workspaces.data?.find(item => item.workspace_id === workspaceID);
  const names = useMemo(() => Object.fromEntries(destinations.flatMap(({ id, label }) => {
    const alias = active?.navigation?.find(entry => entry.id === id);
    return alias?.name ? [[label, alias.name]] : [];
  })), [active?.navigation]);
  const landing = atRoot ? remembered ?? active ?? workspaces.data?.[0] : undefined;
  useEffect(() => {
    if (landing) {
      navigate(workspaceHref('/explorer', landing.workspace_id), { replace: true });
    } else if (active) {
      rememberWorkspace(active.workspace_id);
    }
  }, [active, landing]);
  if (workspaces.isPending || landing) {
    return <div className="grid min-h-dvh place-items-center"><Loading /></div>;
  }
  if (workspaces.isError) return <div className="grid min-h-dvh place-items-center"><ErrorState error={workspaces.error} /></div>;
  if (!active) return <div className="grid min-h-dvh place-items-center">
    <div className="grid justify-items-center gap-3">
      <p className="text-muted-foreground">{t('workspace.unavailable')}</p>
      <ProfileMenu me={me} workspaces={workspaces.data} canCreate={me.role === 'admin'} />
    </div>
  </div>;
  const name = active.item_name || defaultItemName;
  const itemName = locale === 'en' && active.item_code === defaultItemCode && name === defaultItemName ? 'Issue' : name;
  return <WorkspaceScope key={JSON.stringify([active.workspace_id, me.id])}>
    <WorkspaceLabelsContext.Provider value={{ item: itemName, names }}>
      <NavigationContext.Provider value={active}>
        <Shell me={{ ...me, role: active.role }} instanceAdmin={me.role === 'admin'} workspace={active} workspaces={workspaces.data} />
      </NavigationContext.Provider>
    </WorkspaceLabelsContext.Provider>
  </WorkspaceScope>;
}

function WorkspaceScope({ children }: { children: ReactNode }) {
  const [client] = useState(createQueryClient);
  useEffect(() => () => { void client.cancelQueries(); }, [client]);
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

type Destination = NavigationEntry['id'] | 'settings' | 'more';

function Shell({ me, instanceAdmin, workspace, workspaces }: { me: User; instanceAdmin: boolean; workspace: Workspace; workspaces: Workspace[] }) {
  useBrowserNotifications(me.id, workspace.workspace_id);
  const t = useT();
  const locale = useLocale();
  const mobile = useNavigationSurface() === 'mobile';
  const url = useAppPath();
  const canonicalURL = canonicalWorkspaceHref(url);
  useEffect(() => {
    if (canonicalURL !== url) navigate(canonicalURL + location.hash, { replace: true });
  }, [canonicalURL, url]);
  const help = helpRoute(url.split('?')[0]);
  const backHref = help ? helpBackHref(help.section) : undefined;
  const [pathname, query] = (backHref ?? url).split('?');
  const path = workspaceRoute(pathname);
  const params = new URLSearchParams(query);
  const [head, tail, subpage] = path.split('/');
  const legacySettings: Record<string, SettingsSection> = { users: 'members', upgrades: 'server', harnesses: 'harnesses' };
  const root = destinations.find(item => item.id === head)?.id;
  const section: Destination = head === 'settings' || legacySettings[head] ? 'settings'
    : head === 'more' ? 'more' : root ?? 'explore';
  useEffect(() => {
    if (section === 'items' || section === 'agents' || section === 'assets') preloadMarkdownEditor();
  }, [section]);
  const settingsSection = section === 'settings' ? legacySettings[head] ?? tail : undefined;
  const itemId = section === 'items' && /^[1-9]\d{7}$/.test(tail ?? '') ? Number(tail) : undefined;
  const viewKey = params.get('view_key') ?? '';
  const encoded = /^(?:explorer?\/)?conversations\/([^/]+)$/.exec(path)?.[1];
  let conversationId: string | undefined;
  try { if (encoded) conversationId = decodeURIComponent(encoded); } catch { /* malformed deep link */ }
  const roundParam = params.get('round');
  const round = roundParam === null ? undefined : Number(roundParam);
  const summary = useConversation(conversationId ?? '', round);
  const current = summary.data?.conversation;
  const onCreated = (id: string) => {
    if (workspace.workspace_id === currentWorkspaceID()) navigate(workspaceHref('/explorer/conversations/' + encodeURIComponent(id)));
  };

  let content: ReactNode;
  switch (section) {
    case 'items': content = <Items key={viewKey} viewKey={viewKey} me={me} id={itemId}
      initialView={params.get('view') === 'conversation' ? 'conversation' : 'item'} update={params.get('update') ?? undefined} />; break;
    case 'agents': content = <Agents key={viewKey} viewKey={viewKey} me={me} id={params.get('agent_id') ?? ''} />; break;
    case 'node':
      content = <Nodes viewKey={viewKey} me={me} selected={params.get('node_name') ?? ''} clientID={params.get('device_id') ?? ''} />;
      break;
    case 'models': content = <Models />; break;
    case 'pages': content = <Pages key={viewKey} viewKey={viewKey} name={tail} me={me} />; break;
    case 'assets': content = <Assets key={viewKey} viewKey={viewKey} me={me} id={params.get('asset_id') ?? ''} />; break;
    case 'more': content = <MorePage />; break;
    case 'settings': content = <Settings section={settingsSection} designTopic={subpage} me={me} instanceAdmin={instanceAdmin} workspace={workspace} />; break;
    default:
      if (/^explorer?\/decisions$/.test(path)) { content = <MyDecisions key={viewKey} viewKey={viewKey} user={me.id} workspaces={workspaces} />; break; }
      content = <Explore active={current?.parent_conversation_id || conversationId} onCreated={onCreated}>
        {conversationId && <ConversationView key={conversationId} id={conversationId} selectedRound={round} selectedMessage={params.get('message') ?? undefined} header={<>
          {current?.parent_conversation_id && <Button variant="ghost" size="sm" nativeButton={false}
            render={<a href={workspaceHref('/explorer/conversations/' + encodeURIComponent(current.parent_conversation_id))} />}>
            <ArrowLeft />{t('nest.parent')}
          </Button>}
          {current && round === undefined ? <ConversationTitle key={current.id} conversation={current}
            onDeleted={() => navigate(workspaceHref(current.parent_conversation_id ? '/explorer/conversations/' + encodeURIComponent(current.parent_conversation_id) : '/explorer'))} />
            : <span className="min-w-0 flex-1 truncate leading-6 font-semibold">{current?.title || t('nav.explore')}</span>}
        </>} />}
      </Explore>;
  }
  const activeRoute = currentRoute();
  const categories = params.getAll('category');
  // A stale category link must not silently open the entire module.
  if (!help && activeRoute?.supports_category && categories.length &&
      (categories.length !== 1 || categories[0] !== activeRoute.category)) {
    content = <div className="grid content-start justify-items-start gap-3 p-4">
      <p role="alert">{t('router.unavailable')}</p>
      <a className="ui-link" href={categoryHref(activeRoute.module, '')}>{t('router.all')}</a>
    </div>;
  }
  const sectionLabel = help?.section === 'harnesses' ? 'nav.harnesses' : destinations.find(item => item.id === section)?.label ?? 'nav.explore';
  const account = <ProfileMenu me={me} workspace={workspace} workspaces={workspaces} canCreate={instanceAdmin}
    settingsActive={section === 'settings'} />;

  return <PageMenuScope activeSidebar={help ? 'help' : 'page'}>
    <div className="relative isolate flex h-dvh min-w-0 flex-col overflow-hidden bg-background sm:flex-row sm:bg-canvas">
      {mobile ? <header className="flex shrink-0 items-center justify-between px-3.5 pb-2 pt-[max(.5rem,env(safe-area-inset-top))]">
        <div><MobilePageMenu showPageLinks={section !== 'more'} /></div>
        {account}
      </header> : <DesktopNavigation section={section} account={account} />}
      <main id="main-content" tabIndex={-1} className={cn('workspace-frame relative', mobile && 'pb-[calc(4.25rem+env(safe-area-inset-bottom))]')}>
        {/* Keep drafts and view state available when returning from Help. */}
        <div key={activeRoute?.category ?? ''} className={help ? 'hidden' : 'contents'}><LoadingScope>{content}</LoadingScope></div>
        {help && backHref && <PageHelp page={t(sectionLabel)} backHref={backHref} section={help.section} topicID={help.topic} topics={featureHelp[help.section][locale]} />}
      </main>
      {mobile && <MobileNavigation section={section} />}
    </div>
  </PageMenuScope>;
}

function DesktopNavigation({ section, account }: { section: Destination; account: ReactNode }) {
  const t = useT();
  const { entries } = useNavigationView('desktop');
  const links = useMenuLinks(entries);
  const current = currentRoute();
  const selected = current?.path ? current.category : undefined;
  return <nav aria-label={t('nav.main')} className="flex w-16 shrink-0 flex-col items-center gap-1 px-1 py-3 text-nav">
    <div className="flex w-full min-w-0 flex-1 flex-col items-center gap-0.5 overflow-y-auto">
      {links.map(({ id, key, route, icon: Icon, label }) => <a key={key}
        href={route ? categoryHref(route.module, route.category!) : workspaceHref('/' + id)}
        title={route?.name || t(label)} aria-current={section === id && selected === route?.category ? 'page' : undefined}
        className="relative grid w-full shrink-0 place-items-center gap-1 rounded-md px-0.5 py-1.5 text-muted-foreground transition-colors hover:bg-accent focus-visible:outline-ring aria-[current=page]:bg-nav-active aria-[current=page]:text-foreground">
        <Icon className="size-[17px]" strokeWidth={1.75} /><span className="max-w-full truncate">{route?.name || t(label)}</span>
        {id === 'explore' && <InboxIndicator />}
      </a>)}
    </div>
    {account}
  </nav>;
}

import { QueryClientProvider } from '@tanstack/react-query';
import { WorkspacePicker } from '@/components/WorkspacePicker';
import { useWorkspaces, type Workspace } from '@/services/workspaces';
import { createQueryClient } from '@/lib/query';
import { defaultWorkspace, lastWorkspace, rememberWorkspace, useWorkspaceID, workspaceHref, workspaceRoute, workspaceFromHash } from '@/lib/workspace';
import { Issues } from '@/pages/Issues';
import { useIssue } from '@/services/issues';
import { useCallback, useEffect, useRef, useState, type ComponentType, type CSSProperties, type ReactNode } from 'react';
import { ArrowLeft, ArrowLeftRight, ArrowUpCircle, Bot, Boxes, Check, ChevronRight, Languages, LogOut, Menu, MonitorSmartphone, Plus, Users as UsersIcon, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { ConversationRename } from '@/components/ConversationRename';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Separator } from '@/components/ui/separator';
import {
  Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarHeader, SidebarInset,
  SidebarMenu, SidebarMenuAction, SidebarMenuButton, SidebarMenuItem, SidebarMenuSkeleton, SidebarMenuSub, SidebarMenuSubButton, SidebarMenuSubItem,
  SidebarProvider, SidebarRail, SidebarTrigger, useSidebar,
} from '@/components/ui/sidebar';
import { useBrowserNotifications } from '@/hooks/use-browser-notifications';
import { setActAs, useActAs } from '@/lib/actas';
import { cn } from '@/lib/utils';
import type { Conversation, User } from '@/lib/types';
import { Login } from '@/pages/Login';
import { Devices } from '@/pages/Devices';
import { ConversationView, NewConversation, STATUS_TONE, statusLabel } from '@/pages/Conversations';
import { useChildren, useConversation, useConversations } from '@/services/conversations';
import { useCurrentUser, useLogout } from '@/services/session';
import { useUsers } from '@/services/users';
import { Agents } from '@/pages/Agents';
import { Skills } from '@/pages/Skills';
import { Harnesses } from '@/pages/Harnesses';
import { Users } from '@/pages/Users';
import { Upgrades } from '@/pages/Upgrades';
import { getLocale, setLocale, useT } from '@/lib/i18n';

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
  const picker = <WorkspacePicker active={active} workspaces={workspaces.data} canCreate={me.role === 'admin'} />;
  return <ShellProvider>
    <WorkspaceScope key={JSON.stringify([active.workspace_id, me.id, actingAs])}>
      <Shell me={{ ...me, role: active.role }} instanceAdmin={me.role === 'admin'} workspace={active} picker={picker} />
    </WorkspaceScope>
  </ShellProvider>;
}

function WorkspaceScope({ children }: { children: ReactNode }) {
  const [client] = useState(createQueryClient);
  useEffect(() => () => { void client.cancelQueries(); }, [client]);
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

type PageKey = 'issues' | 'skills' | 'agents' | 'devices' | 'harnesses' | 'users' | 'upgrades';
const PAGES: { key: PageKey; label: `nav.${PageKey}`; icon: ComponentType; Page: ComponentType<{ me: User }>; admin?: boolean }[] = [
  { key: 'issues', label: 'nav.issues', icon: Boxes, Page: Issues },
  { key: 'agents', label: 'nav.agents', icon: Bot, Page: Agents },
  { key: 'skills', label: 'nav.skills', icon: Boxes, Page: Skills },
  { key: 'devices', label: 'nav.devices', icon: MonitorSmartphone, Page: Devices },
  { key: 'harnesses', label: 'nav.harnesses', icon: Boxes, Page: Harnesses, admin: true },
  { key: 'users', label: 'nav.users', icon: UsersIcon, Page: Users, admin: true },
  { key: 'upgrades', label: 'nav.upgrades', icon: ArrowUpCircle, Page: Upgrades, admin: true },
];

// 路由放在 hash 里:#/ 新会话,#/conversations/<id> 某个会话,#/agents 等是管理页;
type Route = { page: 'new' } | { page: 'conversation'; id: string } | { page: 'issue'; id: number } | { page: PageKey };
function parse(): Route {
  const h = decodeURIComponent(workspaceRoute());
  const issue = /^issues\/([1-9]\d{7})(?:\?|$)/.exec(h);
  if (issue) return { page: 'issue', id: Number(issue[1]) };
  if (h.startsWith('conversations/')) return { page: 'conversation', id: h.slice('conversations/'.length).split('?')[0] };
  const p = PAGES.find(p => p.key === h);
  return p ? { page: p.key } : { page: 'new' };
}
function href(r: Route) {
  switch (r.page) {
    case 'new': return '/';
    case 'issue': return `/issues/${r.id}`;
    case 'conversation': return `/conversations/${encodeURIComponent(r.id)}`;
    default: return `/${r.page}`;
  }
}
const go = (r: Route) => { location.hash = workspaceHref(href(r)); };
function useRoute() {
  const [route, setRoute] = useState(parse);
  useEffect(() => { const on = () => setRoute(parse()); addEventListener('hashchange', on); return () => removeEventListener('hashchange', on); }, []);
  return route;
}

/* 三种宽度，同一份侧栏(照 memory.talk):
   ≥1024  桌面：展开 / 图标栏由用户切换(记在 localStorage)
   768–1023 平板 / 横屏手机：默认图标栏，点开是挤开内容(不记)
   <768   竖屏手机：侧栏和主内容是横向吸附滚动的两整屏列，左右滑动切换，顶栏按钮兜底 */
const SIDEBAR_KEY = 'agentuse.sidebar';
function useMediaQuery(query: string) {
  const [matches, setMatches] = useState(() => typeof window !== 'undefined' && window.matchMedia(query).matches);
  useEffect(() => {
    const mql = window.matchMedia(query);
    const onChange = () => setMatches(mql.matches);
    mql.addEventListener('change', onChange); setMatches(mql.matches);
    return () => mql.removeEventListener('change', onChange);
  }, [query]);
  return matches;
}
function ShellProvider({ children }: { children: ReactNode }) {
  const large = useMediaQuery('(min-width: 1024px)');
  const [desktopOpen, setDesktopOpen] = useState(() => { try { return localStorage.getItem(SIDEBAR_KEY) !== 'collapsed'; } catch { return true; } });
  const [tabletOpen, setTabletOpen] = useState(false);
  const onOpenChange = (next: boolean) => {
    if (!large) { setTabletOpen(next); return; }
    setDesktopOpen(next); try { localStorage.setItem(SIDEBAR_KEY, next ? 'expanded' : 'collapsed'); } catch { /* 无痕模式 */ }
  };
  return <SidebarProvider style={{ '--sidebar-width': '15rem' } as CSSProperties} open={large ? desktopOpen : tabletOpen} onOpenChange={onOpenChange}>{children}</SidebarProvider>;
}

function Shell({ me, instanceAdmin, workspace, picker }: { me: User; instanceAdmin: boolean; workspace: Workspace; picker: ReactNode }) {
  useBrowserNotifications(me.id, workspace.workspace_id);
  const t = useT();
  const route = useRoute();
  const actAs = useActAs();
  const admin = me.role === 'admin';
  // 代为别人时，页面按那个用户的身份看(普通用户权限)。
  const effective: User = admin && actAs ? { id: actAs, name: actAs, role: 'user', created_at: 0 } : me;
  const pages = PAGES.filter(p => p.key === 'upgrades' ? instanceAdmin : !p.admin || admin);
  const conversations = useConversations();
  const { isMobile } = useSidebar();
  const params = new URLSearchParams(location.hash.split('?')[1]);
  const activeIssue = useIssue(route.page === 'issue' ? route.id : 0);
  const conversationId = route.page === 'conversation' ? route.id : route.page === 'issue' ? activeIssue.data?.issue.conversation_id : undefined;
  const roundParam = params.get('round');
  const round = roundParam === null ? undefined : Number(roundParam);
  const summary = useConversation(conversationId ?? '', round);
  const current = summary.data?.conversation;
  const page = pages.find(p => p.key === route.page);
  const title = route.page === 'new' ? t('nav.new') : route.page === 'conversation' ? current?.title || route.id
    : route.page === 'issue' ? activeIssue.data?.issue.title || `#${route.id}` : page ? t(page.label) : '';
  const heading = <>
    {picker}
    {current?.parent_conversation_id && <Button variant="ghost" size="sm" className="shrink-0 text-muted-foreground" nativeButton={false}
      render={<a href={workspaceHref(href({ page: 'conversation', id: current.parent_conversation_id }))} aria-label={t('nest.parent')} title={t('nest.parent')} />}>
      <ArrowLeft /><span className="hidden sm:inline">{t('nest.parent')}</span>
    </Button>}
    <span className="min-w-0 truncate text-sm font-semibold" title={title}>{title}</span>
    {current && round === undefined && <ConversationRename key={`${effective.id}:${current.id}`} conversation={current} />}
    {route.page === 'conversation' && current?.issue_status && <StatusBadge tone={current.issue_status === 'closed' ? 'muted' : 'ok'}>
      {t(current.issue_status === 'closed' ? 'issue.closed' : 'issue.open')}
    </StatusBadge>}
    {route.page === 'conversation' && current && current.status !== 'idle' && <span className="shrink-0 whitespace-nowrap"><StatusBadge tone={STATUS_TONE[current.status]}>{statusLabel(current.status)}</StatusBadge></span>}
    {admin && actAs && <span className="ml-auto shrink-0 truncate text-xs text-muted-foreground">{t('actAs.acting', { id: actAs })}</span>}
  </>;
  const content = route.page === 'issue'
    ? activeIssue.isPending ? <Loading /> : activeIssue.isError ? <ErrorState error={activeIssue.error} />
      : <ConversationView key={`issue-${route.id}`} id={activeIssue.data.issue.conversation_id} issueDetail={activeIssue.data}
        selectedUpdate={params.get('update') ?? undefined} onDeleted={() => go({ page: 'issues' })} />
    : route.page === 'conversation' ? <ConversationView key={route.id} id={route.id} selectedRound={round}
      selectedMessage={params.get('message') ?? undefined}
      onDeleted={() => go(current?.parent_conversation_id ? { page: 'conversation', id: current.parent_conversation_id } : { page: 'new' })} />
    : page ? <div className="min-w-0 flex-1 bg-panel">
      <div className="mx-auto w-full max-w-5xl px-4 py-6 sm:px-8 sm:py-8"><page.Page me={effective} /></div>
    </div>
    : <NewConversation onCreated={id => { if (workspace.workspace_id === workspaceFromHash()) go({ page: 'conversation', id }); }} />;
  const body = (onNavigate: () => void, onClose?: () => void) =>
    <SidebarBody me={me} pages={pages} route={route} parentId={current?.parent_conversation_id} conversations={conversations} onNavigate={onNavigate} onClose={onClose} />;
  if (isMobile) return <MobileShell route={route} body={body} heading={heading} page={content} />;
  return <>
    <Sidebar collapsible="icon" variant="inset">{body(() => undefined)}<SidebarRail /></Sidebar>
    <SidebarInset className="h-[calc(100svh-1rem)] min-h-0 min-w-0 overflow-hidden ring-1 ring-border shadow-xs">
      <header className="workspace-header">
        <SidebarTrigger className="-ml-1" />
        <Separator orientation="vertical" className="h-4" />
        {heading}
      </header>
      <main id="main-content" tabIndex={-1} className="flex min-h-0 flex-1 flex-col overflow-auto outline-none">{content}</main>
    </SidebarInset>
  </>;
}

/** 侧栏的内容：桌面放进 <Sidebar>,手机放进吸附列，同一份。 */
function SidebarBody({ me, pages, route, parentId, conversations, onNavigate, onClose }: {
  me: User; pages: typeof PAGES; route: Route; parentId?: string; conversations: ReturnType<typeof useConversations>;
  onNavigate: () => void; onClose?: () => void;
}) {
  const t = useT();
  const actAs = useActAs();
  const admin = me.role === 'admin';
  const nav = (r: Route) => { go(r); onNavigate(); };
  const logout = useLogout();
  return <>
    <SidebarHeader className="px-3 pt-3 pb-2">
      <SidebarMenu>
        <SidebarMenuItem className="flex items-center gap-1">
          <SidebarMenuButton size="lg" onClick={() => nav({ page: 'new' })} tooltip="agentuse">
            <img src="/agentuse-mark.png" alt="" width={32} height={32} className="size-7 shrink-0 rounded-lg grayscale" />
            <span className="truncate text-sm font-semibold tracking-tight">agentuse</span>
          </SidebarMenuButton>
          {onClose && <Button variant="ghost" size="icon" className="size-8 shrink-0" onClick={onClose} aria-label={t('nav.closeNav')}><X /></Button>}
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarHeader>
    <SidebarContent>
      <SidebarGroup><SidebarGroupContent><SidebarMenu>
        {pages.map(p => <SidebarMenuItem key={p.key}>
          <SidebarMenuButton isActive={route.page === p.key} onClick={() => nav({ page: p.key })} tooltip={t(p.label)}><p.icon /><span>{t(p.label)}</span></SidebarMenuButton>
        </SidebarMenuItem>)}
      </SidebarMenu></SidebarGroupContent></SidebarGroup>
      <ActAsPicker me={me} value={admin ? actAs : ''} />
      <SidebarGroup className="group-data-[collapsible=icon]:hidden">
        <SidebarGroupLabel>{t('nav.tabConversations')}</SidebarGroupLabel>
        <ConversationList conversations={conversations} route={route} parentId={parentId} nav={nav} />
      </SidebarGroup>
    </SidebarContent>
    <SidebarFooter className="border-t border-sidebar-border">
      <SidebarMenu><LanguageItem /><SidebarMenuItem className="flex items-center gap-1">
        <SidebarMenuButton size="lg" className="flex-1" tooltip={me.name}>
          <div className="flex size-8 items-center justify-center rounded-full bg-background text-sm font-medium">{me.name.slice(0, 1).toUpperCase()}</div>
          <div className="grid flex-1 text-left text-sm leading-tight"><span className="truncate font-semibold">{me.name}</span><span className="truncate text-xs text-muted-foreground">{admin ? t('common.admin') : t('common.normalUser')}</span></div>
        </SidebarMenuButton>
        <SidebarMenuAction onClick={() => logout.mutate()} title={t('nav.logout')} className="group-data-[collapsible=icon]:hidden"><LogOut /></SidebarMenuAction>
      </SidebarMenuItem></SidebarMenu>
    </SidebarFooter>
  </>;
}

const dotClass = (s: Conversation['status']) => s === 'running' ? 'animate-pulse bg-sky-500' : s === 'waiting' ? 'animate-pulse bg-amber-500' : 'bg-amber-500';

/** Root conversations, with direct children nested below collaborative roots. */
function ConversationList({ conversations, route, parentId, nav }: { conversations: ReturnType<typeof useConversations>; route: Route; parentId?: string; nav: (r: Route) => void }) {
  const t = useT();
  if (conversations.isPending) return <SidebarMenu>{[1, 2, 3].map(i => <SidebarMenuItem key={i}><SidebarMenuSkeleton /></SidebarMenuItem>)}</SidebarMenu>;
  if (conversations.isError) return <p className="px-2 text-xs text-destructive">{t('nav.sessionsFailed')}</p>;
  if (!conversations.data.length) return <div className="m-2 grid justify-items-center gap-3 rounded-xl border border-dashed px-3 py-6 text-center">
    <p className="text-sm text-muted-foreground">{t('nav.noConversations')}</p>
    <Button variant="secondary" size="sm" className="rounded-full" onClick={() => nav({ page: 'new' })}><Plus />{t('nav.new')}</Button>
  </div>;
  return <SidebarMenu>
    <SidebarMenuItem><SidebarMenuButton isActive={route.page === 'new'} onClick={() => nav({ page: 'new' })} className="text-muted-foreground"><Plus /><span>{t('nav.new')}</span></SidebarMenuButton></SidebarMenuItem>
    <ConversationItems list={conversations.data} route={route} parentId={parentId} nav={nav} />
  </SidebarMenu>;
}

/** 会话列表：没完成的在上面，已完成的收在最下面的「已完成 (n)」里，默认折叠。 */
function ConversationItems({ list, route, parentId, nav }: { list: Conversation[]; route: Route; parentId?: string; nav: (r: Route) => void }) {
  const t = useT();
  const open = list.filter(s => s.status !== 'resolved');
  const done = list.filter(s => s.status === 'resolved');
  const item = (s: Conversation) => <ConversationTreeItem key={s.id} conversation={s} route={route} parentId={parentId} nav={nav} />;
  return <>
    {open.map(item)}
    {done.length > 0 && <details className="group/done" open={done.some(s => route.page === 'conversation' && (route.id === s.id || parentId === s.id)) || undefined}>
      <summary className="flex cursor-pointer list-none items-center gap-1 px-2 py-1.5 text-xs text-muted-foreground hover:text-foreground">
        <ChevronRight className="size-3.5 transition-transform group-open/done:rotate-90" />{t('conversation.resolved', { n: done.length })}
      </summary>
      {done.map(item)}
    </details>}
  </>;
}

function ConversationTreeItem({conversation: x, route, parentId, nav}: {conversation:Conversation;route:Route;parentId?:string;nav:(r:Route)=>void}) {
  const t=useT();
  const selected=route.page==='conversation' && (route.id===x.id || parentId===x.id);
  const [expanded,setExpanded]=useState(selected);
  useEffect(()=>{if(selected)setExpanded(true)},[selected]);
  const children=useChildren(x.id,x.mode==='collaborative' && expanded);
  return <SidebarMenuItem>
    <SidebarMenuButton isActive={route.page==='conversation' && route.id===x.id} onClick={()=>nav({page:'conversation',id:x.id})} title={x.title||x.id} className={cn(x.status==='resolved' && 'text-muted-foreground')}>
      <span className="truncate pr-6">{x.title||x.id}</span>
      {x.status!=='idle' && x.status!=='resolved' && <span className={cn('size-2 shrink-0 rounded-full',dotClass(x.status))} title={statusLabel(x.status)}/>}
    </SidebarMenuButton>
    {x.mode==='collaborative' && <><SidebarMenuAction onClick={()=>setExpanded(v=>!v)} aria-label={t('nest.children')} aria-expanded={expanded}><ChevronRight className={cn('transition-transform',expanded && 'rotate-90')}/></SidebarMenuAction>
      {expanded && <SidebarMenuSub>
        {children.isPending && <li className="px-2 py-1 text-xs text-muted-foreground">{t('common.loading')}</li>}
        {children.isError && <li className="px-2 py-1 text-xs text-destructive">{t('nav.sessionsFailed')}</li>}
        {children.data?.length===0 && <li className="px-2 py-1 text-xs text-muted-foreground">{t('nest.noChildren')}</li>}
        {children.data?.map(child=><SidebarMenuSubItem key={child.id}><SidebarMenuSubButton render={<button type="button" />} isActive={route.page==='conversation' && route.id===child.id} onClick={()=>nav({page:'conversation',id:child.id})} className="w-full cursor-pointer text-left"><span className="truncate">{child.title||child.id}</span>{child.status!=='idle'&&<span className="ml-auto text-[10px] text-muted-foreground">{statusLabel(child.status)}</span>}</SidebarMenuSubButton></SidebarMenuSubItem>)}
      </SidebarMenuSub>}
    </>}
  </SidebarMenuItem>;
}

/** 竖屏手机：侧栏 | 主内容 两个整屏列横向吸附，左右滑动切换。 */
function MobileShell({ route, body, heading, page }: {
  route: Route; body: (onNavigate: () => void, onClose?: () => void) => ReactNode; heading: ReactNode; page: ReactNode;
}) {
  const t = useT();
  const track = useRef<HTMLDivElement>(null);
  const [col, setCol] = useState(1);
  const goTo = useCallback((index: number, smooth = true) => {
    const el = track.current; const target = el?.children[index] as HTMLElement | undefined;
    if (el && target) el.scrollTo({ left: target.offsetLeft, behavior: smooth ? 'smooth' : 'auto' });
  }, []);
  useEffect(() => { goTo(1, false); }, [goTo]);                                        // 初始停在主内容
  const key = href(route);
  useEffect(() => { goTo(1); }, [key, goTo]);                                            // 导航后回到主内容
  const onScroll = () => { const el = track.current; if (el) setCol(Math.round(el.scrollLeft / el.clientWidth)); };   // 两列等宽：一列一页
  const safe = 'pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]';
  return <div ref={track} onScroll={onScroll} className="flex h-dvh w-full snap-x snap-mandatory overflow-x-auto overflow-y-hidden overscroll-x-contain bg-background [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
    <div className={cn('group flex h-full w-full shrink-0 snap-start flex-col bg-sidebar text-sidebar-foreground', safe)} data-state="expanded" aria-label={t('nav.main')} aria-hidden={col !== 0}>
      {body(() => goTo(1), () => goTo(1))}
    </div>
    <div className={cn('flex h-full w-full shrink-0 snap-start flex-col', safe)} aria-hidden={col !== 1}>
      <header className="workspace-header gap-1">
        <Button variant="ghost" size="icon" aria-label={col === 0 ? t('nav.closeNav') : t('nav.openNav')} aria-expanded={col === 0} onClick={() => goTo(col === 0 ? 1 : 0)}><Menu /></Button>
        {heading}
      </header>
      <main id="main-content" tabIndex={-1} className="flex min-h-0 min-w-0 flex-1 flex-col overflow-auto outline-none">{page}</main>
    </div>
  </div>;
}

/** 当前身份：灰色的名字;管理员旁边多一个切换按钮，点开是可搜索的用户列表。 */
function ActAsPicker({ me, value }: { me: User; value: string }) {
  const t = useT();
  const admin = me.role === 'admin';
  const [open, setOpen] = useState(false);
  const users = useUsers(admin);
  const acting = value ? users.data?.find(u => u.id === value) : undefined;
  const name = value ? acting?.name || value : admin ? t('actAs.self', { name: me.name }) : me.name;
  const pick = (id: string) => { setOpen(false); if (id !== value) { setActAs(id); go({ page: 'new' }); } };
  return <SidebarGroup className="py-0 group-data-[collapsible=icon]:hidden">
    <SidebarGroupLabel>{t('actAs.label')}</SidebarGroupLabel>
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
  </SidebarGroup>;
}

/** 中英文切换：显示的是要切过去的那种语言。 */
export function LanguageItem() {
  const t = useT();
  return <SidebarMenuItem>
    <SidebarMenuButton onClick={() => setLocale(getLocale() === 'zh' ? 'en' : 'zh')} tooltip={t('nav.language')}><Languages /><span>{t('nav.language')}</span></SidebarMenuButton>
  </SidebarMenuItem>;
}

import { useSyncExternalStore } from 'react';
import type { components } from '@/api/schema';
import { queryClient, workspacesKey } from '@/lib/query';

export const defaultWorkspace = 'default';
export const defaultItemCode = 'issue';
export const defaultItemName = '问题';
const lastWorkspaceKey = 'agentuse.workspace';
const businessResource = /^\/api\/(nodes|cloudprofiles|agents|assets|pages|browser|conversations|devices|deviceports|explore|harnesses|items|metrics|models|users|views)(?=[/?]|$)/;
const workspacePrefix = /^\/([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)(?=\/|$)/;
const workspacePage = /^(?:explorer?|conversations|items|agents|node|models|assets|pages|more|settings|users|harnesses|upgrades)(?:\/|$)/;
const helpSections = ['explorer', 'items', 'agents', 'node', 'models', 'assets', 'harnesses'] as const;
export type HelpSection = typeof helpSections[number];
export const helpTopics = ['use', 'api', 'schema', 'faq'] as const;
export const harnessHelpTopics = ['use', 'claude-code'] as const;
export type HelpTopicID = typeof helpTopics[number] | typeof harnessHelpTopics[number];
const navigationEvent = 'agentuse:navigate';

function workspaceByID(id: string) {
  return queryClient.getQueryData<components['schemas']['Workspace'][]>(workspacesKey)
    ?.find(workspace => workspace.workspace_id === id);
}

export type Route = components['schemas']['Route'];
export const moduleMenus = {
  explorer: 'explore', item: 'items', agent: 'agents', device: 'node',
  model: 'models', asset: 'assets', page: 'pages',
} as const;

export function webSegment(id: string) {
  switch (id) {
    case 'explore': return 'explorer';
    case 'items': return defaultItemCode;
    case 'agents': case 'assets': case 'pages': case 'models': return id.slice(0, -1);
    default: return id;
  }
}

function resolveRoute(id: string, segment: string) {
  // Old menu keys are accepted on incoming links, but are not previous user IDs.
  return workspaceByID(id)?.routes?.find(route => {
    if (route.path === segment || route.aliases?.includes(segment)) return true;
    if (route.category) return false;
    const menu = moduleMenus[route.module];
    return segment === menu || segment === webSegment(menu) ||
      (route.module === 'item' && (segment === 'item' || segment === 'issues'));
  });
}

export function currentRoute() {
  const segment = location.pathname.split('/')[2];
  if (!segment) return;
  const id = currentWorkspaceID();
  const route = resolveRoute(id, segment);
  if (!route || route.category) return route;
  if (route.module === 'device' && location.pathname.split('/')[3] !== 'clients') return route;
  const key = new URLSearchParams(location.search).get('category');
  return key && workspaceByID(id)?.routes?.find(r => r.module === route.module && r.category === key) || route;
}

export function activeCategory(kind: string) {
  const route = currentRoute();
  return route?.module === kind ? route.category : undefined;
}

// The node menu hosts the registration list under /clients. Only that list
// uses device categories, independently of the nodes' own saved views.
function listBase(kind: string) {
  return kind === 'node' ? '/node' : kind === 'device' ? '/node/clients' : '/' + kind + 's';
}

export function categoryHref(kind: string, category: string) {
  const entry = workspaceByID(currentWorkspaceID())?.routes?.find(r => r.module === kind && r.category === category);
  const base = workspaceHref(listBase(kind));
  if (!entry) return base;
  return entry.path ? '/' + currentWorkspaceID() + '/' + entry.path : base + '?category=' + entry.category;
}

function helpBase(section: HelpSection) {
  return section === 'harnesses' ? 'settings/harnesses' : section;
}

export function helpHref(section: HelpSection, topic: HelpTopicID = 'use') {
  return scopedHref(`/${helpBase(section)}/help/${topic}`);
}

export function helpRoute(path: string) {
  const match = /^(.+)\/help(?:\/([^/]*))?\/?$/.exec(workspaceRoute(path));
  if (!match) return undefined;
  const section = helpSections.find(value => helpBase(value) === match[1]);
  if (!section) return undefined;
  const topics: readonly HelpTopicID[] = section === 'harnesses' ? harnessHelpTopics : helpTopics;
  const topic = topics.find(value => value === (match[2] || 'use'));
  return topic ? { section, topic } : undefined;
}

function isWorkspacePath(path: string) {
  const prefix = workspacePrefix.exec(path)?.[0];
  if (!prefix) return false;
  const route = path.slice(prefix.length + 1);
  return route === '' || workspacePage.test(workspaceRoute(path));
}

function previousWorkspacePage(path: string) {
  const previous = history.state?.helpReturnTo;
  if (typeof previous !== 'string' || !previous.startsWith('/') || previous.startsWith('//')) return undefined;
  const previousPath = previous.split('?')[0];
  const help = helpRoute(path);
  const match = workspacePrefix.exec(path);
  if (!help || !match || !isWorkspacePath(previousPath) || helpRoute(previousPath)) return undefined;
  if (workspacePrefix.exec(previousPath)?.[1] !== match[1]) return undefined;
  const route = workspaceRoute(previousPath);
  const base = helpBase(help.section);
  if (route === base || route.startsWith(base + '/') ||
    (help.section === 'explorer' && ['explore', 'conversations', ''].includes(route.split('/')[0]))) return previous;
}

export function currentWorkspaceID() {
  return workspacePrefix.exec(location.pathname)?.[1] ?? defaultWorkspace;
}

export function workspaceRoute(path: string) {
  const id = workspacePrefix.exec(path)?.[1] ?? currentWorkspaceID();
  const route = path.replace(workspacePrefix, '').replace(/^\//, '');
  const segment = route.split(/[/?]/, 1)[0];
  const match = segment && resolveRoute(id, segment);
  if (!match) return route;
  if (match.module === 'device' && match.category && !route.startsWith(segment + '/help')) {
    return 'node/clients' + route.slice(segment.length);
  }
  const head = match.module === 'explorer' ? 'explorer' : moduleMenus[match.module];
  return head + route.slice(segment.length);
}

export function workspaceAPIPath(path: string, id = currentWorkspaceID()) {
  if (/^\/api\/workspaces(?=[/?]|$)/.test(path)) return path.replace('/api/workspaces', '/api/v1/namespaces');
  if (!businessResource.test(path)) return path;
  const resource = path.slice(4).replace(/^\/devices\/dev_/, '/devices/dev-');
  return `/apis/agentuse.net/v1/namespaces/${encodeURIComponent(id)}${resource}`;
}

export function workspaceHref(route: string, id = currentWorkspaceID()) {
  const path = route.replace(/^\/([^/?#]+)/, (_, segment: string) => {
    const key = segment === 'explorer' ? 'explore' : segment;
    const root = workspaceByID(id)?.routes?.find(r => !r.category && moduleMenus[r.module] === key);
    return '/' + (root?.path || webSegment(key));
  });
  return '/' + id + path;
}

// Only list/detail links keep the active category. The main menu always opens the full module.
function scopedHref(route: string) {
  const current = currentRoute();
  const head = route.split(/[/?]/)[1];
  if (!current?.category || moduleMenus[current.module] !== head) return workspaceHref(route);
  const base = listBase(current.module);
  if (current.module === 'device' && route.split('?')[0] !== base) return workspaceHref(route);
  if (current.path) return '/' + currentWorkspaceID() + '/' + current.path + route.slice(base.length);
  return workspaceHref(route) + (route.includes('?') ? '&' : '?') + 'category=' + current.category;
}

// Keep the list view when following item links. The detail tab uses its own "view" parameter.
export function itemHref({ id, update, viewKey = new URLSearchParams(location.search).get('view_key') ?? '' }: {
  id?: number; update?: string; viewKey?: string;
} = {}) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  if (update) query.set('update', update);
  return scopedHref('/items' + (id ? '/' + id : '') + (query.size ? '?' + query : ''));
}

type ListLocation = { id?: string; viewKey: string };

function listHref(kind: 'agent' | 'asset' | 'device' | 'node', { id, viewKey }: ListLocation) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  if (id) query.set(kind === 'node' ? 'node_name' : kind + '_id', id);
  return scopedHref(listBase(kind) + (query.size ? '?' + query : ''));
}

export function pageHref({ id, viewKey }: ListLocation) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  return scopedHref('/pages' + (id ? '/' + encodeURIComponent(id) : '') + (query.size ? '?' + query : ''));
}

export const agentHref = (location: ListLocation) => listHref('agent', location);
export const assetHref = (location: ListLocation) => listHref('asset', location);
export const nodeHref = (location: ListLocation) => listHref('node', location);
export const deviceHref = (location: ListLocation) => listHref('device', location);

export function canonicalWorkspaceHref(path: string) {
  const [, id, segment] = path.split(/[/?]/);
  if (!id || !segment) return path;
  const route = resolveRoute(id, segment);
  if (!route || route.path === segment) return path;
  const tail = path.slice(id.length + segment.length + 2);
  if (route.path) return '/' + id + '/' + route.path + tail;
  const root = workspaceHref(listBase(route.module) + tail, id);
  const [pathname, query] = root.split('?');
  const params = new URLSearchParams(query);
  params.set('category', route.category!);
  return pathname + '?' + params;
}

export function helpBackHref(section: HelpSection) {
  return previousWorkspacePage(location.pathname) ?? workspaceHref('/' + helpBase(section));
}

export function subscribeNavigation(change: () => void) {
  addEventListener(navigationEvent, change);
  addEventListener('popstate', change);
  return () => {
    removeEventListener(navigationEvent, change);
    removeEventListener('popstate', change);
  };
}

const appPath = () => location.pathname + location.search;
export const useAppPath = () => useSyncExternalStore(subscribeNavigation, appPath);
export const useWorkspaceID = () => useSyncExternalStore(subscribeNavigation, currentWorkspaceID);

export function navigate(href: string, { replace = false, helpReturnTo }: { replace?: boolean; helpReturnTo?: string } = {}) {
  const target = new URL(href, location.origin);
  const targetPath = target.pathname + target.search + target.hash;
  if (targetPath === appPath() && !location.hash && !helpReturnTo) return;
  const state = helpRoute(target.pathname)
    ? { helpReturnTo: helpReturnTo ?? (helpRoute(location.pathname) ? previousWorkspacePage(target.pathname) : appPath()) }
    : null;
  if (replace) history.replaceState(state, '', targetPath);
  else history.pushState(state, '', targetPath);
  dispatchEvent(new Event(navigationEvent));
}

function normalizeURL() {
  if (location.pathname === '/' && /^#\/(?!\/)/.test(location.hash)) {
    const legacy = new URL(location.hash.slice(1), location.origin);
    if (legacy.origin !== location.origin) return;
    const scopedPath = legacy.pathname.replace(/^\/workspaces(?=\/)/, '');
    if (isWorkspacePath(scopedPath)) {
      navigate(scopedPath + legacy.search, { replace: true });
    } else if (workspacePage.test(legacy.pathname.slice(1))) {
      navigate(workspaceHref(legacy.pathname, defaultWorkspace) + legacy.search, { replace: true });
    } else if (legacy.pathname === '/') {
      navigate('/' + location.search, { replace: true });
    }
  }
  if (isWorkspacePath(location.pathname)) {
    const query = new URLSearchParams(location.search);
    const path = location.pathname
      .replace(/^(\/[^/]+)\/(?:settings\/devices|harnesses)\/?$/, '$1/settings/harnesses');
    if (query.get('help') === '1') {
      query.delete('help');
      const previous = path + (query.size ? '?' + query : '');
      navigate(workspaceHref('/explorer/help/use'), { replace: true, helpReturnTo: previous });
    } else if (helpRoute(path) && /\/help\/?$/.test(path)) {
      navigate(path.replace(/\/$/, '') + '/use' + location.search, { replace: true });
    } else if (path !== location.pathname) {
      navigate(path + location.search, { replace: true });
    }
  }
}

export function initializeNavigation() {
  normalizeURL();
  addEventListener('popstate', normalizeURL);
  addEventListener('hashchange', normalizeURL);
  document.addEventListener('click', event => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const link = event.target instanceof Element ? event.target.closest('a[href]') : null;
    if (!(link instanceof HTMLAnchorElement) || link.hasAttribute('download') || (link.target && link.target !== '_self')) return;
    const target = new URL(link.href);
    if (target.origin !== location.origin || target.hash || !isWorkspacePath(target.pathname)) return;
    event.preventDefault();
    navigate(target.href);
  });
}

export function rememberWorkspace(id: string) {
  try { localStorage.setItem(lastWorkspaceKey, id); } catch { /* storage unavailable */ }
}

export function lastWorkspace() {
  try { return localStorage.getItem(lastWorkspaceKey); } catch { return null; }
}

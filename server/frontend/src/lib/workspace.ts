import { useSyncExternalStore } from 'react';
import type { components } from '@/api/schema';
import { queryClient, workspacesKey } from '@/lib/query';

export const defaultWorkspace = 'default';
export const defaultItemCode = 'issue';
export const defaultItemName = '问题';
const lastWorkspaceKey = 'agentuse.workspace';
const businessResource = /^\/api\/(nodes|cloudprofiles|agents|assets|pages|browser|conversations|devices|deviceports|explore|harnesses|issues|metrics|models|users|views)(?=[/?]|$)/;
const workspacePrefix = /^\/([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)(?=\/|$)/;
const workspacePage = /^(?:explorer?|conversations|issues|agents|node|models|assets|pages|more|settings|users|harnesses|upgrades)(?:\/|$)/;
const helpSections = ['explorer', 'issues', 'agents', 'node', 'models', 'assets', 'harnesses'] as const;
export type HelpSection = typeof helpSections[number];
export const helpTopics = ['use', 'api', 'schema', 'faq'] as const;
export const harnessHelpTopics = ['use', 'claude-code'] as const;
export type HelpTopicID = typeof helpTopics[number] | typeof harnessHelpTopics[number];
const navigationEvent = 'agentuse:navigate';

function workspaceByID(id: string) {
  return queryClient.getQueryData<components['schemas']['Workspace'][]>(workspacesKey)
    ?.find(workspace => workspace.workspace_id === id);
}

function itemCode(id: string) {
  return workspaceByID(id)?.item_code || defaultItemCode;
}

export function webSegment(id: string) {
  return id === 'explore' ? 'explorer' : id === 'issues' ? defaultItemCode : id;
}

function helpBase(section: HelpSection) {
  return section === 'harnesses' ? 'settings/harnesses' : section;
}

export function helpHref(section: HelpSection, topic: HelpTopicID = 'use') {
  return workspaceHref(`/${helpBase(section)}/help/${topic}`);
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
  if (segment === itemCode(id) || segment === defaultItemCode) return 'issues' + route.slice(segment.length);
  const alias = segment && workspaceByID(id)?.navigation?.find(entry => entry.code === segment);
  return alias ? webSegment(alias.id) + route.slice(segment.length) : route;
}

export function workspaceAPIPath(path: string, id = currentWorkspaceID()) {
  if (/^\/api\/workspaces(?=[/?]|$)/.test(path)) return path.replace('/api/workspaces', '/api/v1/namespaces');
  if (!businessResource.test(path)) return path;
  const resource = itemPath(path.slice(4), id).replace(/^\/devices\/dev_/, '/devices/dev-');
  return `/apis/agentuse.net/v1/namespaces/${encodeURIComponent(id)}${resource}`;
}

function itemPath(path: string, id: string) {
  return path.replace(/^\/issues(?=\/|\?|$)/, '/' + itemCode(id));
}

export function workspaceHref(route: string, id = currentWorkspaceID()) {
  const path = route.replace(/^\/([^/?#]+)/, (_, segment: string) => {
    if (segment === 'issues') return '/' + itemCode(id);
    const key = segment === 'explorer' ? 'explore' : segment;
    const alias = workspaceByID(id)?.navigation?.find(entry => entry.id === key);
    return '/' + (alias?.code || webSegment(key));
  });
  return '/' + id + path;
}

// Keep the list view when following item links. The detail tab uses its own "view" parameter.
export function issueHref({ id, update, viewKey = new URLSearchParams(location.search).get('view_key') ?? '' }: {
  id?: number; update?: string; viewKey?: string;
} = {}) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  if (update) query.set('update', update);
  return workspaceHref('/issues' + (id ? '/' + id : '') + (query.size ? '?' + query : ''));
}

type ListLocation = { id?: string; viewKey: string };

function listHref(kind: 'agent' | 'asset' | 'device' | 'node', { id, viewKey }: ListLocation) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  if (id) query.set(kind === 'node' ? 'node_name' : kind + '_id', id);
  const path = kind === 'node' ? '/node' : kind === 'device' ? '/node/clients' : '/' + kind + 's';
  return workspaceHref(path + (query.size ? '?' + query : ''));
}

export function pageHref({ id, viewKey }: ListLocation) {
  const query = new URLSearchParams();
  if (viewKey) query.set('view_key', viewKey);
  return workspaceHref('/pages' + (id ? '/' + encodeURIComponent(id) : '') + (query.size ? '?' + query : ''));
}

export const agentHref = (location: ListLocation) => listHref('agent', location);
export const assetHref = (location: ListLocation) => listHref('asset', location);
export const nodeHref = (location: ListLocation) => listHref('node', location);
export const deviceHref = (location: ListLocation) => listHref('device', location);

export function canonicalWorkspaceHref(path: string) {
  const id = workspacePrefix.exec(path)?.[1];
  const route = workspaceRoute(path);
  if (id && /^(?:issues|explorer?|agents|assets|node|models|pages)(?=\/|\?|$)/.test(route)) return workspaceHref('/' + route, id);
  return path;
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
  const targetPath = target.pathname + target.search;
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
    const path = location.pathname.replace(/^(\/[^/]+)\/explore(?=\/|$)/, '$1/explorer')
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

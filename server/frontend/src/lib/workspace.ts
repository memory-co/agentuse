import { useSyncExternalStore } from 'react';

export const defaultWorkspace = 'default';
const lastWorkspaceKey = 'agentuse.workspace';
const businessResource = /^\/api\/(agents|assets|browser|conversations|devices|explore|harnesses|issues|models|skills|users|views)(?=[/?]|$)/;
const workspacePrefix = /^\/(default|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})(?=\/|$)/;
const workspacePage = /^(?:explorer?|conversations|issues|agents|devices|models|assets|more|settings|skills|users|harnesses|upgrades)(?:\/|$)/;
export const helpSections = ['explorer', 'issues', 'agents', 'devices', 'models', 'assets'] as const;
export type HelpSection = typeof helpSections[number];
export const helpTopics = ['use', 'api', 'schema', 'faq'] as const;
export type HelpTopicID = typeof helpTopics[number];
const navigationEvent = 'agentuse:navigate';

export function helpRoute(path: string) {
  const [section, help, topic, extra] = workspaceRoute(path).split('/');
  if (help !== 'help' || extra || !helpSections.includes(section as HelpSection)) return undefined;
  if (topic && !helpTopics.includes(topic as HelpTopicID)) return undefined;
  return { section: section as HelpSection, topic: (topic || 'use') as HelpTopicID };
}

function isWorkspacePath(path: string) {
  const prefix = workspacePrefix.exec(path)?.[0];
  if (!prefix) return false;
  const route = path.slice(prefix.length + 1);
  return route === '' || workspacePage.test(route);
}

function previousWorkspacePage(path: string) {
  const previous = history.state?.helpReturnTo;
  if (typeof previous !== 'string' || !previous.startsWith('/') || previous.startsWith('//')) return undefined;
  const previousPath = previous.split('?')[0];
  const help = helpRoute(path);
  const match = workspacePrefix.exec(path);
  if (!help || !match || !isWorkspacePath(previousPath) || helpRoute(previousPath)) return undefined;
  if (workspacePrefix.exec(previousPath)?.[1] !== match[1]) return undefined;
  const [section] = workspaceRoute(previousPath).split('/');
  if (section === help.section || (help.section === 'explorer' && ['explore', 'conversations', ''].includes(section))) return previous;
}

export function currentWorkspaceID() {
  return workspacePrefix.exec(location.pathname)?.[1] ?? defaultWorkspace;
}

export function workspaceRoute(path: string) {
  return path.replace(workspacePrefix, '').replace(/^\//, '');
}

export function workspaceAPIPath(path: string, id = currentWorkspaceID()) {
  return businessResource.test(path) ? `/api/workspaces/${id}${path.slice(4)}` : path;
}

export function workspaceHref(route: string, id = currentWorkspaceID()) {
  return `/${id}${route.replace(/^\/explore(?=\/|\?|$)/, '/explorer')}`;
}

export function helpBackHref(section: HelpSection) {
  return previousWorkspacePage(location.pathname) ?? workspaceHref('/' + section);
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

import { useSyncExternalStore } from 'react';

export const defaultWorkspace = 'default';
const lastWorkspaceKey = 'agentuse.workspace';
const businessResource = /^\/api\/(agents|assets|browser|conversations|devices|explore|harnesses|issues|models|skills|users)(?=[/?]|$)/;

export function workspaceFromHash() {
  return /^#\/workspaces\/([a-z0-9-]+)(?=\/|$)/.exec(location.hash)?.[1] ?? defaultWorkspace;
}

export function workspaceRoute() {
  return location.hash.replace(/^#(?:\/workspaces\/[a-z0-9-]+)?\/?/, '');
}

function subscribeHash(change: () => void) {
  addEventListener('hashchange', change);
  return () => removeEventListener('hashchange', change);
}

export const useWorkspaceID = () => useSyncExternalStore(subscribeHash, workspaceFromHash);

export function workspaceAPIPath(path: string, id = workspaceFromHash()) {
  return businessResource.test(path) ? `/api/workspaces/${id}${path.slice(4)}` : path;
}

export function workspaceHref(route: string, id = workspaceFromHash()) {
  return `#/workspaces/${id}${route}`;
}

export function rememberWorkspace(id: string) {
  try { localStorage.setItem(lastWorkspaceKey, id); } catch { /* storage unavailable */ }
}

export function lastWorkspace() {
  try { return localStorage.getItem(lastWorkspaceKey); } catch { return null; }
}

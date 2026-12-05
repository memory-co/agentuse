import { useSyncExternalStore } from 'react';
import { currentWorkspaceID, subscribeNavigation } from '@/lib/workspace';

// Acting as a member applies only to the workspace in which the choice was made.
const listeners = new Set<() => void>();
const selected = new Map<string, string>();

export const getActAs = () => selected.get(currentWorkspaceID()) ?? '';
export function setActAs(id: string) {
  if (id === getActAs()) return;
  selected.set(currentWorkspaceID(), id);
  listeners.forEach(listener => listener());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  const stop = subscribeNavigation(listener);
  return () => { listeners.delete(listener); stop(); };
}

export function clearActAs() {
  selected.clear();
  listeners.forEach(listener => listener());
}

export const useActAs = () => useSyncExternalStore(subscribe, getActAs);
const AS_MEMBER = /^\/api\/workspaces\/[^/]+\/(agents|assets|browser|conversations|devices|explore|harnesses|issues|models|skills)(?=[/?]|$)/;
export const actAsHeaders = (path: string, user = getActAs()): Record<string, string> =>
  user && AS_MEMBER.test(path) ? { 'X-Agentuse-User': user } : {};

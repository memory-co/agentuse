import { createContext, useContext, useMemo, useSyncExternalStore } from 'react';
import { Box, PanelsTopLeft, Cpu, createLucideIcon, ListChecks, MonitorSmartphone, Orbit } from 'lucide-react';
import type { Workspace } from '@/services/workspaces';
import { navigationItemIcon } from '@/lib/item-icons';

export const AgentIcon = createLucideIcon('Agent', [
  ['circle', { cx: '12', cy: '12', r: '9', key: 'outline' }],
  ['path', { d: 'M9 9.5v5m6-5v5', key: 'eyes' }],
]);

export const destinations = [
  { id: 'explore', icon: Orbit, label: 'nav.explore' },
  { id: 'issues', icon: ListChecks, label: 'nav.rail.issues' },
  { id: 'agents', icon: AgentIcon, label: 'nav.rail.agents' },
  { id: 'devices', icon: MonitorSmartphone, label: 'nav.rail.devices' },
  { id: 'models', icon: Cpu, label: 'nav.models' },
  { id: 'assets', icon: Box, label: 'nav.assets' },
  { id: 'pages', icon: PanelsTopLeft, label: 'nav.pages' },
] as const;

export type NavigationEntry = typeof destinations[number];
export type NavigationSurface = 'mobile' | 'desktop';

export const NavigationContext = createContext<Workspace | undefined>(undefined);

export function useDestinations(): NavigationEntry[] {
  const workspace = useContext(NavigationContext);
  return useMemo(() => destinations.map(entry => {
    const icon = entry.id === 'issues' ? workspace?.item_icon
      : workspace?.navigation?.find(alias => alias.id === entry.id)?.icon;
    return icon ? { ...entry, icon: navigationItemIcon(icon) } : entry;
  }), [workspace]);
}

export function orderedNavigation(surface: NavigationSurface, available: NavigationEntry[], items?: string[]) {
  const order = items ?? (surface === 'mobile' ? ['explore', 'agents'] : available.map(item => item.id));
  const entries = order.flatMap(id => available.find(item => item.id === id) ?? []);
  return surface === 'mobile' ? entries : [...entries, ...available.filter(item => !entries.includes(item))];
}

// Match Tailwind's sm breakpoint, where the bottom bar becomes a left rail.
const desktop = window.matchMedia('(min-width: 40rem)');
function subscribe(onChange: () => void) {
  desktop.addEventListener('change', onChange);
  return () => desktop.removeEventListener('change', onChange);
}

export function useNavigationSurface(): NavigationSurface {
  return useSyncExternalStore(subscribe, () => desktop.matches) ? 'desktop' : 'mobile';
}

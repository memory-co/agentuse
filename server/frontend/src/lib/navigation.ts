import { createContext, useContext, useMemo, useSyncExternalStore } from 'react';
import { Box, PanelsTopLeft, Cpu, createLucideIcon, ListChecks, MonitorSmartphone, Orbit } from 'lucide-react';
import { moduleMenus, type Route } from '@/lib/workspace';
import type { Workspace } from '@/services/workspaces';
import { navigationItemIcon } from '@/lib/item-icons';

export const AgentIcon = createLucideIcon('Agent', [
  ['circle', { cx: '12', cy: '12', r: '9', key: 'outline' }],
  ['path', { d: 'M9 9.5v5m6-5v5', key: 'eyes' }],
]);

export const destinations = [
  { id: 'explore', icon: Orbit, label: 'nav.explore' },
  { id: 'items', icon: ListChecks, label: 'nav.rail.items' },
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
    const icon = entry.id === 'items' ? workspace?.item_icon
      : workspace?.navigation?.find(alias => alias.id === entry.id)?.icon;
    return icon ? { ...entry, icon: navigationItemIcon(icon) } : entry;
  }), [workspace]);
}

// Category links follow their parent in the user's menu order. Only roots are pinned.
export function useMenuLinks(entries: NavigationEntry[]) {
  const workspace = useContext(NavigationContext);
  return entries.flatMap(entry => {
    const children = workspace?.routes?.filter(r => r.category && r.path && moduleMenus[r.module] === entry.id) ?? [];
    return [undefined, ...children].map((route: Route | undefined) => ({
      ...entry, key: entry.id + '/' + (route?.category ?? ''), route,
      icon: route?.icon ? navigationItemIcon(route.icon) : entry.icon,
    }));
  });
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

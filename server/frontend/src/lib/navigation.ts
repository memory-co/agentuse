import { useSyncExternalStore } from 'react';
import { Box, Cpu, createLucideIcon, ListChecks, MonitorSmartphone, Orbit } from 'lucide-react';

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
] as const;

export type NavigationEntry = typeof destinations[number];
export type NavigationSurface = 'mobile' | 'desktop';

export function orderedNavigation(surface: NavigationSurface, items?: string[]) {
  const order = items ?? (surface === 'mobile' ? ['explore', 'agents'] : destinations.map(item => item.id));
  const entries = order.flatMap(id => destinations.find(item => item.id === id) ?? []);
  return surface === 'mobile' ? entries : [...entries, ...destinations.filter(item => !entries.includes(item))];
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

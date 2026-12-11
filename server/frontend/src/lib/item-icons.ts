import { Bug, CircleHelp, ClipboardList, Flag, Lightbulb, ListChecks, ListTodo, Target, type LucideIcon } from 'lucide-react';
import type { components } from '@/api/schema';

export type ItemIconName = components['schemas']['Workspace']['item_icon'];

export const defaultItemIcon: ItemIconName = 'list-checks';

export const itemIcons = {
  'list-checks': { icon: ListChecks, label: 'workspace.itemIcons.checklist' },
  'circle-help': { icon: CircleHelp, label: 'workspace.itemIcons.question' },
  'list-todo': { icon: ListTodo, label: 'workspace.itemIcons.tasks' },
  'clipboard-list': { icon: ClipboardList, label: 'workspace.itemIcons.requirements' },
  bug: { icon: Bug, label: 'workspace.itemIcons.bug' },
  lightbulb: { icon: Lightbulb, label: 'workspace.itemIcons.idea' },
  target: { icon: Target, label: 'workspace.itemIcons.target' },
  flag: { icon: Flag, label: 'workspace.itemIcons.flag' },
} as const satisfies Record<ItemIconName, { icon: LucideIcon; label: string }>;

export function itemIconName(value?: ItemIconName): ItemIconName {
  return value && Object.prototype.hasOwnProperty.call(itemIcons, value) ? value : defaultItemIcon;
}

import { forwardRef } from 'react';
import { ListChecks, type LucideIcon, type LucideProps } from 'lucide-react';
import catalog from '../../../../internal/workspace/item_icons.txt?raw';
import sprite from './item-icons.svg?url';
import { cn } from '@/lib/utils';

export const defaultItemIcon = 'list-checks';
export const itemIconNames = catalog.trim().split('\n');
const iconNames = new Set(itemIconNames);

export function itemIconName(value?: string): string {
  return value && iconNames.has(value) ? value : defaultItemIcon;
}

export const ItemIcon = forwardRef<SVGSVGElement, LucideProps & { name: string }>(
  ({ name, size = 24, strokeWidth = 2, absoluteStrokeWidth, className, ...props }, ref) => {
    const icon = itemIconName(name);
    if (icon === defaultItemIcon) {
      return <ListChecks ref={ref} aria-hidden="true" size={size} strokeWidth={strokeWidth}
        absoluteStrokeWidth={absoluteStrokeWidth} className={className} {...props} />;
    }
    return <svg ref={ref} aria-hidden="true" viewBox="0 0 24 24" width={size} height={size} fill="none"
      stroke="currentColor" strokeWidth={absoluteStrokeWidth ? Number(strokeWidth) * 24 / Number(size) : strokeWidth}
      strokeLinecap="round" strokeLinejoin="round" className={cn('lucide', `lucide-${icon}`, className)} {...props}>
      <use href={`${sprite}#${icon}`} />
    </svg>;
  },
);
ItemIcon.displayName = 'ItemIcon';

export function navigationItemIcon(name: string): LucideIcon {
  if (name === defaultItemIcon) return ListChecks;
  const NavigationItemIcon = forwardRef<SVGSVGElement, LucideProps>((props, ref) => <ItemIcon ref={ref} name={name} {...props} />);
  NavigationItemIcon.displayName = 'NavigationItemIcon';
  return NavigationItemIcon;
}

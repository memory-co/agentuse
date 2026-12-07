import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useT } from '@/lib/i18n';
import type { Agent } from '@/lib/types';

type Visibility = Agent['visibility'];

export function VisibilitySelect({ value, onChange, disabled }: { value: Visibility; onChange: (value: Visibility) => void; disabled?: boolean }) {
  const t = useT();
  const items = [
    { value: 'private' as const, label: t('agents.visibility.private') },
    { value: 'workspace' as const, label: t('agents.visibility.workspace') },
  ];
  return <Select value={value} items={items} onValueChange={next => { if (next) onChange(next); }} disabled={disabled}>
    <SelectTrigger aria-label={t('agents.visibility')} className="w-full sm:w-auto"><SelectValue /></SelectTrigger>
    <SelectContent alignItemWithTrigger={false}>
      {items.map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
    </SelectContent>
  </Select>;
}

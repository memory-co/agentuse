import { useState, type ReactNode, type Ref } from 'react';
import { Filter, Plus, X } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useT } from '@/lib/i18n';
import type { FilterCondition, ViewFilters } from '@/services/views';

export type FilterField = {
  value: FilterCondition['field'];
  label: string;
  choices: ReadonlyMap<string, string>;
};

const chipClass = 'h-auto min-h-5 max-w-full border-transparent bg-muted font-normal whitespace-normal text-muted-foreground [overflow-wrap:anywhere]';

export function FilterChips({ filters, fields, showEmpty = false }: {
  filters: ViewFilters;
  fields: [FilterField, ...FilterField[]];
  showEmpty?: boolean;
}) {
  const t = useT();
  if (!filters.length) return showEmpty ? <span>{t('view.noFilters')}</span> : null;

  return filters.map((group, groupIndex) => <div key={groupIndex} className="flex min-w-0 max-w-full items-center gap-1">
    {groupIndex > 0 && <span className="shrink-0 px-0.5">{t('view.filterOr')}</span>}
    <div className={group.length > 1 ? 'flex min-w-0 flex-wrap items-center gap-1 rounded-lg border px-1 py-0.5' : 'flex min-w-0'}>
      {group.map(({ field, value }, conditionIndex) => {
        const definition = fields.find(item => item.value === field);
        const label = definition?.choices.get(value) ?? value;
        return <div key={conditionIndex} className="flex min-w-0 max-w-full items-center gap-1">
          {conditionIndex > 0 && <span className="shrink-0">{t('view.filterAnd')}</span>}
          <Badge variant="outline" className={chipClass}>{t('view.filterCondition', { label: definition?.label ?? field, value: label })}</Badge>
        </div>;
      })}
    </div>
  </div>);
}

function FilterSelect<Value extends string>({ label, value, placeholder, options, onChange }: {
  label: string;
  value: Value | null;
  placeholder?: string;
  options: ReadonlyArray<{ label: string; value: Value }>;
  onChange: (value: Value) => void;
}) {
  return <Select value={value} items={options} onValueChange={next => { if (next !== null) onChange(next); }}>
    <SelectTrigger size="sm" aria-label={label} className="w-full min-w-0 bg-background">
      <SelectValue placeholder={placeholder} className="truncate" />
    </SelectTrigger>
    <SelectContent alignItemWithTrigger={false}>
      {options.map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
    </SelectContent>
  </Select>;
}

export function ViewFilterBar({ filters, fields, onChange, results, leading, triggerRef, children }: {
  filters: ViewFilters;
  fields: [FilterField, ...FilterField[]];
  onChange: (filters: ViewFilters) => void;
  results: ReactNode;
  leading?: ReactNode;
  triggerRef?: Ref<HTMLButtonElement>;
  children?: ReactNode;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<FilterCondition[][]>(filters);
  const emptyCondition = { field: fields[0].value, value: '' };
  const count = filters.reduce((total, group) => total + group.length, 0);
  const complete = draft.every(group => group.every(condition => condition.value !== ''));

  function updateCondition(groupIndex: number, conditionIndex: number, condition: FilterCondition) {
    setDraft(groups => groups.map((group, index) => index === groupIndex
      ? group.map((item, position) => position === conditionIndex ? condition : item)
      : group));
  }

  function removeCondition(groupIndex: number, conditionIndex: number) {
    setDraft(groups => groups.map((group, index) => index === groupIndex
      ? group.filter((_, position) => position !== conditionIndex) : group).filter(group => group.length));
  }

  return <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
    <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
      {leading}
      {results}
      <div className="flex min-w-0 flex-wrap items-center gap-1.5" role="group" aria-label={t('view.activeFilters')}>
        <FilterChips filters={filters} fields={fields} />
        {count > 0 && <Button type="button" size="xs" variant="ghost" className="text-muted-foreground"
          onClick={() => onChange([])}>{t('view.clearFilters')}</Button>}
      </div>
    </div>
    <div className="flex flex-wrap items-center gap-1.5">
      <Popover open={open} onOpenChange={next => {
        if (next) setDraft(filters);
        setOpen(next);
      }}>
        <PopoverTrigger render={<Button ref={triggerRef} size="sm" variant="outline" />}>
          <Filter />{t('v4.filters')}
          {count > 0 && <span className="rounded-full bg-muted px-1.5 text-xs tabular-nums">{count}</span>}
        </PopoverTrigger>
        <PopoverContent align="end" className="max-h-(--available-height) w-[min(29rem,calc(100vw-1.5rem))] gap-0 overflow-y-auto p-0">
          <PopoverTitle className="border-b px-4 py-3 text-sm font-semibold">{t('v4.filters')}</PopoverTitle>
          <form onSubmit={event => {
            event.preventDefault();
            if (!complete) return;
            // The picker only offers fields for the current view kind.
            onChange(draft as ViewFilters);
            setOpen(false);
          }}>
            <div className="grid gap-2 px-4 py-3">
              {draft.map((group, groupIndex) => <div key={groupIndex} className="grid min-w-0 gap-2">
                {groupIndex > 0 && <div className="flex items-center gap-2 px-1 text-xs font-medium text-muted-foreground">
                  <span className="h-px flex-1 bg-border" />{t('view.filterOr')}<span className="h-px flex-1 bg-border" />
                </div>}
                <div role="group" aria-label={t('view.filterGroup', { number: groupIndex + 1 })}
                  className="grid min-w-0 gap-1.5 rounded-lg border bg-muted/30 p-2">
                  {group.map(({ field, value }, conditionIndex) => {
                    const choices = fields.find(item => item.value === field)?.choices;
                    const available = Array.from(choices ?? [], ([value, label]) => ({ value, label }));
                    const options = value && !available.some(item => item.value === value)
                      ? [...available, { value, label: value }] : available;
                    return <div key={conditionIndex} className="grid min-w-0 gap-1">
                      {conditionIndex > 0 && <span className="px-1 text-xs text-muted-foreground">{t('view.filterAnd')}</span>}
                      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)_auto] items-center gap-1.5">
                        <FilterSelect label={t('view.filterField')} options={fields} value={field}
                          onChange={next => { if (next !== field) updateCondition(groupIndex, conditionIndex, { field: next, value: '' }); }} />
                        <FilterSelect label={t('view.filterValue')} placeholder={t('view.chooseFilterValue')} options={options} value={value || null}
                          onChange={next => updateCondition(groupIndex, conditionIndex, { field, value: next })} />
                        <Button type="button" size="icon-sm" variant="ghost" className="text-muted-foreground"
                          aria-label={t('view.removeFilterCondition')} onClick={() => removeCondition(groupIndex, conditionIndex)}><X /></Button>
                      </div>
                    </div>;
                  })}
                  <Button type="button" size="sm" variant="ghost" className="justify-self-start text-muted-foreground"
                    onClick={() => setDraft(groups => groups.map((items, index) => index === groupIndex ? [...items, emptyCondition] : items))}>
                    <Plus />{t('view.addFilterCondition')}
                  </Button>
                </div>
              </div>)}
              <Button type="button" size="sm" variant="ghost" className="justify-self-start text-muted-foreground"
                onClick={() => setDraft(groups => [...groups, [emptyCondition]])}>
                <Plus />{t(draft.length ? 'view.addFilterOrGroup' : 'view.addFilterCondition')}
              </Button>
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
              <Button type="button" size="sm" variant="ghost" className="mr-auto text-muted-foreground" disabled={!draft.length}
                onClick={() => setDraft([])}>{t('view.clearFilters')}</Button>
              <Button type="button" size="sm" variant="outline" onClick={() => setOpen(false)}>{t('common.cancel')}</Button>
              <Button type="submit" size="sm" disabled={!complete}>{t('view.applyFilters')}</Button>
            </div>
          </form>
        </PopoverContent>
      </Popover>
      {children}
    </div>
  </div>;
}

import { useState, type ReactNode, type Ref } from 'react';
import { Filter, Plus, X } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useT } from '@/lib/i18n';
import type { IssueFilterCondition, IssueViewFilters } from '@/services/views';

const fieldLabels = {
  created_by: 'item.creator',
  follower: 'item.followers',
  conversation_member: 'issue.filterConversationMember',
  status: 'issue.status',
  execution: 'issue.execution',
  tag: 'item.tag',
} as const;
const statusOptions = [
  { value: 'open', label: 'issue.open' },
  { value: 'closed', label: 'issue.closed' },
] as const;
const executionOptions = [{ value: 'waiting', label: 'v4.waiting' }] as const;
const emptyCondition: IssueFilterCondition = { field: 'created_by', value: '' };
const chipClass = 'h-auto min-h-5 max-w-full border-transparent bg-muted font-normal whitespace-normal text-muted-foreground [overflow-wrap:anywhere]';

export function IssueFilterChips({ filters, personNames, tagNames, showEmpty = false }: {
  filters: IssueViewFilters;
  personNames: ReadonlyMap<string, string>;
  tagNames: ReadonlyMap<string, string>;
  showEmpty?: boolean;
}) {
  const t = useT();
  if (!filters.length) return showEmpty ? <span>{t('issue.noFilters')}</span> : null;

  return filters.map((group, groupIndex) => <div key={groupIndex} className="flex min-w-0 max-w-full items-center gap-1">
    {groupIndex > 0 && <span className="shrink-0 px-0.5">{t('issue.filterOr')}</span>}
    <div className={group.length > 1 ? 'flex min-w-0 flex-wrap items-center gap-1 rounded-lg border px-1 py-0.5' : 'flex min-w-0'}>
      {group.map(({ field, value }, conditionIndex) => {
        const option = field === 'status' ? statusOptions.find(item => item.value === value)
          : field === 'execution' ? executionOptions.find(item => item.value === value) : undefined;
        const names = field === 'tag' ? tagNames : personNames;
        const label = option ? t(option.label) : names.get(value) ?? value;
        return <div key={conditionIndex} className="flex min-w-0 max-w-full items-center gap-1">
          {conditionIndex > 0 && <span className="shrink-0">{t('issue.filterAnd')}</span>}
          <Badge variant="outline" className={chipClass}>{t('issue.filterCondition', { label: t(fieldLabels[field]), value: label })}</Badge>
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

export function IssueFilterBar({ filters, personNames, tagNames, onChange, results, leading, triggerRef, children }: {
  filters: IssueViewFilters;
  personNames: ReadonlyMap<string, string>;
  tagNames: ReadonlyMap<string, string>;
  onChange: (filters: IssueViewFilters) => void;
  results: ReactNode;
  leading?: ReactNode;
  triggerRef?: Ref<HTMLButtonElement>;
  children: ReactNode;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(filters);
  const fields = (Object.keys(fieldLabels) as IssueFilterCondition['field'][]).map(value => ({ value, label: t(fieldLabels[value]) }));
  const people = Array.from(personNames, ([value, label]) => ({ value, label }));
  const choices = {
    tag: Array.from(tagNames, ([value, label]) => ({ value, label })),
    created_by: people,
    follower: people,
    conversation_member: people,
    status: statusOptions.map(({ value, label }) => ({ value, label: t(label) })),
    execution: executionOptions.map(({ value, label }) => ({ value, label: t(label) })),
  };
  const count = filters.reduce((total, group) => total + group.length, 0);
  const complete = draft.every(group => group.every(condition => condition.value !== ''));

  function updateCondition(groupIndex: number, conditionIndex: number, condition: IssueFilterCondition) {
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
      <div className="flex min-w-0 flex-wrap items-center gap-1.5" role="group" aria-label={t('issue.activeFilters')}>
        <IssueFilterChips filters={filters} personNames={personNames} tagNames={tagNames} />
        {count > 0 && <Button type="button" size="xs" variant="ghost" className="text-muted-foreground"
          onClick={() => onChange([])}>{t('issue.clearFilters')}</Button>}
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
            onChange(draft);
            setOpen(false);
          }}>
            <div className="grid gap-2 px-4 py-3">
              {draft.map((group, groupIndex) => <div key={groupIndex} className="grid min-w-0 gap-2">
                {groupIndex > 0 && <div className="flex items-center gap-2 px-1 text-xs font-medium text-muted-foreground">
                  <span className="h-px flex-1 bg-border" />{t('issue.filterOr')}<span className="h-px flex-1 bg-border" />
                </div>}
                <div role="group" aria-label={t('issue.filterGroup', { number: groupIndex + 1 })}
                  className="grid min-w-0 gap-1.5 rounded-lg border bg-muted/30 p-2">
                  {group.map(({ field, value }, conditionIndex) => {
                    const available = choices[field];
                    const options = value && !available.some(item => item.value === value)
                      ? [...available, { value, label: value }] : available;
                    return <div key={conditionIndex} className="grid min-w-0 gap-1">
                      {conditionIndex > 0 && <span className="px-1 text-xs text-muted-foreground">{t('issue.filterAnd')}</span>}
                      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,1.25fr)_auto] items-center gap-1.5">
                        <FilterSelect label={t('issue.filterField')} options={fields} value={field}
                          onChange={next => { if (next !== field) updateCondition(groupIndex, conditionIndex, { field: next, value: '' }); }} />
                        <FilterSelect label={t('issue.filterValue')} placeholder={t('issue.chooseFilterValue')} options={options} value={value || null}
                          onChange={next => updateCondition(groupIndex, conditionIndex, { field, value: next })} />
                        <Button type="button" size="icon-sm" variant="ghost" className="text-muted-foreground"
                          aria-label={t('issue.removeFilterCondition')} onClick={() => removeCondition(groupIndex, conditionIndex)}><X /></Button>
                      </div>
                    </div>;
                  })}
                  <Button type="button" size="sm" variant="ghost" className="justify-self-start text-muted-foreground"
                    onClick={() => setDraft(groups => groups.map((items, index) => index === groupIndex ? [...items, emptyCondition] : items))}>
                    <Plus />{t('issue.addFilterCondition')}
                  </Button>
                </div>
              </div>)}
              <Button type="button" size="sm" variant="ghost" className="justify-self-start text-muted-foreground"
                onClick={() => setDraft(groups => [...groups, [emptyCondition]])}>
                <Plus />{t(draft.length ? 'issue.addFilterOrGroup' : 'issue.addFilterCondition')}
              </Button>
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
              <Button type="button" size="sm" variant="ghost" className="mr-auto text-muted-foreground" disabled={!draft.length}
                onClick={() => setDraft([])}>{t('issue.clearFilters')}</Button>
              <Button type="button" size="sm" variant="outline" onClick={() => setOpen(false)}>{t('common.cancel')}</Button>
              <Button type="submit" size="sm" disabled={!complete}>{t('issue.applyFilters')}</Button>
            </div>
          </form>
        </PopoverContent>
      </Popover>
      {children}
    </div>
  </div>;
}

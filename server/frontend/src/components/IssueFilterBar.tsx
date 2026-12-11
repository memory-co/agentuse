import { useState, type ReactNode } from 'react';
import { Filter } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useT } from '@/lib/i18n';
import type { IssueViewFilters } from '@/services/views';

const personFields = [
  { key: 'created_by', label: 'item.creator' },
  { key: 'follower', label: 'item.followers' },
  { key: 'conversation_member', label: 'issue.filterConversationMember' },
] as const;
const emptyFilters: IssueViewFilters = { status: 'all' };
const statusLabels = { all: 'v4.all', open: 'issue.open', closed: 'issue.closed' } as const;
const chipClass = 'h-auto min-h-5 max-w-full border-transparent bg-muted font-normal whitespace-normal text-muted-foreground [overflow-wrap:anywhere]';

export function IssueFilterChips({ filters, personNames, showEmpty = false }: {
  filters: IssueViewFilters;
  personNames: ReadonlyMap<string, string>;
  showEmpty?: boolean;
}) {
  const t = useT();
  const people = personFields.flatMap(field => {
    const value = filters[field.key];
    return value ? [{ ...field, value }] : [];
  });
  const condition = (label: string, value: string) => t('issue.filterCondition', { label, value });
  if (people.length === 0 && filters.status === 'all' && !filters.execution) return showEmpty ? <span>{t('issue.noFilters')}</span> : null;
  return <>
    {people.length > 0 && <div className={people.length > 1 ? 'flex min-w-0 flex-wrap items-center gap-1 rounded-lg border px-1 py-0.5' : 'contents'}>
      {people.length > 1 && <span className="px-1 text-[0.7rem]">{t(filters.match_any_person ? 'issue.filterAnyPeople' : 'issue.filterAllPeople')}</span>}
      {people.map(({ key, label, value }) =>
        <Badge key={key} variant="outline" className={chipClass}>{condition(t(label), personNames.get(value) ?? value)}</Badge>)}
    </div>}
    {filters.status !== 'all' && <Badge variant="outline" className={chipClass}>{condition(t('issue.status'), t(statusLabels[filters.status]))}</Badge>}
    {filters.execution && <Badge variant="outline" className={chipClass}>{condition(t('issue.execution'), t('v4.waiting'))}</Badge>}
  </>;
}

function FilterField<Value extends string>({ label, value, options, onChange }: {
  label: string;
  value: Value;
  options: ReadonlyArray<{ label: string; value: Value }>;
  onChange: (value: Value) => void;
}) {
  return <div className="grid min-w-0 grid-cols-[minmax(5rem,1fr)_minmax(0,1.6fr)] items-center gap-x-3 rounded-lg border px-2.5 py-1.5">
    <span className="min-w-0 text-sm font-medium">{label}</span>
    <Select value={value} items={options} onValueChange={next => { if (next !== null) onChange(next); }}>
      <SelectTrigger aria-label={label} className="w-full min-w-0"><SelectValue className="truncate" /></SelectTrigger>
      <SelectContent alignItemWithTrigger={false}>
        {options.map(item => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
      </SelectContent>
    </Select>
  </div>;
}

export function IssueFilterBar({ filters, personNames, onChange, results, children }: {
  filters: IssueViewFilters;
  personNames: ReadonlyMap<string, string>;
  onChange: (filters: IssueViewFilters) => void;
  results: ReactNode;
  children: ReactNode;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(filters);
  const personOptions = [{ value: '', label: t('v4.all') },
    ...Array.from(personNames, ([value, label]) => ({ value, label }))];
  const statusOptions = (['all', 'open', 'closed'] as const).map(value => ({ value, label: t(statusLabels[value]) }));
  const executions = [
    { value: 'all', label: t('v4.all') },
    { value: 'waiting', label: t('v4.waiting') },
  ] as const;
  const matchOptions = [
    { value: 'all', label: t('issue.filterAllPeople') },
    { value: 'any', label: t('issue.filterAnyPeople') },
  ] as const;
  const conditionCount = personFields.filter(({ key }) => filters[key]).length + Number(filters.status !== 'all') + Number(!!filters.execution);
  const multipleDraftPeople = personFields.filter(({ key }) => draft[key]).length > 1;

  return <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
    <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
      {results}
      <div className="flex min-w-0 flex-wrap items-center gap-1.5" role="group" aria-label={t('issue.activeFilters')}>
        <IssueFilterChips filters={filters} personNames={personNames} />
        {conditionCount > 0 && <Button type="button" size="xs" variant="ghost" className="text-muted-foreground"
          onClick={() => onChange(emptyFilters)}>{t('issue.clearFilters')}</Button>}
      </div>
    </div>
    <div className="flex flex-wrap items-center gap-1.5">
      <Popover open={open} onOpenChange={next => {
        if (next) setDraft(filters);
        setOpen(next);
      }}>
        <PopoverTrigger render={<Button size="sm" variant="outline" />}>
          <Filter />{t('v4.filters')}
          {conditionCount > 0 && <span className="rounded-full bg-muted px-1.5 text-xs tabular-nums">{conditionCount}</span>}
        </PopoverTrigger>
        <PopoverContent align="end" className="max-h-(--available-height) w-[min(25rem,calc(100vw-1.5rem))] gap-0 overflow-y-auto p-0">
          <PopoverTitle className="border-b px-4 py-3 text-sm font-semibold">{t('v4.filters')}</PopoverTitle>
          <form onSubmit={event => { event.preventDefault(); onChange(draft); setOpen(false); }}>
            <div className="grid gap-2 p-4">
              {personFields.map(({ key, label }) => {
                const current = draft[key];
                const options = current && !personNames.has(current)
                  ? [...personOptions, { value: current, label: current }]
                  : personOptions;
                return <FilterField key={key} label={t(label)} value={current ?? ''}
                  options={options} onChange={value => setDraft({ ...draft, [key]: value || undefined })} />;
              })}
              {multipleDraftPeople && <FilterField label={t('issue.filterPeopleMatch')} value={draft.match_any_person ? 'any' : 'all'}
                options={matchOptions} onChange={value => setDraft({ ...draft, match_any_person: value === 'any' || undefined })} />}
              <FilterField label={t('issue.status')} value={draft.status} options={statusOptions}
                onChange={status => setDraft({ ...draft, status })} />
              <FilterField label={t('issue.execution')} value={draft.execution ?? 'all'} options={executions}
                onChange={value => setDraft({ ...draft, execution: value === 'waiting' ? value : undefined })} />
            </div>
            <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
              <Button type="button" size="sm" variant="ghost" className="mr-auto text-muted-foreground" onClick={() => setDraft(emptyFilters)}>
                {t('issue.clearFilters')}
              </Button>
              <Button type="button" size="sm" variant="outline" onClick={() => setOpen(false)}>{t('common.cancel')}</Button>
              <Button type="submit" size="sm">{t('issue.applyFilters')}</Button>
            </div>
          </form>
        </PopoverContent>
      </Popover>
      {children}
    </div>
  </div>;
}

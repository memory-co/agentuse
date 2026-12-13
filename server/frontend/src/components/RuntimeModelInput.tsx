import { useState } from 'react';
import { Autocomplete } from '@base-ui/react/autocomplete';
import { Check, ChevronDown } from 'lucide-react';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import { useRuntimeModels } from '@/services/devices';

export function RuntimeModelInput({ label, userID, deviceID, harness, value, onChange }: {
  label: string; userID: string; deviceID: string; harness: string; value: string; onChange: (value: string) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [filtering, setFiltering] = useState(false);
  const query = useRuntimeModels(userID, deviceID, harness, open);
  const placeholder = t('agents.optionalModel');
  if (!deviceID || !harness) {
    return <Input aria-label={label} placeholder={placeholder} disabled />;
  }
  // Reopening an existing value should show every alternative, including when
  // the saved ID is a custom alias that won't match any of the suggestions.
  const models = query.data?.models ?? [];
  const search = filtering ? value.trim().toLowerCase() : '';
  const items = search ? models.filter(m => m.id.toLowerCase().includes(search) || m.name.toLowerCase().includes(search)) : models;
  return <Autocomplete.Root items={items} mode="none" itemToStringValue={model => model.id}
    openOnInputClick open={open} onOpenChange={next => {
      setOpen(next);
      if (!next) setFiltering(false);
    }} value={value} onValueChange={(next, details) => {
      setFiltering(details.reason === 'input-change');
      onChange(next);
    }}>
    <Autocomplete.InputGroup className="relative min-w-0">
      <Autocomplete.Input render={<Input className="pr-8" />} aria-label={label} placeholder={placeholder} autoComplete="off" />
      <Autocomplete.Trigger aria-label={t('agents.modelList')} className="absolute inset-y-0 right-0 flex w-8 items-center justify-center rounded-r-lg text-muted-foreground hover:text-foreground">
        <ChevronDown className="size-4" />
      </Autocomplete.Trigger>
    </Autocomplete.InputGroup>
    <Autocomplete.Portal>
      <Autocomplete.Positioner align="start" sideOffset={4} className="z-50">
        <Autocomplete.Popup className="w-(--anchor-width) max-w-(--available-width) overflow-hidden rounded-lg bg-popover text-popover-foreground shadow-(--floating-shadow) ring-1 ring-foreground/10">
          <Autocomplete.Empty className="px-3 py-2 text-sm text-muted-foreground empty:hidden">
            {query.isFetching ? t('common.loading') : query.isError ? t('agents.modelsUnavailable') : t('agents.modelsEmpty')}
          </Autocomplete.Empty>
          <Autocomplete.List className="max-h-[min(18rem,var(--available-height))] overflow-y-auto overscroll-contain p-1 empty:hidden">
            {model => <Autocomplete.Item key={model.id} value={model} title={model.description || model.id}
              className="flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 outline-none select-none data-highlighted:bg-muted">
              <span className="min-w-0 flex-1">
                <span className="block truncate">{model.name}</span>
                {model.name !== model.id && <span className="block truncate text-xs text-muted-foreground">{model.id}</span>}
              </span>
              {model.id === query.data?.default_model && <span className="text-xs text-muted-foreground">{t('agents.modelDefault')}</span>}
              {model.id === value && <Check className="size-4 shrink-0" />}
            </Autocomplete.Item>}
          </Autocomplete.List>
        </Autocomplete.Popup>
      </Autocomplete.Positioner>
    </Autocomplete.Portal>
  </Autocomplete.Root>;
}

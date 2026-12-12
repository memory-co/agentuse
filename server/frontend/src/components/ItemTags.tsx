import { useState } from 'react';
import { Plus, Tag, X } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Command, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';
import { useChangeItemTag, useItemTags, type ItemTag } from '@/services/issues';

const chipClass = 'h-auto min-h-5 max-w-full gap-1 whitespace-normal text-left font-normal [overflow-wrap:anywhere]';
const nameKey = (name: string) => name.normalize('NFC').toLowerCase();

export function ItemTagChips({ tags }: { tags: ItemTag[] }) {
  if (!tags.length) return null;
  return <span className="inline-flex min-w-0 flex-wrap gap-1">
    {tags.map(tag => <Badge key={tag.id} variant="secondary" className={chipClass}>{tag.name}</Badge>)}
  </span>;
}

export function ItemTags({ itemID, tags, canManage }: { itemID: number; tags: ItemTag[]; canManage: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const catalog = useItemTags(canManage && open);
  const change = useChangeItemTag(itemID);
  const assigned = new Set(tags.map(tag => tag.id));
  const name = search.trim().normalize('NFC');
  const query = nameKey(name);
  const choices = (catalog.data ?? []).filter(tag => !assigned.has(tag.id) && nameKey(tag.name).includes(query));
  const canCreate = !!query && Array.from(name).length <= 64 && catalog.isSuccess &&
    !catalog.data.some(tag => nameKey(tag.name) === query);

  function add(name: string) {
    change.mutate({ name }, { onSuccess: () => setSearch('') });
  }

  return <section className="mt-5 grid min-w-0 gap-2 border-t pt-4" aria-label={t('item.tags')}>
    <h3 className="flex items-center gap-2 text-sm font-semibold"><Tag className="size-4 text-muted-foreground" />{t('item.tags')}</h3>
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      {tags.map(tag => <Badge key={tag.id} variant="secondary" className={chipClass}>
        <span>{tag.name}</span>
        {canManage && <button type="button" className="grid size-5 shrink-0 place-items-center rounded hover:bg-background focus-visible:outline-ring"
          aria-label={t('item.removeTag', { name: tag.name })} disabled={change.isPending}
          onClick={() => change.mutate({ tagID: tag.id })}><X className="size-3" /></button>}
      </Badge>)}
      {!tags.length && !canManage && <span className="text-xs text-muted-foreground">{t('item.noTags')}</span>}
      {canManage && <Popover open={open} onOpenChange={next => {
        setOpen(next);
        if (next) {
          setSearch('');
          change.reset();
        }
      }}>
        <PopoverTrigger render={<Button type="button" size="xs" variant="outline" disabled={change.isPending && !open} />}>
          <Plus />{t('item.addTag')}
        </PopoverTrigger>
        <PopoverContent align="start" aria-label={t('item.addTag')} className="w-[min(16rem,calc(100vw-2rem))] gap-0 p-0">
          <PopoverTitle className="sr-only">{t('item.addTag')}</PopoverTitle>
          <Command shouldFilter={false} aria-label={t('item.tags')}>
            <CommandInput value={search} onValueChange={setSearch} placeholder={t('item.searchTags')} maxLength={128} />
            <CommandList>
              {choices.map(tag => <CommandItem key={tag.id} value={tag.id} disabled={change.isPending} onSelect={() => add(tag.name)}
                className="whitespace-normal [overflow-wrap:anywhere]">{tag.name}</CommandItem>)}
              {canCreate && <CommandItem value="create" disabled={change.isPending} onSelect={() => add(name)}
                className="whitespace-normal [overflow-wrap:anywhere]"><Plus />{t('item.createTag', { name })}</CommandItem>}
              {catalog.isPending ? <Loading /> : !choices.length && !canCreate && !catalog.isError && <div className="px-2 py-1.5 text-xs text-muted-foreground">
                {t('item.noTagChoices')}
              </div>}
              {catalog.isError && <ErrorState error={catalog.error} />}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>}
    </div>
    {change.isError && <ErrorState error={change.error} />}
  </section>;
}

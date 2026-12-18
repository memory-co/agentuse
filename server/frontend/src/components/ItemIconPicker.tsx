import { useRef, useState, type KeyboardEvent } from 'react';
import { ChevronDown, Search, type LucideIcon } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';
import { ItemIcon, itemIconNames } from '@/lib/item-icons';

const common = [
  'list-checks', 'circle-help', 'list-todo', 'clipboard-list', 'bug', 'lightbulb', 'target', 'flag',
  'star', 'heart', 'bookmark', 'pin', 'tag', 'hash', 'inbox', 'archive', 'bell', 'mail',
  'messages-square', 'book-open', 'file-text', 'folder', 'calendar', 'clock', 'search', 'link',
  'paperclip', 'image', 'layout-grid', 'columns-3', 'layers', 'package', 'box', 'globe',
  'cloud', 'download', 'upload', 'lock', 'key-round', 'settings', 'terminal', 'monitor',
  'rocket', 'zap', 'user-round', 'users', 'briefcase', 'wrench',
];

const categories = [
  { name: 'common', icons: common },
  { name: 'all', icons: itemIconNames },
  { name: 'directions', icons: itemIconNames.filter(name => /arrow|chevron|corner|^move|^navigation|^compass/.test(name)) },
  { name: 'status', icons: itemIconNames.filter(name => /check|help|alert|bell|info|ban|octagon|^badge/.test(name)) },
  { name: 'editing', icons: itemIconNames.filter(name => /file|pencil|edit|clipboard|folder|type|align|^text|format|scissors/.test(name)) },
  { name: 'data', icons: itemIconNames.filter(name => /chart|database|table|list|grid|activity|calculator|layers|analytics/.test(name)) },
] as const;

function moveIconFocus(event: KeyboardEvent<HTMLDivElement>) {
  const cell = event.target as HTMLElement;
  if (cell.tagName !== 'BUTTON') return;
  if (!['ArrowRight', 'ArrowLeft', 'ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
  const grid = event.currentTarget;
  const buttons = Array.from(grid.querySelectorAll('button'));
  const current = buttons.indexOf(cell as HTMLButtonElement);
  const columns = getComputedStyle(grid).gridTemplateColumns.split(' ').length;
  const offsets: Record<string, number> = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: columns, ArrowUp: -columns };
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1 : current + offsets[event.key];
  event.preventDefault();
  buttons[Math.max(0, Math.min(next, buttons.length - 1))]?.focus();
}

export function ItemIconPicker({ id, value, label, fallback: Fallback, disabled, onChange }: {
  id: string; value: string; label: string; fallback: LucideIcon; disabled: boolean; onChange: (value: string) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [category, setCategory] = useState<(typeof categories)[number]['name']>('common');
  const [search, setSearch] = useState('');
  const searchInput = useRef<HTMLInputElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const term = search.trim().toLowerCase().replace(/\s+/g, '-');
  const icons = term ? itemIconNames.filter(name => name.includes(term)) : categories.find(group => group.name === category)!.icons;
  const tabStop = icons.includes(value) ? value : icons[0];

  return <Popover open={open} onOpenChange={next => {
    if (next) {
      setCategory('common');
      setSearch('');
    }
    setOpen(next);
  }}>
    <PopoverTrigger render={<Button id={id} aria-label={label} title={label} type="button" variant="outline" className="w-full justify-between" disabled={disabled} />}>
      {value ? <ItemIcon name={value} className="size-5" /> : <Fallback className="size-5" />}
      <ChevronDown aria-hidden="true" className="size-4 text-muted-foreground" />
    </PopoverTrigger>
    <PopoverContent align="end" side="top" sideOffset={8} collisionPadding={12} initialFocus={searchInput}
      className="max-h-[min(26rem,var(--available-height))] w-[min(36rem,calc(100vw-1.5rem))] gap-2 p-3">
      <PopoverTitle className="sr-only">{label}</PopoverTitle>
      <div className="relative shrink-0">
        <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
        <Input ref={searchInput} type="search" value={search} autoComplete="off" spellCheck={false}
          aria-label={t('workspace.iconSearch')} placeholder={t('workspace.iconSearch')}
          onChange={event => setSearch(event.target.value)} className="pl-8"
          onKeyDown={event => {
            if (event.key === 'ArrowDown') {
              event.preventDefault();
              grid.current?.querySelector<HTMLButtonElement>('button[tabindex="0"]')?.focus();
            }
          }} />
      </div>
      <div role="group" aria-label={t('workspace.iconCategories')} className="flex shrink-0 flex-wrap gap-1 border-b pb-2">
        {categories.map(group => <Button key={group.name} type="button" size="sm"
          variant={(term ? 'all' : category) === group.name ? 'secondary' : 'ghost'}
          aria-pressed={(term ? 'all' : category) === group.name} onClick={() => {
            setSearch('');
            setCategory(group.name);
          }}>{t(`workspace.iconCategories.${group.name}`)}</Button>)}
      </div>
      <div key={term || category} className="min-h-0 overflow-y-auto overscroll-contain [scrollbar-width:thin]">
        {icons.length ? <div ref={grid} className="grid grid-cols-[repeat(auto-fill,minmax(2.4rem,1fr))] gap-1 p-1" onKeyDown={moveIconFocus}>
          {icons.map(name => <button key={name} type="button" title={name} aria-label={name} aria-pressed={name === value}
            tabIndex={name === tabStop ? 0 : -1}
            className="grid h-10 place-items-center rounded-md hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring aria-pressed:bg-accent aria-pressed:ring-1 aria-pressed:ring-inset aria-pressed:ring-primary/35"
            onClick={() => { onChange(name); setOpen(false); }}>
            <ItemIcon name={name} className="size-5" />
          </button>)}
        </div> : <p role="status" className="px-2 py-5 text-muted-foreground">{t('workspace.iconNoResults')}</p>}
      </div>
    </PopoverContent>
  </Popover>;
}

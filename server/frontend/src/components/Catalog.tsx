import { useEffect, useRef, useState, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { WorkspaceSidebar } from '@/components/MobilePageMenu';
import { Loading, LoadingScope } from '@/components/PaneLoading';
import { HelpLink } from '@/components/PageHelp';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { cn } from '@/lib/utils';
import { useT } from '@/lib/i18n';
import type { HelpSection } from '@/lib/workspace';

export type CatalogView<T> = {
  id: string;
  label: string;
  matches: (item: T) => boolean;
  actions?: (closeSidebar?: () => void) => ReactNode;
};

export function SplitContent({ list, detail, detailLabel, detailNavigation, helpSection, onClose }: {
  list: ReactNode; detail?: ReactNode; detailLabel?: string; detailNavigation?: ReactNode; helpSection?: HelpSection; onClose?: () => void;
}) {
  const t = useT();
  const close = useRef<HTMLButtonElement>(null);
  const open = detail !== undefined;
  useEffect(() => { if (open) close.current?.focus(); }, [open]);
  return <div className={cn('grid min-h-0 min-w-0 flex-1 overflow-hidden', open && 'lg:grid-cols-[minmax(15rem,20rem)_minmax(0,1fr)]')}>
    <div className={cn('relative min-h-0 min-w-0', open && 'hidden lg:block')}>
      <LoadingScope>
        <div className="h-full overflow-auto">{list}</div>
      </LoadingScope>
    </div>
    {open && <section aria-label={detailLabel} className="relative flex min-h-0 min-w-0 flex-col overflow-hidden lg:border-l">
      <LoadingScope>
        <header className="workspace-pane-header flex-nowrap justify-between">
          <div className="flex min-w-0 items-center gap-2">
            <h2 className={cn('truncate font-semibold', detailNavigation ? 'text-base leading-6' : 'text-sm')}>{detailLabel}</h2>
            {detailNavigation}
          </div>
          {helpSection && <HelpLink section={helpSection} className="lg:hidden" />}
          <Button ref={close} variant="ghost" size="icon-sm" onClick={onClose} aria-label={t('common.close')}><X /></Button>
        </header>
        {detail}
      </LoadingScope>
    </section>}
  </div>;
}

export function PageViews<T>({ current, onSelect, personal, shared, items, footer }: {
  current: string; onSelect: (id: string) => void; personal: CatalogView<T>[]; shared: CatalogView<T>[]; items?: T[];
  footer?: ReactNode;
}) {
  const t = useT();
  return <WorkspaceSidebar className="p-3 pt-4">{close => <>
    {([{ title: t('v4.personal'), views: personal }, { title: t('v4.shared'), views: shared }]).map(({ title, views }) => <section key={title} className="sm:mb-4">
      <h2 className="mb-1 px-2 text-xs font-medium text-muted-foreground">{title}</h2>
      {views.map(view => <div key={view.id} className="group/view-row relative">
        <Button type="button" variant={view.id === current ? 'secondary' : 'ghost'} size="sm" onClick={() => { onSelect(view.id); close?.(); }}
          aria-pressed={view.id === current} className={cn('w-full justify-between', view.actions && 'pr-9')}>
          <span className="truncate">{view.label}</span>{items && <span className="text-xs tabular-nums text-muted-foreground">{items.filter(view.matches).length}</span>}
        </Button>
        {view.actions?.(close)}
      </div>)}
    </section>)}
    {footer}
  </>}</WorkspaceSidebar>;
}

export function Catalog<T>({ entries, identify, name, columns, personal, shared, actions, title, helpSection, pending, empty, detail, badges, keepDetailOnUpdate = false }: {
  entries: T[]; identify: (item: T) => string; name: (item: T) => string;
  columns: { key: string; label: string; value: (item: T) => ReactNode; compact?: boolean }[];
  personal: CatalogView<T>[]; shared: CatalogView<T>[];
  actions?: ReactNode; title: string; helpSection: HelpSection; pending: boolean; empty?: ReactNode; detail: (item: T) => ReactNode;
  badges?: (item: T) => ReactNode;
  keepDetailOnUpdate?: boolean;
}) {
  const t = useT();
  const [view, setView] = useState('all');
  const [selected, setSelected] = useState<string>();
  const trigger = useRef<HTMLElement | null>(null);
  const filter = [...personal, ...shared].find(candidate => candidate.id === view);
  const rows = filter ? entries.filter(filter.matches) : entries;
  const active = (keepDetailOnUpdate ? entries : rows).find(item => identify(item) === selected);
  const visibleColumns = active ? columns.filter(column => column.compact) : columns;
  return <div className="flex min-h-0 min-w-0 flex-1 flex-col sm:flex-row">
    <PageViews current={view} onSelect={id => { setView(id); setSelected(undefined); }} personal={personal} shared={shared} items={pending ? undefined : entries} />
    <SplitContent helpSection={helpSection} detailLabel={active === undefined ? undefined : name(active)} detail={active === undefined ? undefined : <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">{detail(active)}</div>}
      onClose={() => { setSelected(undefined); requestAnimationFrame(() => trigger.current?.focus()); }}
      list={<>
        <header className="workspace-pane-header justify-between">
          <h1 className="text-sm font-semibold">{title}</h1>
          <div className="ml-auto flex flex-wrap items-center gap-2"><HelpLink section={helpSection} />{actions}</div>
        </header>
        {pending && <Loading variant={rows.length ? undefined : 'list'} />}
        {!pending && rows.length === 0 && <div className="p-4 text-sm text-muted-foreground">{empty ?? t('v4.empty')}</div>}
        {rows.length > 0 && <Table className="workspace-table">
            <TableHeader><TableRow><TableHead>{t('common.name')}</TableHead>
              {visibleColumns.map(column => <TableHead key={column.key} className={column.compact ? undefined : 'hidden md:table-cell'}>{column.label}</TableHead>)}
            </TableRow></TableHeader>
            <TableBody>{rows.map(item => {
              const id = identify(item);
              return <TableRow key={id} data-state={id === selected ? 'selected' : undefined} onClick={event => {
                trigger.current = event.currentTarget.querySelector('button'); setSelected(id);
              }} className="cursor-pointer">
                <TableCell className="whitespace-normal">
                  <button type="button" className="min-h-8 w-full break-words text-left font-medium focus-visible:outline-ring" aria-pressed={id === selected}
                    onClick={event => { event.stopPropagation(); trigger.current = event.currentTarget; setSelected(id); }}>{name(item)}{badges?.(item)}</button>
                </TableCell>
                {visibleColumns.map(column => <TableCell key={column.key} className={cn('whitespace-normal', !column.compact && 'hidden md:table-cell')}>{column.value(item)}</TableCell>)}
              </TableRow>;
            })}</TableBody>
          </Table>}
      </>} />
  </div>;
}

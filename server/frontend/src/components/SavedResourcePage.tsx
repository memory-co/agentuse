import type { ComponentProps, ReactNode } from 'react';
import type { UseQueryResult } from '@tanstack/react-query';
import { SavedViewPage, type ViewDetail } from '@/components/SavedViewPage';
import { ErrorState, Loading } from '@/components/Shared';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useT } from '@/lib/i18n';
import { navigate } from '@/lib/workspace';
import { cn } from '@/lib/utils';

type PageProps = Pick<ComponentProps<typeof SavedViewPage>, 'state' | 'userID' | 'fields' | 'actions'>;
type Column<T> = { key: string; label: string; compact?: boolean; wide?: boolean; value: (row: T) => ReactNode };

function columnVisibility<T>(column: Column<T>) {
  if (column.compact) return;
  return column.wide ? 'hidden min-[90rem]:table-cell' : 'hidden md:table-cell';
}

type DetailProps<T> = {
  canCategorize: (row: T) => boolean; detail: UseQueryResult<T>; selected: string; pane?: never;
  renderDetail: (row: T, close: () => void) => ReactNode;
} | { canCategorize?: never; detail?: never; selected?: string; renderDetail?: never; pane?: ViewDetail };

// The selected record can outlive its membership in the filtered list.
export function SavedResourcePage<T extends { id: string; category?: string }>({
  list, detail, selected, href, name, renderName, columns, renderDetail, canCategorize, pane, error, empty, ...page
}: PageProps & DetailProps<T> & {
  list: Pick<UseQueryResult<T[]>, 'data' | 'isSuccess' | 'isPending' | 'isError' | 'error'>;
  href: (id?: string) => string; name: (row: T) => string; columns: Column<T>[];
  renderName?: (row: T, name: string) => ReactNode;
  error?: Error | null; empty?: ReactNode;
}) {
  const t = useT();
  const rows = list.data ?? [];
  const close = () => navigate(href());
  const panel = selected && detail ? {
    resource: detail.data && { id: selected, category: detail.data.category, editable: canCategorize(detail.data) },
    detailLabel: detail.data ? name(detail.data) : selected,
    onClose: close,
    detail: detail.isPending ? <Loading variant="detail" /> : detail.isError ? <ErrorState error={detail.error} />
      : <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">{renderDetail(detail.data, close)}</div>,
  } : pane;
  const visible = panel ? columns.filter(column => column.compact) : columns;
  return <SavedViewPage {...page} {...panel}
    results={list.isSuccess && <span className="tabular-nums">{t('v4.results', { count: rows.length })}</span>}>
    {error && <ErrorState error={error} />}
    {list.isPending ? <Loading variant="list" /> : list.isError ? <ErrorState error={list.error} /> : !rows.length
      ? <div className="p-4 text-muted-foreground">{page.state.filters.length ? t('v4.empty') : empty ?? t('v4.empty')}</div>
      : <Table className="workspace-table">
        <TableHeader><TableRow><TableHead>{t('common.name')}</TableHead>
          {visible.map(column => <TableHead key={column.key} className={columnVisibility(column)}>{column.label}</TableHead>)}
        </TableRow></TableHeader>
        <TableBody>{rows.map(row => {
          const link = href(row.id);
          return <TableRow key={row.id} data-state={row.id === selected ? 'selected' : undefined} className="cursor-pointer"
            onClick={event => { if (!(event.target as HTMLElement).closest('a')) navigate(link); }}>
            <TableCell className="whitespace-normal">
              <a href={link} aria-current={row.id === selected ? 'page' : undefined} className="flex min-h-8 flex-col justify-center break-words focus-visible:outline-ring">
                {renderName ? renderName(row, name(row)) : name(row)}
              </a>
            </TableCell>
            {visible.map(column => <TableCell key={column.key} className={cn('whitespace-normal', columnVisibility(column))}>{column.value(row)}</TableCell>)}
          </TableRow>;
        })}</TableBody>
      </Table>}
  </SavedViewPage>;
}

import { useEffect, useState } from 'react';
import { ArrowUpRight } from 'lucide-react';
import { DecisionCard } from '@/components/DecisionCard';
import { SavedViewPage, useListView } from '@/components/SavedViewPage';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import { workspaceHref } from '@/lib/workspace';
import { useDecisions } from '@/services/decisions';
import type { Workspace } from '@/services/workspaces';

function subject(payload: unknown, fallback: string) {
  if (!payload || typeof payload !== 'object') return fallback;
  const first = 'questions' in payload && Array.isArray(payload.questions) && payload.questions[0];
  if (typeof first?.text === 'string' && first.text.trim()) return first.text;
  return 'message' in payload && typeof payload.message === 'string' && payload.message.trim() ? payload.message : fallback;
}

export function MyDecisions({ user, viewKey, workspaces }: { user: string; viewKey: string; workspaces: Workspace[] }) {
  const t = useT();
  const state = useListView('decision', viewKey, [
    { id: 'pending', name: t('decision.pending'), filters: [[{ field: 'status', value: 'pending' }]] },
    { id: 'replied', name: t('decision.replied'), filters: [[{ field: 'status', value: 'replied' }]] },
    { id: '', name: t('decision.all'), filters: [] },
  ]);
  const [page, setPage] = useState(1);
  const [selected, select] = useState<string>();
  const list = useDecisions(user, 'all', page, state.filters, !state.unresolved);
  const pages = Math.max(1, Math.ceil((list.data?.total ?? 0) / 20));
  const rows = list.data?.items ?? [];
  const active = rows.find(row => row.question.request_id === selected);
  useEffect(() => {
    if (list.data && page > pages) setPage(pages);
    if (list.data && !active) select(undefined);
  }, [list.data, page, pages, active]);

  return <SavedViewPage state={{ ...state, applyFilters: filters => {
    setPage(1);
    select(undefined);
    state.applyFilters(filters);
  } }} userID={user} actions={null}
    fields={[
      { value: 'status', label: t('issue.status'), choices: new Map([
        ['pending', t('decision.pending')], ['replied', t('decision.replied')],
      ]) },
      { value: 'workspace_id', label: t('workspace.title'), choices: new Map(workspaces.map(w => [w.workspace_id, w.name])) },
    ]}
    results={list.data && t('v4.results', { count: list.data.total })}
    detailLabel={active?.title || t('decision.subject')} onClose={() => select(undefined)}
    detail={active && <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
      <div className="mb-4 flex flex-wrap justify-between gap-2 text-sm">
        <span className="text-muted-foreground">{active.workspace_name}</span>
        <a className="ui-link inline-flex items-center gap-1" href={workspaceHref(
          '/explorer/conversations/' + encodeURIComponent(active.question.conversation_id), active.workspace_id)}>
          {t('decision.open')}<ArrowUpRight className="size-4" />
        </a>
      </div>
      <DecisionCard key={active.question.request_id} q={active.question} conversation={{ id: active.question.conversation_id }}
        workspaceId={active.workspace_id} canManage={active.question.state !== 'replied'} />
    </div>}>
    {list.isPending ? <Loading variant="list" /> : list.isError ? <ErrorState error={list.error} /> :
      !rows.length ? <p className="p-4 text-muted-foreground">{t('v4.empty')}</p> :
      <Table className="workspace-table">
        <TableHeader><TableRow>
          <TableHead>{t('decision.subject')}</TableHead>
          <TableHead>{t('issue.status')}</TableHead>
          {!active && <TableHead className="hidden md:table-cell">{t('decision.time')}</TableHead>}
        </TableRow></TableHeader>
        <TableBody>{rows.map(({ workspace_name, title, question: q }) =>
          <TableRow key={q.request_id} data-state={active?.question.request_id === q.request_id ? 'selected' : undefined}
            className="cursor-pointer" onClick={() => select(q.request_id)}>
            <TableCell className="max-w-0 w-full">
              <button className="block w-full truncate text-left font-medium">{subject(q.payload, title || t('decision.subject'))}</button>
              <div className="truncate text-xs text-muted-foreground">{[workspace_name, title, q.agent_id].filter(Boolean).join(' · ')}</div>
            </TableCell>
            <TableCell className={q.state === 'replied' ? 'text-muted-foreground' : 'text-amber-700 dark:text-amber-400'}>{t(`decision.${q.state}`)}</TableCell>
            {!active && <TableCell className="hidden tabular-nums text-muted-foreground md:table-cell">{fmtTime(q.answered_at ?? q.created_at)}</TableCell>}
          </TableRow>)}</TableBody>
      </Table>}
    {pages > 1 && <div className="flex items-center justify-center gap-3 p-3 text-sm">
      <Button size="sm" variant="outline" disabled={page === 1} onClick={() => setPage(page - 1)}>{t('preview.previous')}</Button>
      {page} / {pages}
      <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('preview.next')}</Button>
    </div>}
  </SavedViewPage>;
}

import { useEffect, useState } from 'react';
import { ArrowUpRight } from 'lucide-react';
import { DecisionCard } from '@/components/DecisionCard';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { useT } from '@/lib/i18n';
import { workspaceHref } from '@/lib/workspace';
import { useDecisions } from '@/services/decisions';

export function MyDecisions({ user }: { user: string }) {
  const t = useT();
  const [view, setView] = useState<'pending' | 'replied'>('pending');
  const [page, setPage] = useState(1);
  const list = useDecisions(user, view, page);
  const pages = Math.max(1, Math.ceil((list.data?.total ?? 0) / 20));
  useEffect(() => {
    if (list.data && page > pages) setPage(pages);
  }, [list.data, page, pages]);

  return <div className="min-h-0 flex-1 overflow-y-auto">
    <div className="mx-auto grid max-w-3xl gap-5 px-4 py-6 sm:px-8">
      <h1 className="text-xl font-semibold">{t('decision.mine')}</h1>
      <div className="flex gap-2 border-b pb-3">
        {(['pending', 'replied'] as const).map(tab =>
          <Button key={tab} size="sm" aria-pressed={view === tab} variant={view === tab ? 'secondary' : 'ghost'}
            onClick={() => { setView(tab); setPage(1); }}>
            {t(`decision.${tab}`)}{view === tab && list.data && ` · ${list.data.total}`}
          </Button>)}
      </div>
      {list.isPending ? <Loading /> : list.isError ? <ErrorState error={list.error} /> :
        list.data.total === 0 ? <p className="py-12 text-center text-muted-foreground">
          {t(view === 'pending' ? 'decision.empty' : 'decision.noHistory')}
        </p> : (list.data.items ?? []).map(({ workspace_id, workspace_name, title, question }) =>
          <article key={question.request_id} className="grid min-w-0 gap-2">
            <div className="flex items-center gap-2 text-sm">
              <span className="max-w-1/3 truncate text-muted-foreground">{workspace_name}</span>
              <span aria-hidden="true">/</span>
              <a className="ui-link flex min-w-0 items-center gap-1" href={workspaceHref(
                '/explorer/conversations/' + encodeURIComponent(question.conversation_id), workspace_id)}>
                <span className="truncate">{title || t('decision.open')}</span><ArrowUpRight className="size-4 shrink-0" />
              </a>
            </div>
            <DecisionCard q={question} conversation={{ id: question.conversation_id }} workspaceId={workspace_id} canManage={view === 'pending'} />
          </article>)}
      {pages > 1 && <div className="flex items-center justify-center gap-3 text-sm">
        <Button size="sm" variant="outline" disabled={page === 1} onClick={() => setPage(page - 1)}>{t('preview.previous')}</Button>
        {page} / {pages}
        <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>{t('preview.next')}</Button>
      </div>}
    </div>
  </div>;
}

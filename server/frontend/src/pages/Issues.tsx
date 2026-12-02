import { workspaceHref } from '@/lib/workspace';
import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { useCreateIssue, useIssues, type Issue } from '@/services/issues';
import { useT } from '@/lib/i18n';

export function IssueLabel({ issue }: { issue: Issue }) {
  const t = useT();
  return <StatusBadge tone={issue.status === 'closed' ? 'muted' : 'ok'}>{t(issue.status === 'closed' ? 'issue.closed' : 'issue.open')}</StatusBadge>;
}

export function IssueLinks({ issues }: { issues: Issue[] }) {
  return <ul className="divide-y divide-border overflow-hidden rounded-xl bg-card ring-1 ring-border">
    {issues.map(issue => <li key={issue.issue_id}>
      <a href={workspaceHref(`/issues/${issue.issue_id}`)} className="flex min-h-12 flex-wrap items-center gap-2 px-3.5 py-2.5 transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring">
        <span className="shrink-0 text-xs tabular-nums text-muted-foreground">#{issue.issue_id}</span>
        <span className="min-w-0 flex-1 break-words text-sm font-medium">{issue.title || `#${issue.issue_id}`}</span>
        <IssueLabel issue={issue} />
      </a>
    </li>)}
  </ul>;
}

export function CreateIssueForm({ parent, onClose }: { parent?: number; onClose: () => void }) {
  const t = useT();
  const create = useCreateIssue();
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  function submit(event: FormEvent) {
    event.preventDefault();
    create.mutate({ title, body, parent_issue_id: parent }, { onSuccess: ({ issue }) => {
      onClose();
      location.hash = workspaceHref(`/issues/${issue.issue_id}`);
    } });
  }
  return <form onSubmit={submit} className="grid gap-3 rounded-lg border p-4">
    <label className="grid gap-2"><span className="text-sm font-medium">{t('issue.title')}</span>
      <Input value={title} onChange={e => setTitle(e.target.value)} required autoFocus />
    </label>
    <label className="grid gap-2"><span className="text-sm font-medium">{t('issue.body')}</span>
      <Textarea rows={5} value={body} onChange={e => setBody(e.target.value)} placeholder={t('issue.bodyPlaceholder')} />
    </label>
    {create.isError && <ErrorState error={create.error} />}
    <div className="flex justify-end gap-2">
      <Button type="button" variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
      <Button type="submit" disabled={create.isPending || !title.trim()}>{t(parent ? 'issue.createChild' : 'issue.create')}</Button>
    </div>
  </form>;
}

export function Issues() {
  const t = useT();
  const [adding, setAdding] = useState(false);
  const list = useIssues();
  const items = list.data?.pages.flatMap(page => page.items) ?? [];
  return <section className="grid gap-4">
    <div className="flex flex-wrap justify-between gap-3">
      <h2 className="text-xl font-semibold">{t('nav.issues')}</h2>
      <Button onClick={() => setAdding(true)}>{t('issue.create')}</Button>
    </div>
    {adding && <CreateIssueForm onClose={() => setAdding(false)} />}
    {list.isPending ? <Loading /> : list.isError ? <ErrorState error={list.error} /> : items.length ? <IssueLinks issues={items} /> : <p className="text-sm text-muted-foreground">{t('issue.empty')}</p>}
    {list.hasNextPage && <Button variant="outline" className="justify-self-center" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>{t('issue.more')}</Button>}
  </section>;
}

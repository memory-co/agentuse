import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { ErrorState, Loading } from '@/components/Shared';
import { Markdown } from '@/components/Markdown';
import { CreateIssueForm, IssueLabel, IssueLinks } from '@/pages/Issues';
import { useEditIssueBody, useIssue, useIssues, useIssueUpdates, useIssueUpdate, useIssueVersion, useIssueVersions, type IssueUpdate } from '@/services/issues';
import { fmtTime } from '@/lib/utils';
import { useT } from '@/lib/i18n';

function UpdateItem({ item, issueId, conversation }: { item: IssueUpdate; issueId: number; conversation: string }) {
  const t = useT();
  return <article className="grid min-w-0 gap-2 rounded-lg border px-4 py-3">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span>{item.published_by}</span>
      <time>{fmtTime(item.published_at)}</time>
      {item.updated_at !== item.published_at && <span>{t('issue.updatedAt')} {fmtTime(item.updated_at)}</span>}
      <a href={`#/issues/${issueId}?update=${encodeURIComponent(item.update_id)}`} className="ml-auto underline">{t('issue.updateLink')}</a>
    </div>
    <Markdown>{item.summary}</Markdown>
    <ul className="grid gap-1 text-xs">{item.sources.map(source => <li key={source.message_id}>
      <a className="block truncate text-primary hover:underline" href={`#/conversations/${encodeURIComponent(conversation)}?message=${encodeURIComponent(source.message_id)}`}>
        {source.author_name ? `${source.author_name} · ` : ''}{source.preview || t('issue.sourceMessage')}
      </a>
    </li>)}</ul>
  </article>;
}

export function IssuePanel({ id, selectedUpdate }: { id: number; selectedUpdate?: string }) {
  const t = useT();
  const detail = useIssue(id);
  const updates = useIssueUpdates(id, !selectedUpdate);
  const update = useIssueUpdate(id, selectedUpdate);
  const [editing, setEditing] = useState<{ body: string; base: number } | null>(null);
  const [showVersions, setShowVersions] = useState(false);
  const [pickedVersion, setPickedVersion] = useState<number>();
  const [addingChild, setAddingChild] = useState(false);
  const versions = useIssueVersions(id, showVersions);
  const historicalBody = useIssueVersion(id, showVersions ? pickedVersion : undefined);
  const children = useIssues(id);
  const edit = useEditIssueBody(id);

  if (detail.isPending) return <Loading />;
  if (detail.isError) return <ErrorState error={detail.error} />;
  const { issue, body } = detail.data;
  const history = versions.data?.pages.flatMap(p => p.items) ?? [];
  const selected = historicalBody.data;
  const childIssues = children.data?.pages.flatMap(p => p.items) ?? [];
  const timeline = selectedUpdate ? update.data ? [update.data] : [] : updates.data?.pages.flatMap(p => p.items) ?? [];
  const timelineQuery = selectedUpdate ? update : updates;
  return <div className="grid min-w-0 gap-6">
    <section className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <a href="#/issues" className="underline">{t('nav.issues')}</a>
        {issue.parent_issue_id && <a href={`#/issues/${issue.parent_issue_id}`} className="underline">{t('issue.parent')} #{issue.parent_issue_id}</a>}
        <span className="tabular-nums text-muted-foreground">#{id}</span>
        <IssueLabel issue={issue} />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-auto text-sm font-semibold">{t('issue.body')} · v{body.version}</h2>
        <Button size="sm" variant="outline" onClick={() => { edit.reset(); setEditing({ body: body.body, base: body.version }); }}>{t('issue.editBody')}</Button>
        <Button size="sm" variant="ghost" aria-expanded={showVersions} onClick={() => setShowVersions(v => !v)}>{t('issue.versions')}</Button>
      </div>
      {editing ? <form className="grid gap-2" onSubmit={event => {
        event.preventDefault();
        edit.mutate({ body: editing.body, base_version: editing.base }, { onSuccess: () => setEditing(null) });
      }}>
        <Textarea aria-label={t('issue.body')} rows={6} value={editing.body} onChange={event => setEditing({ ...editing, body: event.target.value })} />
        {edit.isError && <ErrorState error={edit.error} />}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" type="button" onClick={() => setEditing(null)}>{t('common.cancel')}</Button>
          <Button type="submit" disabled={edit.isPending}>{t('issue.saveBody')}</Button>
        </div>
      </form> : body.body ? <Markdown>{body.body}</Markdown> : <p className="text-sm text-muted-foreground">{t('issue.bodyPlaceholder')}</p>}
      {showVersions && <div className="grid gap-2 rounded-lg border p-3">
        {versions.isPending ? <Loading /> : versions.isError ? <ErrorState error={versions.error} /> : <div className="flex flex-wrap gap-2">
          {history.map(v => <Button key={v.version} type="button" variant={v.version === pickedVersion ? 'secondary' : 'outline'} size="sm" onClick={() => setPickedVersion(v.version)}>v{v.version}</Button>)}
          {versions.hasNextPage && <Button type="button" variant="ghost" size="sm" disabled={versions.isFetchingNextPage} onClick={() => void versions.fetchNextPage()}>{t('issue.more')}</Button>}
        </div>}
        {pickedVersion !== undefined && historicalBody.isFetching && <Loading />}
        {historicalBody.isError && <ErrorState error={historicalBody.error} />}
        {selected && <div className="grid gap-2 border-t pt-2">
          <p className="text-xs text-muted-foreground">v{selected.version} · {selected.author_agent_id ?? selected.author_user_id} · {fmtTime(selected.created_at)}</p>
          <Markdown>{selected.body}</Markdown>
        </div>}
      </div>}
    </section>
    <section className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('issue.children')}</h2>
        <Button size="sm" variant="outline" onClick={() => setAddingChild(true)}>{t('issue.createChild')}</Button>
      </div>
      {addingChild && <CreateIssueForm parent={id} onClose={() => setAddingChild(false)} />}
      {!!childIssues.length && <IssueLinks issues={childIssues} />}
      {children.isError && <ErrorState error={children.error} />}
      {children.hasNextPage && <Button className="justify-self-center" size="sm" variant="ghost" disabled={children.isFetchingNextPage} onClick={() => void children.fetchNextPage()}>{t('issue.more')}</Button>}
    </section>
    <section className="grid min-w-0 gap-3">
      <div className="flex items-center justify-between">
        <h2 className="text-sm font-semibold">{t('issue.updates')}</h2>
        {selectedUpdate && <a className="text-xs underline" href={`#/issues/${id}`}>{t('issue.allUpdates')}</a>}
      </div>
      {timelineQuery.isPending ? <Loading /> : timelineQuery.isError ? <ErrorState error={timelineQuery.error} /> : timeline.length
        ? timeline.map(item => <UpdateItem key={item.update_id} item={item} issueId={id} conversation={issue.conversation_id} />)
        : <p className="text-sm text-muted-foreground">{t('issue.noUpdates')}</p>}
      {!selectedUpdate && updates.hasNextPage && <Button variant="outline" size="sm" className="justify-self-center" disabled={updates.isFetchingNextPage} onClick={() => void updates.fetchNextPage()}>{t('issue.more')}</Button>}
    </section>
  </div>;
}

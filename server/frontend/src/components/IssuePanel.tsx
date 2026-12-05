import { workspaceHref } from '@/lib/workspace';
import { useState, type ReactNode } from 'react';
import { ChevronDown, GitBranch, ListChecks } from 'lucide-react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { ErrorState, Loading } from '@/components/Shared';
import { Markdown } from '@/components/Markdown';
import { CreateIssueForm, IssueLabel, IssueLinks } from '@/pages/Issues';
import { useEditIssueBody, useIssues, useIssueUpdates, useIssueUpdate, useIssueVersion, useIssueVersions, type Issue, type IssueDetail, type IssueUpdate } from '@/services/issues';
import { cn, fmtTime } from '@/lib/utils';
import { useT } from '@/lib/i18n';

function UpdateItem({ item, issueId, conversation }: { item: IssueUpdate; issueId: number; conversation?: string }) {
  const t = useT();
  return <article className="grid min-w-0 gap-2 rounded-lg border bg-card px-4 py-3">
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span>{item.published_by}</span>
      <time>{fmtTime(item.published_at)}</time>
      {item.updated_at !== item.published_at && <span>{t('issue.updatedAt')} {fmtTime(item.updated_at)}</span>}
      <a href={workspaceHref(`/issues/${issueId}?update=${encodeURIComponent(item.update_id)}`)} className="ml-auto underline">{t('issue.updateLink')}</a>
    </div>
    <Markdown density="compact">{item.summary}</Markdown>
    <ul className="grid gap-1 text-xs">{item.sources.map(source => <li key={source.message_id}>
      <a className="block truncate text-link hover:underline" href={conversation ? workspaceHref(`/explore/conversations/${encodeURIComponent(conversation)}?message=${encodeURIComponent(source.message_id)}`) : undefined}>
        {source.author_name ? `${source.author_name} · ` : ''}{source.preview || t('issue.sourceMessage')}
      </a>
    </li>)}</ul>
  </article>;
}

export function IssueViewSwitch({ issueId, conversationId, issueView, insideIssue }: {
  issueId: number; conversationId: string; issueView: boolean; insideIssue?: boolean;
}) {
  const t = useT();
  const views = [
    { href: workspaceHref(`/issues/${issueId}`), label: t('issue.detailsView'), current: issueView },
    { href: workspaceHref(insideIssue ? `/issues/${issueId}?view=conversation` : `/explore/conversations/${conversationId}`), label: t('issue.conversationView'), current: !issueView },
  ];
  return <nav aria-label={t('issue.views')} className="inline-flex shrink-0 gap-0.5 rounded-lg bg-muted p-1">
    {views.map(({ href, label, current }) => <a key={href} href={href} aria-current={current ? 'page' : undefined}
      className={cn('rounded-md px-3 py-1.5 text-sm font-medium leading-5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
        current ? 'bg-card text-foreground ring-1 ring-border shadow-xs' : 'text-muted-foreground hover:text-foreground')}>
      {label}
    </a>)}
  </nav>;
}

type IssuePropertiesProps = {
  issue: Issue;
  mode: string;
  statusAction: ReactNode;
  executionStatus?: ReactNode;
};

export function IssueProperties({ issue, mode, statusAction, executionStatus }: IssuePropertiesProps) {
  const t = useT();
  return <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] items-baseline gap-x-3 gap-y-3.5 text-[0.8125rem] leading-5 [&>dd]:min-w-0 [&>dd]:wrap-break-word [&>dt]:text-muted-foreground">
    <dt>{t('issue.number')}</dt>
    <dd className="tabular-nums">#{issue.issue_id}</dd>
    <dt>{t('issue.status')}</dt>
    <dd className="flex flex-wrap items-center gap-1.5"><IssueLabel issue={issue} />{statusAction}</dd>
    {executionStatus && <><dt>{t('issue.execution')}</dt><dd>{executionStatus}</dd></>}
    <dt>{t('nest.mode')}</dt>
    <dd>{mode}</dd>
    <dt>{t('issue.bodyVersion')}</dt>
    <dd className="tabular-nums">v{issue.version}</dd>
    <dt>{t('issue.createdAt')}</dt>
    <dd><time dateTime={new Date(issue.created_at * 1000).toISOString()}>{fmtTime(issue.created_at)}</time></dd>
    <dt>{t('issue.updatedAt')}</dt>
    <dd><time dateTime={new Date(issue.updated_at * 1000).toISOString()}>{fmtTime(issue.updated_at)}</time></dd>
  </dl>;
}

export function IssuePanel({ detail, selectedUpdate, children }: { detail: IssueDetail; selectedUpdate?: string; children?: ReactNode }) {
  const t = useT();
  const { issue, body } = detail;
  const id = issue.issue_id;
  const [editing, setEditing] = useState<{ body: string; base: number } | null>(null);
  const [showVersions, setShowVersions] = useState(false);
  const [pickedVersion, setPickedVersion] = useState<number>();
  const versions = useIssueVersions(id, showVersions);
  const historicalBody = useIssueVersion(id, showVersions ? pickedVersion : undefined);
  const edit = useEditIssueBody(id);
  const history = versions.data?.pages.flatMap(p => p.items) ?? [];
  const selected = historicalBody.data;
  return <div className="grid min-w-0 gap-8">
    <section className="grid min-w-0 gap-4">
      <header className="flex flex-wrap items-start gap-x-4 gap-y-1">
        <h1 className="min-w-0 flex-1 basis-64 text-2xl font-semibold leading-tight tracking-tight [overflow-wrap:anywhere] sm:text-3xl">{issue.title || `#${id}`}</h1>
        <div className="flex shrink-0 items-center gap-1 text-muted-foreground">
          {!editing && <Button size="sm" variant="ghost" onClick={() => { edit.reset(); setEditing({ body: body.body, base: body.version }); }}>{t('issue.editBody')}</Button>}
          <Button size="sm" variant="ghost" aria-expanded={showVersions} onClick={() => setShowVersions(v => !v)}>{t('issue.versions')}</Button>
        </div>
      </header>
      {children}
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
    <Tabs key={selectedUpdate ?? 'all'} defaultValue="updates" className="min-w-0">
      <TabsList variant="line" activateOnFocus className="w-full justify-start gap-3 border-b px-0">
        <TabsTrigger value="updates" className="flex-none px-2 after:bg-primary data-active:text-primary">
          <ListChecks className="size-4" />{t('issue.updates')}
        </TabsTrigger>
        <TabsTrigger value="related" className="flex-none px-2 after:bg-primary data-active:text-primary">
          <GitBranch className="size-4" />{t('issue.related')}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="updates">
        <IssueUpdates issue={issue} selectedUpdate={selectedUpdate} />
      </TabsContent>
      <TabsContent value="related">
        <RelatedIssues issue={issue} />
      </TabsContent>
    </Tabs>
  </div>;
}

function RelatedIssues({ issue }: { issue: Issue }) {
  const t = useT();
  const children = useIssues(issue.issue_id);
  const [addingChild, setAddingChild] = useState(false);
  const childIssues = children.data?.pages.flatMap(p => p.items) ?? [];
  return <div className="grid min-w-0 gap-5">
    {issue.parent_issue_id && <section className="grid gap-2">
      <h3 className="text-sm font-semibold">{t('issue.parent')}</h3>
      <a href={workspaceHref(`/issues/${issue.parent_issue_id}`)} className="w-fit rounded-md border px-3 py-2 text-sm tabular-nums text-link hover:bg-accent/60">#{issue.parent_issue_id}</a>
    </section>}
    <section className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('issue.children')}</h3>
        <Button size="sm" variant="outline" onClick={() => setAddingChild(true)}>{t('issue.createChild')}</Button>
      </div>
      {addingChild && <CreateIssueForm parent={issue.issue_id} onClose={() => setAddingChild(false)} />}
      {children.isPending ? <Loading /> : children.isError ? <ErrorState error={children.error} /> : childIssues.length
        ? <IssueLinks issues={childIssues} />
        : <p className="text-sm text-muted-foreground">{t('issue.noChildren')}</p>}
      {children.hasNextPage && <Button className="justify-self-center" size="sm" variant="ghost" disabled={children.isFetchingNextPage} onClick={() => void children.fetchNextPage()}>{t('issue.more')}</Button>}
    </section>
  </div>;
}

function IssueUpdates({ issue, selectedUpdate }: { issue: Issue; selectedUpdate?: string }) {
  const t = useT();
  const updates = useIssueUpdates(issue.issue_id, !selectedUpdate);
  const update = useIssueUpdate(issue.issue_id, selectedUpdate);
  const timeline = selectedUpdate ? update.data ? [update.data] : [] : updates.data?.pages.flatMap(p => p.items) ?? [];
  const timelineQuery = selectedUpdate ? update : updates;
  return <div className="grid min-w-0 gap-3">
    {selectedUpdate && <a className="justify-self-end text-xs text-link underline" href={workspaceHref(`/issues/${issue.issue_id}`)}>{t('issue.allUpdates')}</a>}
    {timelineQuery.isPending ? <Loading /> : timelineQuery.isError ? <ErrorState error={timelineQuery.error} /> : timeline.length
      ? timeline.map(item => <UpdateItem key={item.update_id} item={item} issueId={issue.issue_id} conversation={issue.conversation_id} />)
      : <p className="text-sm text-muted-foreground">{t('issue.noUpdates')}</p>}
    {!selectedUpdate && updates.hasNextPage && <Button variant="outline" size="sm" className="justify-self-center" disabled={updates.isFetchingNextPage} onClick={() => void updates.fetchNextPage()}>{t('issue.more')}</Button>}
  </div>;
}

export function CompactIssueProperties(props: IssuePropertiesProps) {
  const t = useT();
  return <details className="group rounded-lg border bg-panel lg:hidden">
    <summary className="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-sm font-medium [&::-webkit-details-marker]:hidden">
      {t('issue.properties')}
      <span className="ml-auto group-open:invisible"><IssueLabel issue={props.issue} /></span>
      <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" />
    </summary>
    <div className="border-t px-3 py-4"><IssueProperties {...props} /></div>
  </details>;
}

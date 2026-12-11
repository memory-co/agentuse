import { workspaceHref } from '@/lib/workspace';
import { useState, type ReactNode } from 'react';
import { ChevronDown, GitBranch, ListChecks, Users } from 'lucide-react';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { ErrorState, Loading } from '@/components/Shared';
import { ItemTags } from '@/components/ItemTags';
import { ItemFollowers } from '@/components/ItemFollowers';
import { Markdown } from '@/components/Markdown';
import { IssueLabel, IssueLinks } from '@/pages/Issues';
import { useEditIssueBody, useItemRelations, useChangeItemRelation, useIssueUpdates, useIssueUpdate, useIssueVersion, useIssueVersions, useItemFollowers, type Issue, type IssueDetail, type IssueUpdate } from '@/services/issues';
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

export type IssueConversationView = 'issue' | 'conversation';

export function IssueViewSwitch({ view, onChange }: {
  view: IssueConversationView; onChange: (view: IssueConversationView) => void;
}) {
  const t = useT();
  const labels = { issue: t('issue.detailsView'), conversation: t('issue.conversationView') };
  return <div role="group" aria-label={t('issue.views')} className="inline-flex shrink-0 gap-0.5 rounded-lg bg-muted p-1">
    {(['issue', 'conversation'] as const).map(item => <button key={item} type="button" aria-pressed={item === view} onClick={() => onChange(item)} title={labels[item]}
      className={cn('max-w-24 truncate rounded-md px-3 py-1.5 text-sm font-medium leading-5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring sm:max-w-40',
        item === view ? 'bg-card text-foreground shadow-xs ring-1 ring-border' : 'text-muted-foreground hover:text-foreground')}>
      {labels[item]}
    </button>)}
  </div>;
}

type IssuePropertiesProps = {
  issue: Issue;
  canManageTags: boolean;
  mode: string;
  statusAction: ReactNode;
  executionStatus?: ReactNode;
};

function IssueProperties({ issue, canManageTags, mode, statusAction, executionStatus }: IssuePropertiesProps) {
  const t = useT();
  return <>
    <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] items-baseline gap-x-3 gap-y-3.5 text-[0.8125rem] leading-5 [&>dd]:min-w-0 [&>dd]:wrap-break-word [&>dt]:text-muted-foreground">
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
    </dl>
    <ItemTags key={issue.issue_id} itemID={issue.issue_id} tags={issue.tags} canManage={canManageTags} />
    <section className="mt-5 grid min-w-0 gap-3 border-t pt-4" aria-label={t('item.followers')}>
      <h3 className="flex items-center gap-2 text-sm font-semibold"><Users className="size-4 text-muted-foreground" />{t('item.followers')}</h3>
      <ItemFollowers key={issue.issue_id} id={issue.issue_id} />
    </section>
  </>;
}

export function IssuePropertiesPane(props: IssuePropertiesProps) {
  const t = useT();
  return <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-5">
    <h2 className="mb-5 text-sm font-semibold">{t('issue.properties')}</h2>
    <IssueProperties {...props} />
  </div>;
}

export function IssuePanel({ detail, selectedUpdate, children, readOnly = false }: { detail: IssueDetail; selectedUpdate?: string; children?: ReactNode; readOnly?: boolean }) {
  const t = useT();
  const { issue, body } = detail;
  const id = issue.issue_id;
  const creator = useItemFollowers(id).data?.creator;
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
          {!readOnly && !editing && <Button size="sm" variant="ghost" onClick={() => { edit.reset(); setEditing({ body: body.body, base: body.version }); }}>{t('issue.editBody')}</Button>}
          <Button size="sm" variant="ghost" aria-expanded={showVersions} onClick={() => setShowVersions(v => !v)}>{t('issue.versions')}</Button>
        </div>
      </header>
      <div className="flex min-w-0 flex-wrap gap-x-2 text-sm text-muted-foreground">
        <span>{t('item.creator')}</span><span className="break-all text-foreground">{creator?.name || issue.created_by}</span>
      </div>
      {children}
      {!readOnly && editing ? <form className="grid gap-2" onSubmit={event => {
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
        <RelatedIssues issue={issue} readOnly={readOnly} />
      </TabsContent>
    </Tabs>
  </div>;
}

function RelatedIssues({ issue, readOnly }: { issue: Issue; readOnly: boolean }) {
  const t = useT();
  const related = useItemRelations(issue.issue_id);
  const change = useChangeItemRelation(issue.issue_id);
  const [value, setValue] = useState('');
  const valid = /^[1-9]\d{7}$/.test(value.trim()) && Number(value) !== issue.issue_id;
  return <div className="grid min-w-0 gap-3">
    {!readOnly && <form className="flex flex-wrap items-center gap-2" onSubmit={event => {
      event.preventDefault();
      if (valid && !change.isPending) change.mutate({ relatedID: Number(value), link: true }, { onSuccess: () => setValue('') });
    }}>
      <Input className="w-40" aria-label={t('issue.number')} placeholder={t('issue.number')} inputMode="numeric"
        value={value} onChange={event => setValue(event.target.value)} maxLength={8} />
      <Button size="sm" variant="outline" type="submit" disabled={!valid || change.isPending}>{t('issue.addRelation')}</Button>
    </form>}
    {change.isError && <ErrorState error={change.error} />}
    {related.isPending ? <Loading /> : related.isError ? <ErrorState error={related.error} /> : related.data.length
      ? <IssueLinks issues={related.data} disabled={change.isPending} onUnlink={readOnly ? undefined : relatedID => change.mutate({ relatedID, link: false })} />
      : <p className="text-sm text-muted-foreground">{t('issue.noRelations')}</p>}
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

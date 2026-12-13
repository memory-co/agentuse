import { useEffect, useId, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ChevronDown, Link2, Search, Sparkles } from 'lucide-react';
import { ApiError } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { invalidateConversation, sendConversationMessage, useConversations } from '@/services/conversations';
import { useBindIssue, useIssues } from '@/services/issues';
import { useT } from '@/lib/i18n';
import type { Agent, Conversation } from '@/lib/types';

export function ConversationIssueBinding({ conversation, agents, preferredAgent, hasMessages, onRequested }: {
  conversation: Conversation; agents: Agent[]; preferredAgent?: string; hasMessages: boolean; onRequested: () => void;
}) {
  const t = useT();
  const client = useQueryClient();
  const pickerId = useId();
  const [showPicker, setShowPicker] = useState(false);
  const [input, setInput] = useState('');
  const [search, setSearch] = useState('');
  const [selection, setSelection] = useState<number>();
  const [agentId, setAgentId] = useState<string>();
  const target = agents.find(agent => agent.id === (agentId ?? preferredAgent)) ?? (agents.length === 1 ? agents[0] : undefined);
  const settled = conversation.status === 'idle' || conversation.status === 'resolved';
  const term = input.trim();
  useEffect(() => {
    const timer = window.setTimeout(() => setSearch(term), 200);
    return () => window.clearTimeout(timer);
  }, [term]);

  const list = useIssues([], showPicker, {
    search: search || undefined, unbound: true, created_by: conversation.user_id, status: settled ? undefined : 'open',
  });
  const rows = list.data?.pages.flatMap(page => page.items) ?? [];
  const selected = rows.find(item => item.issue_id === selection);
  const bind = useBindIssue();
  const auto = useMutation({
    mutationFn: (agent: string) => sendConversationMessage(client, conversation, {
      prompt: t('issue.autoPrompt'), targets: [agent], users: [], attachmentIds: [], createItem: true,
    }),
  });
  const busy = bind.isPending || bind.isSuccess || auto.isPending || auto.isSuccess;
  function refreshOnConflict(error: unknown) {
    if (error instanceof ApiError && error.status === 409) {
      setSelection(undefined);
      invalidateConversation(client, conversation);
      if (showPicker) void list.refetch();
    }
  }

  return <div className="min-h-0 flex-1 overflow-auto px-4 py-6 sm:p-8">
    <section className="mx-auto grid max-w-2xl grid-cols-1 gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <header className="grid min-w-48 flex-1 gap-1.5">
          <h2>{t('issue.create')}</h2>
          <p className="text-muted-foreground">{t(!hasMessages ? 'issue.autoEmpty' : agents.length ? 'issue.autoHint' : 'issue.autoNoAgent')}</p>
        </header>
        <div className="flex min-w-0 items-center gap-2">
          {agents.length > 0 && <select aria-label={t('mention.choose')} disabled={busy || !hasMessages}
            value={target?.id ?? ''} onChange={e => setAgentId(e.target.value)} className="h-8 min-w-0 max-w-44 rounded-lg border bg-card px-2">
            {!target && <option value="" disabled>{t('mention.choose')}</option>}
            {agents.map(agent => <option key={agent.id} value={agent.id}>{agent.name || agent.id}</option>)}
          </select>}
          <Button disabled={busy || !hasMessages || !target} onClick={() => target && auto.mutate(target.id, {
            onSuccess: onRequested, onError: refreshOnConflict,
          })}><Sparkles />{t('issue.autoCreate')}</Button>
        </div>
      </div>
      {auto.isError && <ErrorState error={auto.error} />}
      <div className="border-t pt-3">
        <Button variant="ghost" className="-ml-2.5 text-muted-foreground" disabled={busy}
          aria-expanded={showPicker} aria-controls={showPicker ? pickerId : undefined} onClick={() => {
            setShowPicker(open => !open);
            setSelection(undefined);
            bind.reset();
          }}>
          <Link2 />{t('v4.bindIssue')}<ChevronDown className={showPicker ? 'rotate-180' : ''} />
        </Button>
        {showPicker && <div id={pickerId} className="mt-2 grid gap-3">
          <p className="text-muted-foreground">{t('issue.bindScope')}{' '}{t('v4.bindHint')}</p>
          <div className="overflow-hidden rounded-xl border">
            <div className="relative border-b">
              <Search aria-hidden="true" className="pointer-events-none absolute top-3 left-3 size-4 text-muted-foreground" />
              <Input autoFocus type="search" aria-label={t('issue.bindSearch')} placeholder={t('issue.bindSearch')}
                className="h-10 rounded-t-[calc(var(--radius-xl)-1px)] rounded-b-none border-0 pl-10 focus-visible:ring-inset" value={input} disabled={busy}
                onChange={e => { setInput(e.target.value); setSelection(undefined); bind.reset(); }} />
            </div>
            <div className="max-h-[42dvh] overflow-y-auto">
              {term !== search || list.isPending ? <p role="status" className="p-6 text-center text-muted-foreground">{t('common.loading')}</p>
                : !rows.length && !list.isError ? <p role="status" className="p-6 text-center text-muted-foreground">{t(search ? 'issue.bindNoMatch' : 'issue.bindEmpty')}</p>
                : <div role="radiogroup" aria-label={t('v4.bindIssue')}>{rows.map(item => <label key={item.issue_id}
                    className="flex min-h-11 cursor-pointer items-center gap-2.5 border-b px-3 py-2 last:border-0 hover:bg-muted/60 has-checked:bg-muted has-focus-visible:inset-ring-2 has-focus-visible:inset-ring-ring">
                    <input type="radio" name={pickerId} className="size-3.5 shrink-0 accent-foreground" value={item.issue_id}
                      checked={selection === item.issue_id} disabled={busy} onChange={() => { setSelection(item.issue_id); bind.reset(); }} />
                    <span className="shrink-0 text-muted-foreground tabular-nums">#{item.issue_id}</span>
                    <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{item.title}</span>
                    <StatusBadge tone={item.status === 'closed' ? 'muted' : 'ok'}>{t(`issue.${item.status}`)}</StatusBadge>
                  </label>)}</div>}
              {list.isError && <div className="p-3"><ErrorState error={list.error} /></div>}
              {list.hasNextPage && term === search && <Button className="w-full rounded-none border-t-border" variant="ghost" disabled={busy || list.isFetching}
                onClick={() => void list.fetchNextPage()}>{t(list.isFetchingNextPage ? 'common.loading' : 'issue.more')}</Button>}
            </div>
            <footer className="flex items-center justify-end gap-3 border-t px-3 py-2.5">
              {selected && <span className="min-w-0 flex-1 truncate text-muted-foreground">#{selected.issue_id} {selected.title}</span>}
              <Button disabled={busy || !selected || term !== search} onClick={() => selected && bind.mutate(
                { id: selected.issue_id, conversation_id: conversation.id }, { onError: refreshOnConflict },
              )}>{t('issue.confirmLink')}</Button>
            </footer>
          </div>
          {bind.isError && <ErrorState error={bind.error} />}
        </div>}
      </div>
    </section>
  </div>;
}

export function IssueBinding({ issueId }: { issueId: number }) {
  const t = useT();
  const [value, setValue] = useState('');
  const suggestions = useId();
  const bind = useBindIssue();
  const conversations = useConversations();
  const target = value.trim();
  const busy = bind.isPending || bind.isSuccess;
  return <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
    <form className="mx-auto grid max-w-md gap-4 rounded-xl border p-4 sm:p-5" onSubmit={event => {
      event.preventDefault();
      if (target && !busy) bind.mutate({ id: issueId, conversation_id: target });
    }}>
      {conversations.isLoading && <Loading />}
      <h2>{t('v4.bind')}</h2>
      <p className="text-muted-foreground">{t('v4.unbound')}</p>
      <label className="grid gap-2">
        {t('v4.conversationID')}
        <Input value={value} onChange={event => setValue(event.target.value)} disabled={busy} list={suggestions} />
      </label>
      <datalist id={suggestions}>
        {conversations.data?.filter(conversation => !conversation.issue_id).map(conversation =>
          <option key={conversation.id} value={conversation.id}>{conversation.title}</option>)}
      </datalist>
      {bind.isError && <ErrorState error={bind.error} />}
      <p className="text-muted-foreground">{t('v4.bindHint')}</p>
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() =>
          bind.mutate({ id: issueId, create_conversation: true })}>{t('v4.createLinked')}</Button>
        <Button size="sm" type="submit" disabled={!target || busy}>{t('v4.bind')}</Button>
      </div>
    </form>
  </div>;
}

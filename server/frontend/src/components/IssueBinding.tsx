import { useId, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ErrorState, Loading } from '@/components/Shared';
import { useConversations } from '@/services/conversations';
import { useBindIssue } from '@/services/issues';
import { useT } from '@/lib/i18n';

export function IssueBinding({ issueId, conversationId }: { issueId: number; conversationId?: never } | { conversationId: string; issueId?: never }) {
  const t = useT();
  const [value, setValue] = useState('');
  const suggestions = useId();
  const bind = useBindIssue();
  const conversations = useConversations(issueId !== undefined);
  const target = value.trim();
  const valid = issueId ? target !== '' : /^[1-9]\d{7}$/.test(target);
  const busy = bind.isPending || bind.isSuccess;
  const label = t(issueId ? 'v4.bind' : 'v4.bindIssue');
  return <div className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
    <form className="mx-auto grid max-w-md gap-4 rounded-xl border p-4 sm:p-5" onSubmit={event => {
      event.preventDefault();
      if (valid && !busy) bind.mutate({ id: issueId ?? Number(target), conversation_id: conversationId ?? target });
    }}>
      {conversations.isLoading && <Loading />}
      <h2 className="text-sm font-semibold">{label}</h2>
      <p className="text-sm text-muted-foreground">{t(issueId ? 'v4.unbound' : 'v4.unboundIssue')}</p>
      <label className="grid gap-2 text-sm font-medium">
        {t(issueId ? 'v4.conversationID' : 'issue.number')}
        <Input value={value} onChange={event => setValue(event.target.value)} disabled={busy}
          inputMode={issueId ? 'text' : 'numeric'} list={issueId ? suggestions : undefined} />
      </label>
      {issueId && <datalist id={suggestions}>
        {conversations.data?.filter(conversation => !conversation.issue_id).map(conversation =>
          <option key={conversation.id} value={conversation.id}>{conversation.title}</option>)}
      </datalist>}
      {bind.isError && <ErrorState error={bind.error} />}
      <p className="text-xs text-muted-foreground">{t('v4.bindHint')}</p>
      <div className="flex flex-wrap justify-end gap-2">
        {issueId && <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() =>
          bind.mutate({ id: issueId, create_conversation: true })}>{t('v4.createLinked')}</Button>}
        <Button size="sm" type="submit" disabled={!valid || busy}>{label}</Button>
      </div>
    </form>
  </div>;
}

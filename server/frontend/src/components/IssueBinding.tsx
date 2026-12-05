import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ErrorState } from '@/components/Shared';
import { useConversations } from '@/services/conversations';
import { useBindIssue } from '@/services/issues';
import { useT } from '@/lib/i18n';

export function IssueBinding({ issueId, conversationId }: { issueId?: number; conversationId?: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [value, setValue] = useState('');
  const bind = useBindIssue();
  const conversations = useConversations(open && issueId !== undefined);
  const valid = issueId ? value.trim() !== '' : /^[1-9]\d{7}$/.test(value.trim());
  const openForm = () => { bind.reset(); setOpen(true); };
  return <div className="min-w-0">
    {!open ? <Button size="sm" variant="outline" onClick={openForm}>{t(issueId ? 'v4.bind' : 'v4.bindIssue')}</Button>
      : <form className="grid gap-2 rounded-lg border p-3" onSubmit={event => {
        event.preventDefault();
        if (valid) bind.mutate({ id: issueId ?? Number(value.trim()), conversation_id: conversationId ?? value.trim() }, { onSuccess: () => setOpen(false) });
      }}>
        <p className="text-xs text-muted-foreground">{t('v4.bindHint')}</p>
        <Input value={value} onChange={event => setValue(event.target.value)} aria-label={t(issueId ? 'v4.conversationID' : 'issue.number')}
          placeholder={t(issueId ? 'v4.conversationID' : 'issue.number')} inputMode={issueId ? 'text' : 'numeric'} list={issueId ? 'unbound-conversations' : undefined} />
        {issueId && <datalist id="unbound-conversations">
          {conversations.data?.filter(conversation => !conversation.issue_id).map(conversation =>
            <option key={conversation.id} value={conversation.id}>{conversation.title}</option>)}
        </datalist>}
        {bind.isError && <ErrorState error={bind.error} />}
        <div className="flex flex-wrap justify-end gap-2">
          {issueId && <Button type="button" size="sm" variant="outline" disabled={bind.isPending} onClick={() =>
            bind.mutate({ id: issueId, create_conversation: true }, { onSuccess: () => setOpen(false) })}>{t('v4.createLinked')}</Button>}
          <Button type="button" size="sm" variant="ghost" onClick={() => setOpen(false)}>{t('common.cancel')}</Button>
          <Button size="sm" type="submit" disabled={!valid || bind.isPending}>{t(issueId ? 'v4.bind' : 'v4.bindIssue')}</Button>
        </div>
      </form>}
  </div>;
}

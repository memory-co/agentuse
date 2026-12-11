import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { ErrorState, Loading } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { useItemFollowers, useSetItemFollower, type ItemFollowLevel } from '@/services/issues';
import { useCurrentUser } from '@/services/session';

const selectClass = 'min-w-0 max-w-full rounded-md border bg-card px-2 py-1.5 text-sm';

export function ItemFollowers({ id }: { id: number }) {
  const t = useT();
  const currentUser = useCurrentUser().data?.id;
  const followers = useItemFollowers(id);
  const change = useSetItemFollower(id);
  const [candidate, setCandidate] = useState('');
  const [level, setLevel] = useState<ItemFollowLevel>('updates');
  if (followers.isPending) return <Loading />;
  if (followers.isError) return <ErrorState error={followers.error} />;
  const { followers: people, candidates, can_manage: canManage } = followers.data;
  const labels = { updates: t('item.updatesOnly'), conversation: t('item.updatesAndConversation') };
  const levelOptions = <>
    <option value="updates">{labels.updates}</option>
    <option value="conversation">{labels.conversation}</option>
  </>;
  return <div className="grid gap-3">
    <p className="text-xs text-muted-foreground">{t('item.followHelp')}</p>
    {people.length ? <ul className="divide-y rounded-lg border">
      {people.map(person => <li key={person.user_id} className="grid min-w-0 gap-1.5 p-2.5">
        <span className="break-words text-sm font-medium">{person.name || person.user_id}</span>
        {canManage || person.user_id === currentUser ? <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <select aria-label={t('item.personLevel', { name: person.name || person.user_id })} className={selectClass} value={person.level}
            disabled={change.isPending} onChange={event => change.mutate({ userID: person.user_id, level: event.target.value as ItemFollowLevel })}>
            {levelOptions}
          </select>
          <Button variant="ghost" size="sm" disabled={change.isPending} onClick={() => change.mutate({ userID: person.user_id })}>{t('item.unfollow')}</Button>
        </div> : <span className="text-xs text-muted-foreground">{labels[person.level]}</span>}
      </li>)}
    </ul> : <p className="text-sm text-muted-foreground">{t('item.noFollowers')}</p>}
    {canManage && candidates.length > 0 && <form className="grid min-w-0 gap-2" onSubmit={event => {
      event.preventDefault();
      if (candidate) change.mutate({ userID: candidate, level }, { onSuccess: () => setCandidate('') });
    }}>
      <select aria-label={t('item.selectFollower')} className={selectClass} value={candidate} onChange={event => setCandidate(event.target.value)}>
        <option value="" disabled>{t('item.selectFollower')}</option>
        {candidates.map(person => <option key={person.user_id} value={person.user_id}>{person.name || person.user_id}</option>)}
      </select>
      <select aria-label={t('item.followLevel')} className={selectClass} value={level} onChange={event => setLevel(event.target.value as ItemFollowLevel)}>
        {levelOptions}
      </select>
      <Button type="submit" size="sm" variant="outline" className="justify-self-start" disabled={!candidate || change.isPending}>{t('item.addFollower')}</Button>
    </form>}
    {!canManage && currentUser && !people.some(person => person.user_id === currentUser) &&
      <Button size="sm" variant="outline" className="justify-self-start" disabled={change.isPending}
        onClick={() => change.mutate({ userID: currentUser, level: 'updates' })}>{t('item.follow')}</Button>}
    {change.isError && <ErrorState error={change.error} />}
  </div>;
}

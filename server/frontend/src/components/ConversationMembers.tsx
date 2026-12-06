import { useState } from 'react';
import { UsersRound } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { ErrorState, Loading } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { useChangeConversationMember, useConversationMemberCandidates, useConversationMembers } from '@/services/conversations';

export function ConversationMembers({ id, owner, showLabel = false }: { id: string; owner: boolean; showLabel?: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const members = useConversationMembers(open ? id : '');
  const candidates = useConversationMemberCandidates(id, open && owner);
  const change = useChangeConversationMember(id);
  const needle = search.trim().toLowerCase();
  const options = candidates.data?.filter(person => `${person.name} ${person.user_id}`.toLowerCase().includes(needle)) ?? [];
  const title = t('conversation.members');

  return <Dialog open={open} onOpenChange={next => { setOpen(next); if (!next) setSearch(''); }}>
    <DialogTrigger render={<Button variant="ghost" size={showLabel ? 'sm' : 'icon'} aria-label={title} title={title} />}>
      <UsersRound />{showLabel && title}
    </DialogTrigger>
    <DialogContent className="sm:max-w-md">
      <DialogHeader className="pr-8">
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{t('conversation.membersDescription')}</DialogDescription>
      </DialogHeader>
      {members.isError ? <ErrorState error={members.error} /> : members.isPending ? <Loading /> :
        <ul className="max-h-44 divide-y overflow-y-auto rounded-lg border">
          {members.data.map(member => <li key={member.user_id} className="flex items-center justify-between gap-3 px-3 py-2">
            <span className="min-w-0 break-words">{member.name || member.user_id}</span>
            {member.role === 'owner' ? <span className="shrink-0 text-xs text-muted-foreground">{t('conversation.memberOwner')}</span>
              : owner && <Button variant="ghost" size="sm" disabled={change.isPending} className="text-muted-foreground"
                aria-label={t('conversation.removeMemberNamed', { name: member.name || member.user_id })}
                onClick={() => change.mutate({ user_id: member.user_id, add: false })}>{t('conversation.removeMember')}</Button>}
          </li>)}
        </ul>}
      {owner && <section className="grid gap-2">
        <h3 className="text-sm font-medium">{t('conversation.addMember')}</h3>
        {candidates.isError ? <ErrorState error={candidates.error} /> : candidates.isPending ? <Loading /> : candidates.data.length === 0 ?
          <p className="text-sm text-muted-foreground">{t('conversation.noMemberCandidates')}</p> : <>
            <Input value={search} onChange={event => setSearch(event.target.value)}
              aria-label={t('conversation.findMember')} placeholder={t('conversation.findMember')} />
            {options.length ? <ul className="max-h-44 divide-y overflow-y-auto rounded-lg border">
              {options.map(person => <li key={person.user_id} className="flex items-center justify-between gap-3 px-3 py-2">
                <span className="min-w-0 break-words">{person.name || person.user_id}</span>
                <Button variant="outline" size="sm" disabled={change.isPending}
                  aria-label={t('conversation.addMemberNamed', { name: person.name || person.user_id })}
                  onClick={() => change.mutate({ user_id: person.user_id, add: true })}>{t('mention.addUser')}</Button>
              </li>)}
            </ul> : <p className="text-sm text-muted-foreground">{t('conversation.noMemberCandidates')}</p>}
          </>}
      </section>}
    </DialogContent>
  </Dialog>;
}

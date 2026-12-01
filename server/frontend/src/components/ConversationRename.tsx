import { useState } from 'react';
import { Dialog, DialogClose, DialogContent, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Pencil } from 'lucide-react';
import { ErrorState } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import type { Conversation } from '@/lib/types';
import { useRenameConversation } from '@/services/conversations';

export function ConversationRename({ conversation }: { conversation: Conversation }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState('');
  const rename = useRenameConversation(conversation.id);
  const name = title.trim();
  const canSave = !!name && name !== conversation.title && !rename.isPending;
  const label = t('conversation.rename');

  return <Dialog open={open} onOpenChange={next => {
    if (rename.isPending) return;
    if (next) { setTitle(conversation.title); rename.reset(); }
    setOpen(next);
  }}>
    <DialogTrigger render={<Button variant="ghost" size="icon" className="text-muted-foreground" aria-label={label} title={label} />}>
      <Pencil />
    </DialogTrigger>
    <DialogContent showCloseButton={false} className="sm:max-w-md" aria-describedby={undefined}>
      <DialogTitle className="font-semibold">{label}</DialogTitle>
      <form className="grid gap-4" onSubmit={event => { event.preventDefault(); if (canSave) rename.mutate(name, { onSuccess: () => setOpen(false) }); }}>
        <label className="grid gap-1.5 text-sm">
          {t('conversation.name')}
          <Input required value={title} onChange={event => setTitle(event.target.value)} disabled={rename.isPending} />
        </label>
        {rename.isError && <ErrorState error={rename.error} />}
        <div className="flex justify-end gap-2">
          <DialogClose render={<Button type="button" variant="outline" disabled={rename.isPending} />}>{t('common.cancel')}</DialogClose>
          <Button type="submit" disabled={!canSave}>{t('common.save')}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}

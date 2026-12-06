import { useRef, useState } from 'react';
import { Menu } from '@base-ui/react/menu';
import { ChevronDown, CircleCheck, Pencil, RotateCcw, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Dialog, DialogClose, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { ErrorState } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useT } from '@/lib/i18n';
import type { Conversation } from '@/lib/types';
import { useCanManageConversation, useDeleteConversation, useRenameConversation, useSetConversationResolved } from '@/services/conversations';

export function useConversationActions(id: string, conversation?: Conversation) {
  const t = useT();
  const resolve = useSetConversationResolved(id);
  const remove = useDeleteConversation();
  const settled = conversation?.status === 'idle' || conversation?.status === 'resolved';
  const closed = (conversation?.issue_id ? conversation.issue_status === 'closed' : conversation?.status === 'resolved');
  const statusLabel = closed ? t(conversation?.issue_id ? 'issue.reopen' : 'conversation.reopen')
    : t(conversation?.issue_id ? 'issue.close' : 'conversation.resolve');
  const deleteText = t(conversation?.mode === 'collaborative' ? 'nest.deleteTree' : 'conversation.deleteText');
  return { closed, settled, statusLabel, deleteText, resolve, remove };
}

const menuItem = 'flex min-h-9 cursor-default items-center gap-2 rounded-lg px-2.5 text-sm outline-none data-highlighted:bg-accent data-disabled:opacity-50 [&>svg]:size-4';

export function ConversationTitle({ conversation, onDeleted }: { conversation: Conversation; onDeleted: () => void }) {
  const t = useT();
  const [dialog, setDialog] = useState<'rename' | 'delete' | null>(null);
  const [title, setTitle] = useState('');
  const trigger = useRef<HTMLButtonElement>(null);
  const canManage = useCanManageConversation(conversation);
  const rename = useRenameConversation(conversation.id);
  const { closed, settled, statusLabel, deleteText, resolve, remove } = useConversationActions(conversation.id, conversation);
  const name = title.trim();
  const canSave = !!name && name !== conversation.title && !rename.isPending;
  const label = t('conversation.rename');
  if (!canManage) return <span className="min-w-0 truncate text-base leading-6 font-semibold">{conversation.title || t('nav.explore')}</span>;

  return <>
    <Menu.Root modal={false}>
      <Menu.Trigger ref={trigger} render={<Button variant="ghost" size="sm" className="min-w-0 max-w-full shrink justify-start gap-1.5 px-2 text-base leading-6 font-semibold data-popup-open:bg-accent" />}>
        <span className="truncate">{conversation.title || t('nav.explore')}</span>
        <ChevronDown className="shrink-0 text-muted-foreground" />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Positioner align="start" sideOffset={6} className="z-50">
          <Menu.Popup className="min-w-44 rounded-xl bg-popover p-1 text-popover-foreground shadow-(--floating-shadow) ring-1 ring-foreground/10 outline-none">
            <Menu.Item className={menuItem} onClick={() => {
              setTitle(conversation.title);
              rename.reset();
              setDialog('rename');
            }}><Pencil />{label}</Menu.Item>
            {(settled || closed) && <Menu.Item className={menuItem} disabled={resolve.isPending}
              onClick={() => resolve.mutate(!closed, { onError: error => toast.error(error.message) })}>
              {closed ? <RotateCcw /> : <CircleCheck />}{statusLabel}
            </Menu.Item>}
            {settled && <Menu.Item className={menuItem + ' text-destructive'} onClick={() => {
              remove.reset();
              setDialog('delete');
            }}><Trash2 />{t('conversation.delete')}</Menu.Item>}
          </Menu.Popup>
        </Menu.Positioner>
      </Menu.Portal>
    </Menu.Root>
    <Dialog open={dialog === 'rename'} onOpenChange={next => { if (!next && !rename.isPending) setDialog(null); }}>
      <DialogContent finalFocus={trigger} showCloseButton={false} className="sm:max-w-md" aria-describedby={undefined}>
        <DialogTitle className="font-semibold">{label}</DialogTitle>
        <form className="grid gap-4" onSubmit={event => { event.preventDefault(); if (canSave) rename.mutate(name, { onSuccess: () => setDialog(null) }); }}>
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
    </Dialog>
    <AlertDialog open={dialog === 'delete'} onOpenChange={next => { if (!next && !remove.isPending) setDialog(null); }}>
      <AlertDialogContent finalFocus={trigger}>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('conversation.deleteTitle')}</AlertDialogTitle>
          <AlertDialogDescription>{deleteText}</AlertDialogDescription>
        </AlertDialogHeader>
        {remove.isError && <ErrorState error={remove.error} />}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={remove.isPending}>{t('common.cancel')}</AlertDialogCancel>
          <Button variant="destructive" disabled={remove.isPending}
            onClick={() => remove.mutate(conversation, { onSuccess: onDeleted })}>{t('common.delete')}</Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  </>;
}

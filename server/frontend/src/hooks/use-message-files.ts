import { useRef, useState } from 'react';
import { toast } from 'sonner';
import { useQueryClient } from '@tanstack/react-query';
import { currentUserKey, queryClient as sessionClient } from '@/lib/query';
import { currentWorkspaceID } from '@/lib/workspace';
import { invalidateAttachmentList, uploadAttachment } from '@/services/attachments';
import { useT } from '@/lib/i18n';
import type { Attachment, User } from '@/lib/types';

export interface DraftFile { key: string; file?: File; attachment?: Attachment; progress?: number }
export function useMessageFiles() {
  const queryClient = useQueryClient();
  const workspace = currentWorkspaceID();
  const user = sessionClient.getQueryData<User | null>(currentUserKey)?.id;
  const ensureActive = () => {
    if (workspace !== currentWorkspaceID() || user !== sessionClient.getQueryData<User | null>(currentUserKey)?.id) {
      throw new Error('Workspace or signed-in account changed');
    }
  };
  const t = useT();
  const [files, setFiles] = useState<DraftFile[]>([]);
  const uploaded = useRef(new Map<string, Attachment>());
  const nextKey = useRef(0);
  const addFiles = (incoming: File[]) => {
    if (files.length + incoming.length > 64) { toast.error(t('attachment.limit')); return; }
    // Draft keys are local UI identities, not persisted attachment IDs.
    const additions = incoming.map(file => ({ key: `draft-${nextKey.current++}`, file }));
    setFiles(current => [...current, ...additions]);
  };
  const addExisting = (attachment: Attachment) => {
    if (files.some(item => item.attachment?.id === attachment.id)) return;
    if (files.length >= 64) { toast.error(t('attachment.limit')); return; }
    setFiles(current => [...current, { key: attachment.id, attachment }]);
  };
  const remove = (key: string) => setFiles(current => current.filter(item => item.key !== key));
  const clear = () => { setFiles([]); uploaded.current.clear(); };
  const upload = async (conversation: string) => {
    const ids: string[] = [];
    try {
      for (const item of files) {
        let attachment = item.attachment || uploaded.current.get(item.key);
        if (!attachment && item.file) {
          ensureActive();
          attachment = await uploadAttachment(conversation, item.file, progress => setFiles(current => current.map(file => file.key === item.key ? { ...file, progress } : file)), workspace);
          uploaded.current.set(item.key, attachment);
        }
        if (attachment) ids.push(attachment.id);
      }
      return ids;
    } finally { invalidateAttachmentList(queryClient, conversation); }
  };
  return { ensureActive, files, addFiles, addExisting, remove, clear, upload };
}

import { useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { useInbox } from '@/services/conversations';

export function UnreadDot({ className, label }: { className?: string; label?: string }) {
  const t = useT();
  const text = label ?? t('conversation.unread');
  return <span title={text} className={cn('size-2 shrink-0 rounded-full bg-destructive', className)}>
    <span className="sr-only">{text}</span>
  </span>;
}

export function InboxIndicator() {
  const inbox = useInbox();
  return inbox.data?.some(entry => entry.unread)
    ? <UnreadDot className="absolute top-1 left-1/2 ml-1.5" />
    : null;
}

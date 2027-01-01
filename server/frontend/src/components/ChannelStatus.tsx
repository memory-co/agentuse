import { useLocale } from '@/lib/i18n';
import { StatusBadge } from './Shared';

export function ChannelStatus({ state }: { state: string }) {
  const zh = useLocale() === 'zh';
  const states: Record<string, string> = zh
    ? { disabled: '未启用', invalid: '请检查配置和凭据', connecting: '连接中', connected: '已连接', retrying: '连接失败，重试中', sync_error: '同步失败', name_unavailable: '无法读取群名，请检查权限' }
    : { disabled: 'Disabled', invalid: 'Check configuration and credentials', connecting: 'Connecting', connected: 'Connected', retrying: 'Reconnecting', sync_error: 'Sync failed', name_unavailable: 'Cannot read group name. Check permissions.' };
  return <StatusBadge tone={state === 'connected' ? 'ok' : state === 'disabled' || state === 'connecting' ? 'muted' : 'warn'}>
    {states[state] ?? state}
  </StatusBadge>;
}

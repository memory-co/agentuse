import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, Pencil, Plus, Radio, Trash2, X } from 'lucide-react';
import { getResource, writeResource, type Resource } from '@/api/client';
import { ChannelStatus } from '@/components/ChannelStatus';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { useLocale, useT } from '@/lib/i18n';
import { nodeHref, useWorkspaceID } from '@/lib/workspace';

type Rule = {
  action: 'include' | 'exclude';
  field: 'chat_name' | 'chat_id' | 'chat_type';
  operator: 'eq' | 'starts_with' | 'ends_with' | 'contains';
  value: string;
};
type Channel = Resource<{
  platform: 'dingtalk' | 'feishu';
  config: { appId: string };
  enabled: boolean;
  syncRules: Rule[];
}, { state: string; nodeRef: string; phase: string }> & { metadata: { resourceVersion: string } };

const root = '/api/channels';
const path = (channel: Channel) => root + '/' + encodeURIComponent(channel.metadata.name);
const select = 'h-9 min-w-0 w-full rounded-lg border bg-background px-2';
const newRule = (): Rule => ({ action: 'include', field: 'chat_name', operator: 'starts_with', value: '' });

export function Channels({ selected }: { selected?: string }) {
  const client = useQueryClient();
  const active = useRef<HTMLDivElement>(null);
  const zh = useLocale() === 'zh';
  const t = useT();
  const [editing, edit] = useState<Channel | null>();
  const [error, setError] = useState<Error>();
  const [busy, setBusy] = useState(false);
  const list = useQuery({
    queryKey: ['channels', useWorkspaceID()],
    queryFn: async ({ signal }) => (await getResource<{ items: Channel[] }>(root, signal)).items,
    refetchInterval: query => query.state.data?.some(row => row.status.phase === 'Pending') ? 2000
      : query.state.data?.some(row => row.spec.enabled) ? 10000 : false,
  });
  useEffect(() => { active.current?.scrollIntoView({ block: 'nearest' }); }, [selected, list.isSuccess]);
  const phases: Record<string, string> = zh ? { Running: '运行中', Stopped: '已停止', Pending: '处理中', Failed: '启动失败' } : {};
  const add = zh ? '添加渠道' : 'Add channel';
  const open = (v?: Channel | null) => { setError(undefined); edit(v); };
  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(undefined);
    try { await action(); edit(undefined); await Promise.all([list.refetch(), client.invalidateQueries({ queryKey: ['nodes'] })]); }
    catch (e) { setError(e as Error); }
    finally { setBusy(false); }
  }
  return <section className="mx-auto max-w-3xl space-y-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="min-w-0 flex-1 basis-56 text-muted-foreground">
        {zh ? '将钉钉、飞书群聊中的新消息同步到探索。每个群对应一个会话。' : 'Sync new DingTalk and Feishu group messages to Explore. Each group has its own conversation.'}
      </p>
      <Button onClick={() => open(null)} disabled={busy}><Plus />{add}</Button>
    </div>
    {list.isPending && <Loading />}
    {list.error && <ErrorState error={list.error} />}
    {error && editing === undefined && <ErrorState error={error} />}
    {list.data && <div className="divide-y rounded-xl border bg-card">
      {!list.data.length && <div className="flex flex-col items-center gap-3 px-4 py-12 text-muted-foreground">
        <Radio className="size-6" /><p>{zh ? '尚未添加聊天渠道' : 'No chat channels yet'}</p>
      </div>}
      {list.data.map(c => {
        const name = c.metadata.name;
        const state = c.status.state;
        const platform = c.spec.platform === 'dingtalk' ? (zh ? '钉钉' : 'DingTalk') : (zh ? '飞书' : 'Feishu');
        return <div key={c.metadata.uid} ref={selected === name ? active : undefined}
          className={'flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl px-4 py-3' + (selected === name ? ' bg-accent' : '')}>
          <div className="min-w-0 flex-1 basis-40">
            <h3 className="truncate">{name}</h3>
            <p className="truncate text-muted-foreground">{platform} · {c.spec.syncRules.length} {zh ? '条规则' : c.spec.syncRules.length === 1 ? 'rule' : 'rules'}</p>
          </div>
          <a className="inline-flex items-center gap-1 rounded-md px-2 py-1 hover:bg-muted" title={c.status.nodeRef}
            href={nodeHref({ id: c.status.nodeRef, viewKey: '' })}>
            {zh ? '进程' : 'Process'} · {phases[c.status.phase] ?? c.status.phase}<ArrowUpRight className="size-4" />
          </a>
          <ChannelStatus state={state} />
          <div className="flex gap-1">
            <Button size="icon-sm" variant="ghost" aria-label={t('common.edit') + ' ' + name} disabled={busy} onClick={() => open(c)}><Pencil /></Button>
            <Confirm title={t('common.delete') + ' ' + name + '?'} action={t('common.delete')}
              description={zh ? '停止同步并移除凭据，已同步的会话和消息会保留。' : 'Stops syncing and removes the credentials. Existing conversations and messages are kept.'}
              onConfirm={() => run(() => writeResource(path(c), 'DELETE', { preconditions: { uid: c.metadata.uid } }))}>
              <Button size="icon-sm" variant="ghost" className="text-destructive" disabled={busy} aria-label={t('common.delete') + ' ' + name}><Trash2 /></Button>
            </Confirm>
          </div>
        </div>;
      })}
    </div>}
    {editing !== undefined && <Dialog open onOpenChange={v => { if (!busy && !v) open(); }}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{editing ? t('common.edit') + ' · ' + editing.metadata.name : add}</DialogTitle></DialogHeader>
        <ChannelForm channel={editing} busy={busy} close={() => open()} run={run} />
        {error && <ErrorState error={error} />}
      </DialogContent>
    </Dialog>}
  </section>;
}

function ChannelForm({ channel, busy, close, run }: {
  channel: Channel | null; busy: boolean; close: () => void; run: (action: () => Promise<void>) => void;
}) {
  const t = useT();
  const zh = useLocale() === 'zh';
  const [platform, setPlatform] = useState(channel?.spec.platform ?? 'feishu');
  const [rules, setRules] = useState<Rule[]>(channel?.spec.syncRules ?? [newRule()]);
  const [enabled, setEnabled] = useState(channel?.spec.enabled ?? false);
  const hasInclude = rules.some(rule => rule.action === 'include');
  const ops = zh ? { eq: '等于', starts_with: '开头是', ends_with: '结尾是', contains: '包含' }
    : { eq: 'Equals', starts_with: 'Starts with', ends_with: 'Ends with', contains: 'Contains' };
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const value = (key: string) => String(form.get(key) ?? '').trim();
    const appSecret = value('secret');
    run(() => writeResource(channel ? path(channel) : root, channel ? 'PUT' : 'POST', {
      apiVersion: 'agentuse.net/v1', kind: 'Channel',
      metadata: { name: channel?.metadata.name ?? value('name'), resourceVersion: channel?.metadata.resourceVersion },
      spec: { platform, enabled, syncRules: rules, config: { appId: channel?.spec.config.appId ?? value('appId') },
        credentials: appSecret ? { appSecret } : undefined },
    }));
  }
  return <form autoComplete="off" onSubmit={submit}>
    <fieldset disabled={busy} className="grid min-w-0 gap-3 sm:gap-4">
      <div className="grid grid-cols-2 gap-3 [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1.5">
        <label>{zh ? '渠道名称' : 'Channel name'}
          <Input name="name" defaultValue={channel?.metadata.name} disabled={!!channel} required maxLength={63}
            pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" placeholder="team-chat" />
        </label>
        <label>{zh ? '平台' : 'Platform'}
          <select className={select} disabled={!!channel} value={platform} onChange={e => setPlatform(e.target.value as Channel['spec']['platform'])}>
            <option value="feishu">{zh ? '飞书' : 'Feishu'}</option><option value="dingtalk">{zh ? '钉钉' : 'DingTalk'}</option>
          </select>
        </label>
        <label className="max-sm:col-span-2">{platform === 'feishu' ? 'App ID' : 'AppKey'}
          <Input name="appId" defaultValue={channel?.spec.config.appId} disabled={!!channel} maxLength={128} required />
        </label>
        <label className="max-sm:col-span-2">App Secret
          <Input name="secret" autoComplete="new-password" type="password" required={!channel}
            placeholder={channel ? (zh ? '留空保留原密钥' : 'Leave blank to keep current secret') : undefined} />
        </label>
      </div>
      <p className="text-muted-foreground">{platform === 'feishu'
        ? (zh ? '在飞书自建应用中启用机器人，用长连接订阅「接收消息」。按群名筛选需要读取群信息的权限。' : 'Enable the Feishu bot and subscribe to Receive message over WebSocket. Name rules require read access to group details.')
        : (zh ? '在钉钉应用中启用机器人，接收模式选择 Stream。群内只有 @ 机器人的消息会送达。' : 'Enable the DingTalk bot in Stream mode. Only group messages mentioning it are delivered.')}</p>
      <div className="grid min-w-0 gap-2 border-t pt-4">
        <div className="flex items-center justify-between">
          <h3>{zh ? '同步规则' : 'Sync rules'}</h3>
          <Button type="button" variant="outline" size="sm" disabled={rules.length >= 100} onClick={() => setRules([...rules, newRule()])}>
            <Plus />{zh ? '添加规则' : 'Add rule'}
          </Button>
        </div>
        <p className="text-muted-foreground">{zh ? '命中任一包含规则即可同步，排除规则优先。没有规则时不同步。' : 'Any inclusion matches. Exclusions win. No rules means no messages.'}</p>
        {rules.map((rule, i) => {
          const update = (patch: Partial<Rule>) => setRules(rules.map((r, j) => i === j ? { ...r, ...patch } : r));
          return <div key={i} className="grid min-w-0 grid-cols-[1fr_1fr_auto] items-center gap-2 sm:grid-cols-[6rem_8rem_7rem_minmax(0,1fr)_auto]">
            <select className={select} aria-label={zh ? '匹配方式' : 'Action'} value={rule.action} onChange={e => update({ action: e.target.value as Rule['action'] })}>
              <option value="include">{zh ? '包含' : 'Include'}</option>
              <option value="exclude">{zh ? '排除' : 'Exclude'}</option>
            </select>
            <select className={select} aria-label={zh ? '匹配字段' : 'Field'} value={rule.field} onChange={e => {
              const field = e.target.value as Rule['field'];
              update({ field, operator: field === 'chat_name' ? 'starts_with' : 'eq', value: field === 'chat_type' ? 'group' : '' });
            }}>
              <option value="chat_name">{zh ? '群名称' : 'Group name'}</option>
              <option value="chat_id">{zh ? '群 ID' : 'Group ID'}</option>
              <option value="chat_type">{zh ? '所有群聊' : 'All groups'}</option>
            </select>
            {rule.field !== 'chat_type' && <>
              <select className={select + ' max-sm:row-start-2'} aria-label={zh ? '运算符' : 'Operator'} value={rule.operator} onChange={e => update({ operator: e.target.value as Rule['operator'] })}>
                {Object.entries(ops).map(([key, text]) => <option key={key} value={key}>{text}</option>)}
              </select>
              <Input className="max-sm:col-span-2 max-sm:row-start-2" aria-label={zh ? '匹配值' : 'Value'} required value={rule.value} onChange={e => update({ value: e.target.value })} />
            </>}
            <Button type="button" variant="ghost" size="icon-sm" className="col-start-3 row-start-1 text-muted-foreground sm:col-start-5"
              aria-label={zh ? '移除规则' : 'Remove rule'} onClick={() => setRules(rules.filter((_, j) => j !== i))}><X /></Button>
          </div>;
        })}
        {!!rules.length && !hasInclude && <p role="alert" className="text-destructive">{zh ? '请至少设置一条包含规则。' : 'Add at least one inclusion.'}</p>}
      </div>
      <div className="grid gap-1.5 border-t pt-4">
        {channel ? <p>{zh ? '请在节点中管理启停。保存配置会重启运行中的进程。' : 'Manage the process in Nodes. Saving restarts it if it is running.'}</p>
          : <label className="flex items-center gap-2"><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} />{zh ? '创建后启动同步' : 'Start syncing on creation'}</label>}
        <p className="text-muted-foreground">{zh ? '同步的文本对空间内所有成员可见。仅接收消息，不会自动执行任务或回复群聊。' : 'All namespace members can read synced text. This never starts tasks or posts replies to groups.'}</p>
      </div>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={close}>{t('common.cancel')}</Button>
        <Button type="submit" disabled={rules.length > 0 && !hasInclude || rules.some(r => !r.value.trim())}>{t('common.save')}</Button>
      </div>
    </fieldset>
  </form>;
}

import { useId, useState } from 'react';
import { CircleCheck, CircleHelp } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Confirm, ErrorState } from '@/components/Shared';
import type { Question } from '@/lib/types';
import { fmtTime } from '@/lib/utils';
import { workspaceHref } from '@/lib/workspace';
import { useT } from '@/lib/i18n';
import type { ConversationScope } from '@/services/conversations';
import { useAnswerRunRequest, useCancelRun } from '@/services/runs';

function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

function questionItems(value: unknown) {
  if (!Array.isArray(value)) return [];
  return value.flatMap(raw => {
    const { id, text, multiple, options } = record(raw);
    if (typeof id !== 'string' || typeof text !== 'string') return [];
    const choices = Array.isArray(options) ? options.flatMap(option => {
      const { label, description } = record(option);
      return typeof label === 'string' && label ? [{ label, description: typeof description === 'string' ? description : '' }] : [];
    }) : [];
    return [{ id, text, multiple: multiple === true, choices }];
  });
}

type Selection = { labels: string[]; text: string };

export function DecisionCard({ q, conversation, canManage, agentName, workspaceId }: {
  q: Question; conversation: ConversationScope; canManage: boolean; agentName?: string; workspaceId?: string;
}) {
  const t = useT();
  const group = useId();
  const child = conversation.id !== q.conversation_id;
  const target = child ? { ...conversation, id: q.conversation_id, parent_conversation_id: conversation.id } : conversation;
  const cancel = useCancelRun(target, q.run_id, workspaceId);
  const reply = useAnswerRunRequest(target, q.run_id, q.request_id, workspaceId);
  const [choices, setChoices] = useState<Map<string, Selection>>(() => new Map());
  const selection = (id: string) => choices.get(id) ?? { labels: [], text: '' };
  const update = (id: string, next: Selection) => setChoices(previous => new Map(previous).set(id, next));
  const payload = record(q.payload);
  const items = questionItems(payload.questions);
  const values = items.map(item => {
    const { labels, text } = selection(item.id);
    return [...labels, ...(text.trim() ? [text.trim()] : [])];
  });
  const complete = items.length > 0 && values.every(row => row.length > 0);
  const busy = cancel.isPending || reply.isPending || q.state === 'submitting';
  const active = q.state === 'pending' || q.state === 'submitting';
  const answer = q.answer ?? payload.answer;
  const Icon = q.state === 'replied' ? CircleCheck : CircleHelp;
  return <section className="grid min-w-0 gap-3 rounded-xl border bg-background p-4 wrap-anywhere" data-decision={q.request_id}>
    <header className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <Icon className="size-4" />
      <strong className="text-foreground">{t(`decision.${q.state}`)}</strong>
      <span>{agentName || q.agent_id}</span>
      {child && <a className="ui-link" href={workspaceHref(`/conversations/${encodeURIComponent(q.conversation_id)}`)}>{t('decision.child')}</a>}
      <span className="ml-auto">{fmtTime(q.answered_at ?? q.created_at)}</span>
    </header>
    {q.deferred && active && <p className="text-sm text-muted-foreground">{t('decision.deferred')}</p>}
    {!q.deferred && typeof payload.message === 'string' && <p className="whitespace-pre-wrap">{payload.message}</p>}
    {!active || !canManage ? <div className="grid gap-2 text-muted-foreground">
      {items.map(item => {
        const value = record(answer)[item.id];
        return <div key={item.id}><p>{item.text}</p><p className="font-medium text-foreground">{Array.isArray(value) ? value.join(' · ') : String(value ?? '')}</p></div>;
      })}
      {typeof answer === 'string' && <span>{answer === 'allow' ? t('decision.allow') : answer === 'deny' ? t('decision.deny') : answer}</span>}
      {q.answered_by && <span>{q.answered_by}</span>}
      {q.state === 'pending' && <span>{t('decision.readonly')}</span>}
    </div> : payload.kind === 'permission' ? <div className="flex gap-2">
      <Button size="sm" disabled={busy} onClick={() => reply.mutate('allow')}>{t('decision.allow')}</Button>
      <Button size="sm" variant="outline" disabled={busy} onClick={() => reply.mutate('deny')}>{t('decision.deny')}</Button>
    </div> : <form className="grid gap-4" onSubmit={event => {
      event.preventDefault();
      if (!busy && complete) reply.mutate(Object.fromEntries(items.map((item, index) =>
        [item.id, item.multiple ? values[index] : values[index][0]])));
    }}>
      {items.map((item, index) => {
        const current = selection(item.id);
        const submitted = record(answer)[item.id];
        const labels = q.state === 'submitting' ? [submitted].flat() : current.labels;
        return <fieldset key={item.id} disabled={busy} className="grid min-w-0 gap-2">
          <legend className="mb-2 font-medium">
            {items.length > 1 && `${index + 1}. `}{item.text}
            {item.multiple && <span className="ml-2 text-xs text-muted-foreground">{t('decision.multi')}</span>}
          </legend>
          {item.choices.map(({ label, description }) => <label key={label}
            className="flex cursor-pointer items-start gap-2 rounded-lg border p-2.5 hover:bg-accent/50 has-checked:border-foreground/40 has-checked:bg-muted/50">
            <input type={item.multiple ? 'checkbox' : 'radio'} name={`${group}-${index}`}
              className="mt-1 shrink-0 accent-current" checked={labels.includes(label)}
              onChange={e => update(item.id, item.multiple ? { ...current, labels: e.target.checked
                ? [...current.labels, label] : current.labels.filter(value => value !== label) } : { labels: [label], text: '' })} />
            <span>{label}{description && <span className="block text-xs text-muted-foreground">{description}</span>}</span>
          </label>)}
          <Input aria-label={item.text} placeholder={t(item.choices.length ? 'decision.other' : 'decision.input')}
            value={q.state === 'submitting' ? labels.filter(v => !item.choices.some(o => o.label === v)).join(' · ') : current.text}
            onChange={e => update(item.id, { labels: item.multiple ? current.labels : [], text: e.target.value })} />
        </fieldset>;
      })}
      <div className="flex flex-wrap items-center justify-end gap-3">
        {q.deferred && <Confirm title={t('decision.cancelConfirm')} action={t('decision.cancel')} onConfirm={() => cancel.mutate()}>
          <Button type="button" variant="ghost" disabled={busy} size="sm" className="mr-auto">{t('decision.cancel')}</Button>
        </Confirm>}
        {items.length > 1 && <span className="text-xs tabular-nums text-muted-foreground">{values.filter(v => v.length).length} / {items.length}</span>}
        <Button type="submit" size="sm" disabled={busy || !complete}>{t(q.deferred ? 'decision.resume' : 'decision.submit')}</Button>
      </div>
    </form>}
    {q.delivery_error && <p className="text-destructive">{q.delivery_error}</p>}
    {cancel.isError && <ErrorState error={cancel.error} />}
    {reply.isError && <ErrorState error={reply.error} />}
  </section>;
}

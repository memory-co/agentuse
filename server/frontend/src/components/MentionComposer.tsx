import { MarkdownEditor } from '@/components/MarkdownEditor';
import { AgentAvatar } from '@/components/AgentAvatar';
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { ArrowUp, Paperclip } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { Popover } from '@base-ui/react/popover';
import { commentAgentIds, commentMention, editDraft, insertMention, mentionQuery, recipients, replyDraft, type MentionDraft, type Recipient } from '@/lib/mentions';
import { useT } from '@/lib/i18n';
import { DraftFiles } from '@/components/MessageFiles';
import type { DraftFile } from '@/hooks/use-message-files';
import type { Agent } from '@/lib/types';
import type { ConversationPerson } from '@/services/conversations';

export function MentionComposer({ agents, users = [], busy, onSend, initialTargets = [], placeholder, children, allowAgents = true, comment = false, files = [], onFiles, onRemoveFile }: {
  agents: Agent[]; users?: ConversationPerson[]; busy?: boolean; onSend: (text: string, toAgentIds: string[], toUserIds: string[]) => Promise<unknown>;
  files?: DraftFile[]; onFiles?: (files: File[]) => void; onRemoveFile?: (key: string) => void;
  initialTargets?: string[]; placeholder: string; children?: ReactNode; allowAgents?: boolean; comment?: boolean;
}) {
  const t = useT();
  const [edited, setEdited] = useState<(MentionDraft & { plain?: string }) | null>(null);
  const [lastSent, setLastSent] = useState<string[]>();
  const draft = edited ?? replyDraft(allowAgents ? lastSent ?? initialTargets : []);
  const { text } = draft;
  const [range, setRange] = useState<ReturnType<typeof mentionQuery>>(null);
  const [cursor, setCursor] = useState(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const commentAnchor = useRef<HTMLDivElement>(null);
  const insertAgent = useRef<(id: string) => void>();
  const caret = useRef<number | null>(null);
  const listId = useId();
  const targets = comment && allowAgents
    ? { agents: commentAgentIds(edited?.plain ?? text, agents), users: [] }
    : recipients(draft);
  const options: Recipient[] = range ? [
    ...users.map(u => ({ kind: 'user' as const, id: u.user_id, name: u.name })),
    ...(allowAgents ? agents.map(a => ({ kind: 'agent' as const, id: a.id, name: a.name, avatar: a.avatar })) : []),
  ].filter(person => (person.kind === 'user' || targets.agents.length < 8 || targets.agents.includes(person.id))
    && `${person.name} ${person.id}`.toLowerCase().includes(range.query)) : [];
  const heading = t(users.length ? 'mention.members' : 'nav.rail.agents');
  const active = cursor < options.length ? cursor : 0;
  const optionId = `${listId}-${active}`;
  useLayoutEffect(() => {
    if (caret.current !== null) {
      textarea.current?.focus();
      textarea.current?.setSelectionRange(caret.current, caret.current);
      caret.current = null;
    }
  }, [edited]);
  useLayoutEffect(() => {
    if (range) document.getElementById(optionId)?.scrollIntoView({ block: 'nearest' });
  }, [range, optionId]);

  const pick = (person: Recipient) => {
    if (!range) return;
    if (comment) {
      if (textarea.current) {
        const token = commentMention(text, range.start, person.id);
        caret.current = range.start + token.length;
        setEdited({ text: text.slice(0, range.start) + token + text.slice(range.end), mentions: [] });
      } else {
        insertAgent.current?.(person.id);
      }
    } else {
      const next = insertMention(draft, range, person);
      caret.current = range.end + next.text.length - text.length;
      setEdited(next);
    }
    setRange(null);
  };
  const canSend = !busy && (!!files.length || (!!edited && !!text.trim()));
  const submit = () => {
    if (!canSend) return;
    setRange(null);
    const toAgents = allowAgents ? targets.agents : [];
    void onSend(text, toAgents, targets.users).then(() => {
      if (!comment) setLastSent(toAgents);
      setEdited(null);
    }, () => undefined);
  };
  function handleKeyDown(e: React.KeyboardEvent<HTMLElement>) {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (range) {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setRange(null); return; }
      if (options.length && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
        e.preventDefault();
        setCursor((active + (e.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length);
        return;
      }
      if (!e.shiftKey && (e.key === 'Enter' || (e.key === 'Tab' && options.length))) {
        e.preventDefault();
        if (options.length) pick(options[active]);
        else setRange(null);
        return;
      }
    }
    if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); submit(); }
  }
  const plainInput = <Textarea ref={textarea} value={text} disabled={busy} aria-label={placeholder} placeholder={placeholder} enterKeyHint="send"
      className="max-h-60 min-h-[44px] field-sizing-fixed resize-none border-0 bg-transparent p-2 leading-6 shadow-none focus-visible:ring-0 dark:bg-transparent"
      onPaste={event => {
        if (busy || !onFiles) return;
        const images = Array.from(event.clipboardData.files).filter(file => file.type.startsWith('image/'));
        if (!images.length) return;
        event.preventDefault();
        onFiles(images);
      }}
      aria-autocomplete="list" aria-controls={range ? listId : undefined}
      aria-activedescendant={range && options.length ? optionId : undefined}
      onChange={e => {
        const { value, selectionStart } = e.currentTarget;
        // A new @ in an untouched reply replaces the suggested recipients.
        const replace = !edited && text && value.length === text.length + 1 && value[selectionStart - 1] === '@';
        const next = replace ? '@' : value;
        const end = replace ? 1 : selectionStart;
        if (replace) caret.current = end;
        setEdited(editDraft(draft, next, end));
        setRange(allowAgents || users.length ? mentionQuery(next, end) : null);
        setCursor(0);
      }}
      onSelect={e => {
        if (range && (e.currentTarget.selectionStart !== range.end || e.currentTarget.selectionEnd !== range.end)) setRange(null);
      }}
      onKeyDown={handleKeyDown} />;
  return <form className="relative min-w-0 rounded-xl bg-card p-2.5 shadow-xs ring-1 ring-input/75 transition-shadow focus-within:ring-ring/60 sm:p-3" onSubmit={e => { e.preventDefault(); submit(); }}>
    <DraftFiles files={files} busy={busy} onRemove={onRemoveFile ?? (() => undefined)} />
    {comment ? <div ref={commentAnchor}>
      <MarkdownEditor compact label={placeholder} placeholder={placeholder} value={text} disabled={busy}
        fallback={plainInput}
        onChange={(text, plain) => setEdited({ text, plain, mentions: [] })}
        onMention={(next, insert) => {
          insertAgent.current = insert;
          setRange(allowAgents ? next : null);
          setCursor(0);
        }}
        onKeyDown={handleKeyDown} />
    </div> : plainInput}
    <Popover.Root open={!!range && !busy} onOpenChange={open => { if (!open) setRange(null); }}>
      <Popover.Portal>
        <Popover.Positioner anchor={comment ? commentAnchor : textarea} side="top" align="start" sideOffset={6} className="z-50">
          <Popover.Popup initialFocus={false} finalFocus={false} className="w-80 max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-lg"
            onMouseDown={e => e.preventDefault()}>
            <div className="px-4 pt-3 pb-1 text-xs font-medium text-muted-foreground">{heading}</div>
            <div id={listId} role="listbox" aria-label={heading}
              className="max-h-[min(17rem,40dvh,calc(var(--available-height)-2.5rem))] overflow-y-auto overscroll-contain p-1.5">
              {options.map((person, i) => <button key={person.kind + ':' + person.id} type="button" role="option" tabIndex={-1}
                id={`${listId}-${i}`} aria-selected={active === i} onPointerMove={e => { if (e.pointerType === 'mouse') setCursor(i); }}
                onClick={() => pick(person)} className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left aria-selected:bg-muted">
                {person.kind === 'agent' ? <AgentAvatar avatar={person.avatar} /> :
                  <span aria-hidden="true" className="grid size-6 shrink-0 place-items-center rounded-full bg-muted text-xs text-muted-foreground">{Array.from(person.name || person.id)[0]?.toUpperCase()}</span>}
                <span className="min-w-0 flex-1 truncate font-medium" title={person.id}>{person.name || person.id}
                  {person.name && person.name !== person.id && <span className="ml-2 text-xs font-normal text-muted-foreground">{person.id}</span>}
                </span>
                {person.kind === 'agent' && <span className="rounded-full border px-1.5 text-xs">{t('mention.agent')}</span>}
              </button>)}
              {!options.length && <p className="px-2.5 py-2 text-muted-foreground">{t('mention.noMatch')}</p>}
            </div>
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
    <div className="flex items-center justify-end gap-2">
      {children && <div className="mr-auto">{children}</div>}
      {onFiles && <><Button type="button" variant="ghost" size="icon" className="size-8" disabled={busy || files.length >= 64} aria-label={t('attachment.upload')} title={t('attachment.uploadHint')} onClick={() => fileInput.current?.click()}><Paperclip className="size-4" /></Button><input ref={fileInput} type="file" multiple className="hidden" disabled={busy} aria-label={t('attachment.upload')} onChange={event => { const next=Array.from(event.target.files ?? []); event.target.value=''; onFiles(next); }} /></>}
      <Button type="submit" size="icon" className="size-8 rounded-full" disabled={!canSend} aria-label={t(comment ? 'item.postComment' : 'conversation.send')}><ArrowUp /></Button>
    </div>
  </form>;
}

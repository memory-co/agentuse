import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEventHandler, type ReactNode } from 'react';
import { PencilLine, Text } from 'lucide-react';
import { Textarea } from '@/components/ui/textarea';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useLocale, useT } from '@/lib/i18n';
import type { createEditor, MentionHandler } from './markdown/crepe';

let loading: Promise<typeof import('./markdown/crepe')> | undefined;

function loadEditor() {
  return loading ??= import('./markdown/crepe').catch(error => {
    loading = undefined;
    throw error;
  });
}

export function preloadMarkdownEditor() {
  // Only a mounted field reports load failures. A speculative request can be retried.
  void loadEditor().catch(() => {});
}

type Props = {
  value: string;
  onChange: (value: string, plainText?: string) => void;
  label: string;
  placeholder?: string;
  disabled?: boolean;
  compact?: boolean;
  onMention?: MentionHandler;
  onKeyDown?: KeyboardEventHandler<HTMLElement>;
  fallback?: ReactNode;
};

export function MarkdownEditor(props: Props) {
  const { value, label, placeholder, disabled = false, compact = false, onChange } = props;
  const t = useT();
  const locale = useLocale();
  const hint = compact ? placeholder : t('markdown.slashHint');
  const [raw, setRaw] = useState(false);
  const [failed, setFailed] = useState(false);
  const [ready, setReady] = useState(false);
  const host = useRef<HTMLDivElement>(null);
  const pending = useRef<HTMLDivElement>(null);
  const composing = useRef(false);
  const restoreCaret = useRef<number>();
  const latest = useRef(props);
  const active = useRef<ReturnType<typeof createEditor>>();
  const plain = raw || failed;
  function reveal() {
    const editor = active.current;
    if (!editor || composing.current) return;
    const input = pending.current?.querySelector<HTMLTextAreaElement>('textarea:focus');
    // Keep native selections and comment suggestions intact until blur.
    if (input && (input.selectionStart !== input.selectionEnd || (compact && input.value))) return;
    editor.sync(latest.current.value, !!latest.current.disabled);
    // Structured Markdown can have different source and rendered offsets.
    if (input && !editor.canRestoreCaret(input.value)) return;
    restoreCaret.current = input?.selectionStart;
    setReady(true);
  }
  useLayoutEffect(() => {
    latest.current = props;
    if (!ready) return;
    active.current?.sync(value, disabled);
    if (restoreCaret.current !== undefined) {
      active.current?.focusAt(restoreCaret.current);
      restoreCaret.current = undefined;
    }
  });
  useEffect(() => {
    if (plain) return;
    const root = document.createElement('div');
    const container = host.current!;
    container.append(root);
    let disposed = false;
    let editor: ReturnType<typeof createEditor> | undefined;
    async function mount() {
      const { createEditor } = await loadEditor();
      if (disposed) return;
      editor = createEditor(root, {
        value: latest.current.value, label, hint, compact, locale,
        onChange: (next, text) => { if (!disposed && !container.hidden) latest.current.onChange(next, text); },
        onMention: compact ? (range, insert) => { if (!disposed && !container.hidden) latest.current.onMention?.(range, insert); } : undefined,
      });
      await editor.create();
      if (disposed) return;
      active.current = editor;
      reveal();
    }
    void mount().catch(error => {
      if (disposed) return;
      console.error('Could not start the Markdown editor', error);
      setFailed(true);
    });
    return () => {
      disposed = true;
      active.current = undefined;
      setReady(false);
      root.remove();
      void editor?.destroy();
    };
  }, [plain, label, hint, compact, locale]);

  return <div className="grid min-w-0 grid-cols-1 gap-1.5">
    {!compact && <div className="flex flex-wrap items-center justify-between gap-2">
      <span>{label}</span>
      {!failed && <Tabs value={raw ? 'raw' : 'editor'} onValueChange={mode => setRaw(mode === 'raw')}>
        <TabsList aria-label={t('markdown.mode')}>
          <TabsTrigger value="editor" disabled={disabled}><PencilLine />{t('markdown.editor')}</TabsTrigger>
          <TabsTrigger value="raw" disabled={disabled}><Text />{t('markdown.raw')}</TabsTrigger>
        </TabsList>
      </Tabs>}
    </div>}
    {failed && <p role="status" className="text-muted-foreground">{t('markdown.fallback')}</p>}
    {(plain || !ready) && <div ref={pending} onBlur={reveal}
      onCompositionStart={() => { composing.current = true; }}
      onCompositionEnd={() => { composing.current = false; queueMicrotask(reveal); }}>
      {props.fallback ?? <Textarea rows={6} className={plain ? 'min-h-36 font-mono' : 'min-h-36 resize-none py-3.5 pl-9 pr-4 leading-normal'}
        aria-label={label} placeholder={plain ? placeholder : hint} value={value} disabled={disabled}
        onChange={e => onChange(e.target.value)} onKeyDown={props.onKeyDown} />}
    </div>}
    {!plain && <div ref={host} hidden={!ready} className={compact
        ? 'markdown-editor compact min-h-12'
        : 'markdown-editor min-h-36 rounded-lg border border-input focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50'}
        aria-disabled={disabled} onKeyDownCapture={event => {
          if (!(event.target as HTMLElement).matches('.ProseMirror')) return;
          props.onKeyDown?.(event);
          if (event.defaultPrevented) event.stopPropagation();
        }} />}
  </div>;
}

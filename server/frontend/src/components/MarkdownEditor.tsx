import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEventHandler } from 'react';
import { PencilLine, Text } from 'lucide-react';
import { Textarea } from '@/components/ui/textarea';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useLocale, useT } from '@/lib/i18n';
import type { createEditor, MentionHandler } from './markdown/crepe';

type Props = {
  value: string;
  onChange: (value: string, plainText?: string) => void;
  label: string;
  placeholder?: string;
  disabled?: boolean;
  compact?: boolean;
  onMention?: MentionHandler;
  onKeyDown?: KeyboardEventHandler<HTMLElement>;
  onLoadError?: () => void;
};

export function MarkdownEditor(props: Props) {
  const { value, label, placeholder, disabled = false, compact = false, onChange } = props;
  const t = useT();
  const locale = useLocale();
  const [raw, setRaw] = useState(false);
  const [failed, setFailed] = useState(false);
  const host = useRef<HTMLDivElement>(null);
  const latest = useRef(props);
  const active = useRef<ReturnType<typeof createEditor>>();
  const plain = raw || failed;
  useLayoutEffect(() => {
    latest.current = props;
    active.current?.sync(value, disabled);
  });
  useEffect(() => {
    if (plain) return;
    const root = document.createElement('div');
    const container = host.current!;
    container.append(root);
    container.setAttribute('aria-busy', 'true');
    let disposed = false;
    let editor: ReturnType<typeof createEditor> | undefined;
    async function mount() {
      const { createEditor } = await import('./markdown/crepe');
      if (disposed) return;
      editor = createEditor(root, {
        value: latest.current.value, label, hint: placeholder, compact, locale,
        onChange: (next, text) => { if (!disposed) latest.current.onChange(next, text); },
        onMention: compact ? (range, insert) => { if (!disposed) latest.current.onMention?.(range, insert); } : undefined,
      });
      await editor.create();
      if (disposed) return;
      active.current = editor;
      editor.sync(latest.current.value, !!latest.current.disabled);
      container.removeAttribute('aria-busy');
    }
    void mount().catch(error => {
      if (disposed) return;
      console.error('Could not start the Markdown editor', error);
      setFailed(true);
      latest.current.onLoadError?.();
    });
    return () => {
      disposed = true;
      active.current = undefined;
      root.remove();
      void editor?.destroy();
    };
  }, [plain, label, placeholder, compact, locale]);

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
    {plain ? <Textarea rows={6} className="min-h-36 font-mono" aria-label={label} placeholder={placeholder}
      value={value} disabled={disabled} onChange={e => onChange(e.target.value)} onKeyDown={props.onKeyDown} /> :
      <div ref={host} className={compact
        ? 'markdown-editor compact min-h-12'
        : 'markdown-editor min-h-36 rounded-lg border border-input focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50'}
        aria-disabled={disabled} onKeyDownCapture={event => {
          if (!(event.target as HTMLElement).matches('.ProseMirror')) return;
          props.onKeyDown?.(event);
          if (event.defaultPrevented) event.stopPropagation();
        }} />}
  </div>;
}

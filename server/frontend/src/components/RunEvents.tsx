import { useEffect, useId, useState } from 'react';
import { ArrowDownToLine, Brain, ChevronRight, CircleHelp, FileJson2, FileText, Flag, Globe, MessageSquare, Pencil, Search, Terminal, Wrench } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import type { RunEventPreview } from '@/lib/types';
import { useDownloadRunEvent, useRunEventPayload, useRunEvents, useRunProcess } from '@/services/runs';
import { cn } from '@/lib/utils';
import { useT } from '@/lib/i18n';

// Prefer existing display fields. Do not infer actions from topics or native frames.
const titlePaths = [
  ['data', 'title'], ['title'], ['message'], ['text'], ['output'],
  ['data', 'reason'], ['reason'], ['topic'], ['type'],
] as const;

function valueAt(payload: unknown, path: readonly string[]): unknown {
  let value = payload;
  for (const key of path) {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
    value = (value as Record<string, unknown>)[key];
  }
  return value;
}

function textAt(payload: unknown, path: readonly string[]) {
  const value = valueAt(payload, path);
  return typeof value === 'string' && value.trim() ? value : undefined;
}

function eventTitle(event: RunEventPreview) {
  for (const path of titlePaths) {
    const value = textAt(event.payload, path);
    if (value) return { value, path: `$.${path.join('.')}` };
  }
  return { value: event.kind, path: 'event.kind' };
}

function eventDate(event: RunEventPreview) {
  const reported = textAt(event.payload, ['ts']);
  const at = reported ? Date.parse(reported) : NaN;
  const date = new Date(Number.isFinite(at) ? at : event.created_at * 1000);
  return Number.isFinite(date.getTime()) ? date : undefined;
}

const eventIcons: Record<string, typeof FileText> = {
  accepted: ArrowDownToLine,
  message: MessageSquare,
  request: CircleHelp,
  result: Flag,
  log: FileText,
};

function EventRow({ event, conversationId, runId }: { event: RunEventPreview; conversationId: string; runId: string }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const download = useDownloadRunEvent(conversationId, runId);
  const title = eventTitle(event);
  const topic = textAt(event.payload, ['topic']);
  const level = textAt(event.payload, ['level']);
  const status = textAt(event.payload, ['status']) ?? textAt(event.payload, ['data', 'status']);
  const state = textAt(event.payload, ['state']);
  const date = eventDate(event);
  const Icon = eventIcons[event.kind] ?? FileText;
  const tone = level === 'error' || (event.kind === 'result' && status === 'failed')
    ? 'text-destructive'
    : level === 'warning' ? 'text-amber-600 dark:text-amber-400'
    : event.kind === 'result' && status === 'completed' ? 'text-foreground'
    : 'text-muted-foreground';

  return <li className="relative min-w-0">
    <details className="group/event min-w-0" data-run-event={event.id} onToggle={e => setOpen(e.currentTarget.open)}>
      <summary className="flex cursor-pointer list-none items-start gap-3 rounded-lg px-1 py-2.5 hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
        <span className={cn('relative z-10 flex size-7 shrink-0 items-center justify-center rounded-full border bg-background', tone)}><Icon className="size-3.5" aria-hidden="true" /></span>
        <span className="grid min-w-0 flex-1 gap-1 pt-0.5">
          <span className="line-clamp-2 whitespace-pre-line break-words leading-5 [overflow-wrap:anywhere]" data-event-title>
            {title.value.length > 280 ? `${title.value.slice(0, 280)}…` : title.value}
          </span>
          <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-muted-foreground">
            <span>{event.kind}</span>
            {topic && topic !== title.value && <span className="max-w-full truncate">{topic}</span>}
            {status && <span className="max-w-full break-words rounded bg-muted px-1.5 py-0.5 [overflow-wrap:anywhere]">status: {status}</span>}
            {state && <span className="max-w-full break-words rounded bg-muted px-1.5 py-0.5 [overflow-wrap:anywhere]">state: {state}</span>}
            {level && <span className={tone}>level: {level}</span>}
          </span>
        </span>
        {date && <time className="hidden shrink-0 pt-1 tabular-nums text-muted-foreground sm:inline" dateTime={date.toISOString()} title={date.toLocaleString()}>{date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })}</time>}
        <ChevronRight className="mt-1.5 size-3.5 shrink-0 text-muted-foreground transition-transform group-open/event:rotate-90" aria-hidden="true" />
      </summary>
      {open && <div className="mb-3 ml-11 min-w-0 rounded-lg border bg-muted/20" data-event-detail>
        <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-muted-foreground">
          <span className="inline-flex items-center gap-1.5"><FileJson2 className="size-3.5" aria-hidden="true" />{t(event.payload_preview ? 'run.eventPreview' : 'run.eventJson')}</span>
          {event.payload_preview ? <Button variant="link" size="sm" className="h-auto p-0" disabled={download.isPending} onClick={() => download.mutate(event.id)}>{t('run.eventDownload')}</Button>
            : <span>{t('run.eventTitleSource')} <code>{title.path}</code></span>}
        </div>
        <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words p-3 leading-5 [overflow-wrap:anywhere]">{event.payload_preview ?? JSON.stringify(event.payload ?? null)}</pre>
      </div>}
    </details>
  </li>;
}

type TraceRow = { id: string; detail: string; links: string[] };
type ProcessBlock =
  | { kind: 'message'; id: string; text: string }
  | { kind: 'thinking'; id: string; fragments: string[] }
  | { kind: 'trace'; id: string; action: string; code: string; rows: TraceRow[] }
  | { kind: 'large'; id: string; eventKind: string };

function webLinks(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  return [...new Set(raw.filter((value): value is string => {
    if (typeof value !== 'string') return false;
    try {
      const url = new URL(value);
      return (url.protocol === 'https:' || url.protocol === 'http:') && !url.username && !url.password;
    } catch {
      return false;
    }
  }))];
}

function processBlocks(events: RunEventPreview[], live: boolean): ProcessBlock[] {
  const blocks: ProcessBlock[] = [];
  // A message replaces its previous snapshot. Once the run ends the reply
  // renders result.output, so omit all message previews from the trace.
  const latest = new Map<string, string>();
  if (live) {
    for (const event of events) {
      if (event.kind !== 'message') continue;
      const key = textAt(event.payload, ['message_id']);
      if (key) latest.set(key, event.id);
    }
  }
  for (const { id, kind, payload, payload_preview } of events) {
    if (kind === 'message') {
      if (!live) continue;
      const key = textAt(payload, ['message_id']);
      if (key && latest.get(key) !== id) continue;
    } else if (kind !== 'thinking.process' && kind !== 'pretty.trace') continue;
    const previous = blocks[blocks.length - 1];
    if (payload_preview) {
      blocks.push({ kind: 'large', id, eventKind: kind });
    } else if (kind === 'message') {
      const text = textAt(payload, ['text']);
      if (text) blocks.push({ kind, id, text });
    } else if (kind === 'thinking.process') {
      const fragment = valueAt(payload, ['data', 'text']);
      if (typeof fragment !== 'string' || !fragment.length) continue;
      if (previous?.kind === 'thinking') previous.fragments.push(fragment);
      else blocks.push({ kind: 'thinking', id, fragments: [fragment] });
    } else if (kind === 'pretty.trace') {
      const action = textAt(payload, ['data', 'action']);
      const detail = textAt(payload, ['data', 'sub_action']);
      const code = textAt(payload, ['data', 'action_code']);
      if (!action || !detail || !code) continue;
      const row = { id, detail, links: webLinks(valueAt(payload, ['data', 'links'])) };
      if (previous?.kind === 'trace' && previous.action === action && previous.code === code) previous.rows.push(row);
      else blocks.push({ kind: 'trace', id, action, code, rows: [row] });
    }
  }
  return blocks;
}

const traceIcons = new Map<string, typeof FileText>([
  ['browse', Globe], ['command', Terminal], ['edit', Pencil], ['read', FileText], ['search', Search],
]);
const traceLabels = {
  'Browsed the web': 'run.traceBrowse',
  'Ran a command': 'run.traceCommand',
  'Edited files': 'run.traceEdit',
  'Read files': 'run.traceRead',
  'Searched': 'run.traceSearch',
  'Used a tool': 'run.traceTool',
} as const;

function ProcessSummary({ icon: Icon, label, count }: { icon: typeof FileText; label: string; count?: number }) {
  return <summary className="group/summary flex min-h-8 list-none items-center gap-2 rounded-sm text-muted-foreground transition-colors hover:text-foreground focus-visible:text-foreground focus-visible:outline-ring pointer-coarse:min-h-10 [&::-webkit-details-marker]:hidden">
    <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
    <span className="min-w-0 [overflow-wrap:anywhere]">{label}</span>
    {count !== undefined && <span className="shrink-0 tabular-nums text-muted-foreground">· {count}</span>}
    <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-muted-foreground transition-[opacity,rotate] group-open/trace:rotate-90 pointer-fine:opacity-0 group-hover/summary:opacity-100 group-focus-visible/summary:opacity-100" />
  </summary>;
}

function LargeProcessEvent({ conversationId, runId, id, eventKind }: {
  conversationId: string; runId: string; id: string; eventKind: string;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const payload = useRunEventPayload(conversationId, runId, id, open);
  const text = textAt(payload.data, eventKind === 'message' ? ['text'] : eventKind === 'pretty.trace' ? ['data', 'sub_action'] : ['data', 'text']);
  return <details className="group/trace min-w-0" onToggle={event => setOpen(event.currentTarget.open)}>
    <ProcessSummary icon={FileText} label={t('run.processFull')} />
    {open && (payload.isPending ? <Loading /> : payload.isError ? <ErrorState error={payload.error} />
      : <p className="py-1 pl-6 whitespace-pre-wrap [overflow-wrap:anywhere]">{text || t('run.noProcess')}</p>)}
  </details>;
}

export function RunProcess({ conversationId, runId, enabled, live = false }: {
  conversationId: string; runId: string; enabled: boolean; live?: boolean;
}) {
  const t = useT();
  const query = useRunProcess(conversationId, runId, enabled);
  const { hasNextPage, isFetching, isError, fetchNextPage } = query;
  useEffect(() => {
    if (enabled && live && hasNextPage && !isFetching && !isError) {
      void fetchNextPage({ cancelRefetch: false });
    }
  }, [enabled, live, hasNextPage, isFetching, isError, fetchNextPage, query.data?.pages.length]);
  const blocks = processBlocks(query.data?.pages.flatMap(page => page.events) ?? [], live);
  if (!enabled) return null;
  if (query.isPending) return <Loading />;
  if (query.isError && !query.data) return <ErrorState error={query.error} />;
  return <div className="grid gap-3 pt-2">
    {blocks.length === 0 && <p className="py-3 text-muted-foreground" role={live ? 'status' : undefined}>
      {t(live ? 'run.processWaiting' : 'run.noProcess')}
    </p>}
    {blocks.map(block => {
      if (block.kind === 'large') return <LargeProcessEvent key={block.id} {...block} conversationId={conversationId} runId={runId} />;
      if (block.kind === 'message') return <section key={block.id} className="min-w-0 rounded-lg bg-muted/50 px-3 py-2.5">
        <h3 className="mb-1 flex items-center gap-1.5 text-muted-foreground"><MessageSquare className="size-3.5" aria-hidden="true" />{t('run.progress')}</h3>
        <p className="whitespace-pre-wrap leading-6 [overflow-wrap:anywhere]">{block.text}</p>
      </section>;
      if (block.kind === 'thinking') return <section key={block.id} className="min-w-0 rounded-lg bg-muted/50 px-3 py-2.5">
        <h3 className="mb-1 flex items-center gap-1.5 text-muted-foreground"><Brain className="size-3.5" aria-hidden="true" />{t('run.thinking')}</h3>
        <p className="whitespace-pre-wrap leading-6 [overflow-wrap:anywhere]">{block.fragments.join('')}</p>
      </section>;
      const Icon = traceIcons.get(block.code) ?? Wrench;
      const label = Object.prototype.hasOwnProperty.call(traceLabels, block.action)
        ? t(traceLabels[block.action as keyof typeof traceLabels]) : block.action;
      return <details key={block.id} className="group/trace min-w-0">
        <ProcessSummary icon={Icon} label={label} count={block.rows.length} />
        <ol className="grid gap-2 py-1 pl-6">
          {block.rows.map(row => <li key={row.id} className="leading-5 [overflow-wrap:anywhere]">
            <p>{row.detail}</p>
            {row.links.map(link => <a key={link} href={link} target="_blank" rel="noopener noreferrer" className="block text-muted-foreground ui-link">{link}</a>)}
          </li>)}
        </ol>
      </details>;
    })}
    {query.isError && <ErrorState error={query.error} />}
    {hasNextPage && (!live || isError) && <Button size="sm" variant="outline" className="w-fit" disabled={query.isFetching} onClick={() => void query.fetchNextPage()}>{t('run.processMore')}</Button>}
  </div>;
}

export function RunEvents({ conversationId, runId, live }: { conversationId: string; runId: string; live: boolean }) {
  const t = useT();
  const contentId = useId();
  const [expanded, setExpanded] = useState(true);
  const [tab, setTab] = useState('process');
  const [cursors, setCursors] = useState(['']);
  const cursor = cursors[cursors.length - 1];
  const page = useRunEvents(conversationId, runId, cursor, expanded && tab === 'raw');
  const data = page.data;
  const next = data?.next_cursor;
  const events = data?.events ?? [];
  return <section aria-label={t('run.logs')} className="mt-6 min-w-0 border-t pt-4" data-run-events>
    <Tabs value={tab} onValueChange={value => { setTab(value); setExpanded(true); }}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2" data-run-log-header>
        <h3 className="flex shrink-0 items-center gap-2">
          <FileText className="size-4 text-muted-foreground" aria-hidden="true" />
          {t('run.logs')}
        </h3>
        <TabsList aria-label={t('run.logs')}>
          <TabsTrigger value="raw" className="px-2" onClick={() => setExpanded(true)}>{t('run.events')}</TabsTrigger>
          <TabsTrigger value="process" className="px-2" onClick={() => setExpanded(true)}>{t('run.process')}</TabsTrigger>
        </TabsList>
        <Button type="button" size="icon" variant="ghost" className="ml-auto size-7 shrink-0"
          aria-label={t(expanded ? 'run.logsCollapse' : 'run.logsExpand')} aria-expanded={expanded}
          aria-controls={contentId} onClick={() => setExpanded(!expanded)}>
          <ChevronRight className={cn('size-3.5 text-muted-foreground transition-transform', expanded && 'rotate-90')} aria-hidden="true" />
        </Button>
      </div>
      <div id={contentId} className="min-w-0" hidden={!expanded}>
        <TabsContent value="process" keepMounted>
          <RunProcess conversationId={conversationId} runId={runId} enabled={expanded && tab === 'process'} live={live} />
        </TabsContent>
        <TabsContent value="raw" keepMounted>
          {(next || cursors.length > 1) && <div className="mt-2 flex flex-wrap items-center gap-2 text-muted-foreground">
            <Button size="sm" variant="outline" onClick={() => setCursors(cursors.slice(0, -1))} disabled={cursors.length === 1}>{t('run.eventPrevious')}</Button>
            <span>{t('run.eventPage', { n: cursors.length })}</span>
            <Button size="sm" variant="outline" onClick={() => next && setCursors([...cursors, next])} disabled={!next}>{t('run.eventNext')}</Button>
          </div>}
          {page.isPending ? expanded && tab === 'raw' && <Loading /> : page.isError ? <ErrorState error={page.error} />
            : events.length ? <ol className="relative mt-3 min-w-0 before:absolute before:bottom-6 before:left-[17px] before:top-6 before:w-px before:bg-border">
              {events.map(event => <EventRow key={event.id} event={event} conversationId={conversationId} runId={runId} />)}
            </ol> : <p className="py-4 text-muted-foreground">{t('run.noEvents')}</p>}
        </TabsContent>
      </div>
    </Tabs>
  </section>;
}

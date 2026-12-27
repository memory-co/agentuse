import { VoiceCall } from '@/components/VoiceCall';
import { helpRoute, navigate, useAppPath, workspaceHref } from '@/lib/workspace';
import { CompactItemProperties, ItemPanel, ItemPropertiesPane, ItemViewSwitch, type ItemConversationView } from '@/components/ItemPanel';
import { ConversationItemBinding } from '@/components/ItemBinding';
import { useConversationActions } from '@/components/ConversationTitle';
import { ConversationMembers } from '@/components/ConversationMembers';
import { UnreadDot } from '@/components/InboxIndicator';
import { Markdown } from '@/components/Markdown';
import { runSummaryStyles } from '@/components/runStatus';
import { LoadingScope } from '@/components/PaneLoading';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { Dialog, DialogClose, DialogContent, DialogTitle, DialogDescription, DialogTrigger } from '@/components/ui/dialog';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { AgentAvatar } from '@/components/AgentAvatar';
import { ChevronRight, CircleCheck, ClipboardList, FolderOpen, Info, MessagesSquare, Mic, PanelRight, RotateCcw, Trash2, X } from 'lucide-react';
import { hasMention } from '@/lib/mentions';
import { MentionComposer } from '@/components/MentionComposer';
import { FileManager } from '@/components/FileManager';
import { useMessageFiles } from '@/hooks/use-message-files';
import { useIsMobile } from '@/hooks/use-mobile';
import { FileIcon, MessageFiles } from '@/components/MessageFiles';
import { RunEvents, RunProcess } from '@/components/RunEvents';
import { RunTokenUsage } from '@/components/RunTokenUsage';
import { Sheet, SheetContent, SheetTitle, SheetTrigger } from '@/components/ui/sheet';
import { Button } from '@/components/ui/button';
import { DecisionCard } from '@/components/DecisionCard';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { canUseInNamespace, canUse } from '@/services/permissions';
import { useAgents } from '@/services/agents';
import { useAttachments } from '@/services/attachments';
import {
  createConversation, isInvalidConversationRound, sendConversationMessage, useCanManageConversation, useChildren, useConversation, useCoordinationPlans,
  useConversationMembers, useMarkInboxRead, useUnreadChildren,
  type ConversationScope,
} from '@/services/conversations';
import { useItem, type ItemDetail } from '@/services/items';
import { useCancelRun, useRunDetails } from '@/services/runs';
import { useCurrentUser } from '@/services/session';
import type { Message, Conversation, ConversationStatus, ConversationRound, Run, Attachment } from '@/lib/types';
import { cn, fmtTime } from '@/lib/utils';
import { t, useLocale, useT } from '@/lib/i18n';

export const STATUS_TONE: Record<ConversationStatus, 'ok' | 'warn' | 'run' | 'muted'> = { idle: 'ok', pending: 'warn', running: 'run', waiting: 'warn', resolved: 'muted' };
export const statusLabel = (s: ConversationStatus) => t(`conversation.status.${s}`);

/** 新会话：选 agent,写第一句话。 */
export function NewConversation({ onCreated }: { onCreated: (id: string) => void }) {
  const t = useT();
  const agents = useAgents();
  const sender = useCurrentUser().data;
  const queryClient = useQueryClient();

  const [mode,setMode]=useState<Conversation['mode']>('single');
  const fileDraft = useMessageFiles();
  const draft = useRef<Conversation | null>(null);
  const [draftId, setDraftId] = useState<string | null>(null);
  const add = useMutation({
    mutationFn: async ({prompt, targets, users}: {prompt:string;targets:string[];users:string[]}) => {
      if (!draft.current) {
        draft.current = await createConversation(queryClient, mode);
        setDraftId(draft.current.id);
      }
      const attachmentIds = await fileDraft.upload(draft.current.id);
      fileDraft.ensureActive();
      await sendConversationMessage(queryClient, draft.current, { prompt, targets, users, attachmentIds });
      return draft.current.id;
    },
    onSuccess: onCreated,
  });
  return <div className="conversation-column flex flex-1 flex-col justify-center gap-7 py-10">
    <div className="grid gap-2">
      <h1>{t('conversation.ask')}</h1>
      <p className="leading-6 text-muted-foreground">{t('mention.shared')}</p>
    </div>
    <fieldset className="min-w-0" disabled={add.isPending||!!draftId}>
      <legend className="mb-2 text-muted-foreground">{t('nest.mode')}</legend>
      <div className="grid gap-2 sm:grid-cols-2">
        {(['single','collaborative'] as const).map(value=><label key={value} className={cn('flex min-w-0 cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors', mode === value ? 'border-primary/40 bg-accent/60' : 'bg-panel hover:bg-muted')}>
          <input className="mt-1 accent-primary" type="radio" name="conversation-mode" value={value} checked={mode===value} onChange={()=>setMode(value)}/>
          <span className="grid gap-1"><span className="font-semibold">{t(`nest.${value}`)}</span><span className="leading-5 text-muted-foreground">{t(`nest.${value}Hint`)}</span></span>
        </label>)}
      </div>
    </fieldset>
    <MentionComposer agents={(agents.data ?? []).filter(canUse)} users={sender ? [{ user_id: sender.id, name: sender.name }] : []} files={fileDraft.files} onFiles={fileDraft.addFiles} onRemoveFile={fileDraft.remove} placeholder={t('conversation.taskPlaceholder')} busy={add.isPending} onSend={(prompt,targets,users)=>add.mutateAsync({prompt,targets,users})} />
    {draftId && <div className="grid gap-1 text-center"><p>{t('attachment.created')}</p><a className="ui-link" href={workspaceHref(`/conversations/${draftId}`)}>{t('attachment.open')}</a></div>}
    {add.isError && <div className="text-center"><ErrorState error={add.error} /></div>}
    {agents.isLoading && <Loading />}
    {agents.isError && <ErrorState error={agents.error} />}
  </div>;
}

/** Conversation messages, nested conversations and files. */
export function ConversationView({ id, header, selectedRound, selectedMessage, itemDetail, selectedUpdate, view, onDeleted }: {
  id: string; header?: ReactNode; selectedRound?: number; selectedMessage?: string; itemDetail?: ItemDetail; selectedUpdate?: string; view?: ItemConversationView; onDeleted?: () => void;
}) {
  const t = useT();
  const currentUser = useCurrentUser().data;
  const sender = currentUser?.id;
  const queryClient = useQueryClient();
  const agents = useAgents();
  const fileDraft = useMessageFiles();
  const [selectedFile, setSelectedFile] = useState<Attachment | null>(null);
  const [filesOpen, setFilesOpen] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [conversationView, setConversationView] = useState<ItemConversationView>('conversation');
  const activeView = view ?? conversationView;
  const itemView = activeView === 'item';
  const sidebarOverlay = useIsMobile(1024);
  const sidebarId = useId();
  const sidebarTrigger = useRef<HTMLButtonElement>(null);
  const sidebarPane = useRef<HTMLDivElement>(null);
  const fileReturnFocus = useRef<HTMLElement | null>(null);
  const composer = useRef<HTMLDivElement>(null);
  const openFiles = (file?: Attachment, returnFocus = document.activeElement as HTMLElement | null) => {
    fileReturnFocus.current = returnFocus;
    if (file) setSelectedFile(file);
    setFilesOpen(true);
  };
  const attachFile = (file: Attachment) => {
    fileDraft.addExisting(file);
    fileReturnFocus.current = composer.current?.querySelector('textarea') ?? fileReturnFocus.current;
    setFilesOpen(false);
  };
  const closeSidebar = () => {
    setSidebarOpen(false);
    if (!sidebarOverlay) sidebarTrigger.current?.focus();
  };

  const q = useConversation(id, selectedRound);
  const conversation = q.data?.conversation;
  const rootID = conversation?.parent_conversation_id || conversation?.id || '';
  const members = useConversationMembers(rootID);
  const canManage = useCanManageConversation(conversation);
  const isMember = members.data?.some(member => member.user_id === sender);
  const canWriteConversation = canManage || isMember;
  const isHelp = !!helpRoute(useAppPath().split('?')[0]);
  const showChildNotices = !!header && !!isMember && !isHelp && !itemView && conversation?.mode === 'collaborative';
  const childNotices = useUnreadChildren(id, showChildNotices);
  const unreadChildren = showChildNotices ? childNotices.data ?? [] : [];
  const isChild = !!conversation?.parent_conversation_id;
  const readingInbox = q.isSuccess && isMember && !itemView && !isHelp && !selectedMessage
    && (isChild || selectedRound === undefined);
  // A round link only displays that round. Never acknowledge a newer result.
  const readSeq = isChild
    ? q.data?.rounds.reduce((seq, round) => round.end_message_seq ?? seq, 0)
    : q.data?.messages.slice(-1)[0]?.seq;
  useMarkInboxRead(readingInbox ? id : undefined, readSeq ?? 0);
  const itemId = q.data?.conversation.item_id;
  const linkedItem = useItem(itemView && !itemDetail ? itemId ?? 0 : 0);
  const detail = itemDetail ?? linkedItem.data;
  const reply = useMutation({
    mutationFn: async ({ conversation, prompt, targets, users }: {
      conversation: ConversationScope; prompt: string; targets: string[]; users: string[];
    }) => {
      const attachmentIds = await fileDraft.upload(conversation.id);
      fileDraft.ensureActive();
      await sendConversationMessage(queryClient, conversation, { prompt, targets, users, attachmentIds });
    },
    onSuccess: fileDraft.clear,
  });
  const { settled, closed, statusLabel: actionLabel, deleteText, resolve, remove } = useConversationActions(id, q.data?.conversation);
  const messageScroll = useRef<HTMLDivElement>(null);
  const bottom = useRef<HTMLDivElement>(null);
  const followLatest = useRef(true);
  const count = q.data?.messages.length ?? 0;
  const hasActiveRun = q.data?.runs.some(isActiveRun) ?? false;
  const latestIsSpeech = q.data?.messages[count - 1]?.source === 'voice';
  const lastScrollConversation = useRef<string>();
  const paneHeader = (action?: ReactNode) => header &&
    <header className="workspace-pane-header flex-nowrap">
      <div className="flex min-w-0 items-center gap-2">
        <ItemViewSwitch view={activeView} onChange={setConversationView} />
        {header}
      </div>
      {action}
    </header>;
  useEffect(() => {
    if (!itemView && selectedMessage) {
      document.getElementById(`message-${selectedMessage}`)?.scrollIntoView({ block: 'center' });
    } else if (!itemView && selectedRound === undefined) {
      if (lastScrollConversation.current === id && latestIsSpeech && !followLatest.current) return;
      lastScrollConversation.current = id;
      followLatest.current = true;
      bottom.current?.scrollIntoView({ block: 'end' });
    }
  }, [count, id, itemView, latestIsSpeech, selectedMessage, selectedRound]);
  useEffect(() => {
    const scroll = messageScroll.current;
    const content = bottom.current?.parentElement;
    if (!scroll || !content || !hasActiveRun || itemView || selectedMessage || selectedRound !== undefined) return;
    const observer = new ResizeObserver(() => {
      if (followLatest.current) scroll.scrollTop = scroll.scrollHeight;
    });
    observer.observe(content);
    return () => observer.disconnect();
  }, [hasActiveRun, id, itemView, selectedMessage, selectedRound]);
  useEffect(() => {
    if (sidebarOpen && !sidebarOverlay) sidebarPane.current?.focus({ preventScroll: true });
  }, [sidebarOpen, sidebarOverlay]);
  if (isInvalidConversationRound(selectedRound)) return <>{paneHeader()}<ErrorState error={t('nest.invalidRound')} /></>;
  if (q.isPending) return <>{paneHeader()}<Loading variant={itemView ? 'detail' : 'conversation'} /></>;
  if (q.isError) return <>{paneHeader()}<div className="px-6 py-6"><ErrorState error={q.error} /></div></>;
  const { conversation: x, messages } = q.data;
  const voiceRun = q.data.runs.filter(run => run.status === 'completed').sort((a,b) => b.created_at - a.created_at)[0];
  const memberNames = new Map(members.data?.map(member => [member.user_id, member.name]));
  if (currentUser?.name) memberNames.set(currentUser.id, currentUser.name);
  const agentNames = new Map(agents.data?.map(agent => [agent.id, agent.name]));
  const agentAvatars = new Map(agents.data?.map(agent => [agent.id, agent.avatar]));
  const messagesById = new Map(messages.map(message => [message.id, message]));
  const runsByMessage = new Map<string, Run[]>();
  const runInputs = new Set(q.data.runs.map(run => run.first_message_id));
  for (const run of q.data.runs) {
    const result = run.result_message_id ? messagesById.get(run.result_message_id) : undefined;
    const messageId = result?.author_role === 'agent' ? result.id : run.first_message_id;
    const runs = runsByMessage.get(messageId);
    if (runs) runs.push(run);
    else runsByMessage.set(messageId, [run]);
  }
  const recentMessages = [...messages].reverse();
  const lastSent = recentMessages.find(message => message.source !== 'voice' && message.author_role === 'user' && message.author_user_id === sender);
  const initialTargets = lastSent?.to_agent_ids ?? (x.parent_agent_id ? [x.parent_agent_id] : undefined);
  const availableAgents = (agents.data ?? []).filter(agent => x.user_id === sender ? canUse(agent) : agent.user_id === x.user_id || canUseInNamespace(agent)).filter(agent => !x.parent_agent_id || agent.id === x.parent_agent_id);
  const meta = t(`nest.${x.mode}`);
  const canChangeItemStatus = canManage && selectedRound === undefined;
  const statusAction = canChangeItemStatus && detail && (settled || closed) && (
    <Button variant="ghost" size="sm" className="gap-1.5 px-2" disabled={resolve.isPending} onClick={() => resolve.mutate(!closed)}>
      {closed ? <RotateCcw /> : <CircleCheck />}{actionLabel}
    </Button>
  );
  const itemProperties = itemView && detail && {
    item: detail.item,
    canManageTags: currentUser?.role === 'admin' || sender === detail.item.created_by,
    mode: meta,
    onSetClosed: canChangeItemStatus ? resolve.mutate : undefined,
    statusPending: resolve.isPending,
    canClose: settled || closed,
    executionStatus: !settled && <StatusBadge tone={STATUS_TONE[x.status]}>{statusLabel(x.status)}</StatusBadge>,
  };
  const hasSidebar = !!header && (!itemView || !!itemProperties);
  const dockedSidebar = hasSidebar && !sidebarOverlay;
  const columnWidth = itemView ? cn(
    'max-w-5xl',
    !header && itemProperties && 'lg:max-w-none',
    dockedSidebar && sidebarOpen && 'max-w-none',
  ) : 'max-w-none';
  const toolbar = <div className={cn("flex flex-wrap items-center justify-between gap-x-4 gap-y-1", (x.item_id || itemDetail) && "border-b",
    x.item_id ? "min-h-12 shrink-0 px-4 py-1 sm:px-6 xl:px-8" : "pb-1")}>
    {!x.item_id && <p className="text-muted-foreground">{meta}{x.channel_id && <span className="ml-2 [overflow-wrap:anywhere]">· {t('channels.group')} · {x.external_chat_name || x.external_chat_id}</span>}</p>}
    <div className="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1">
      {itemDetail && <Button variant="ghost" size="sm" className="gap-1.5 px-2" aria-label={t('attachment.files')} aria-haspopup="dialog" onClick={() => openFiles()}>
        <FolderOpen /><span className={x.item_id ? 'hidden sm:inline' : undefined}>{t('attachment.files')}</span>
      </Button>}
      {!itemView && statusAction}
      {!header && !itemView && <ConversationMembers id={rootID} owner={x.user_id === sender} showLabel />}
      {canManage && itemDetail && selectedRound === undefined && settled && <Confirm title={t('conversation.deleteTitle')} description={deleteText} action={t('common.delete')} onConfirm={() => remove.mutate(x, { onSuccess: onDeleted })}>
        <Button variant="ghost" size="icon" className="size-8 text-destructive" aria-label={t('conversation.delete')}><Trash2 /></Button>
      </Confirm>}
    </div>
  </div>;
  const sidebarLabel = t(itemView ? 'item.properties' : 'conversation.resources');
  const itemSidebar = itemProperties && <ItemPropertiesPane {...itemProperties} />;
  const sidebarContent = itemView ? itemSidebar : <ConversationResources conversation={x} open={sidebarOpen} unreadChildren={unreadChildren}
    onOpenChild={closeSidebar} onOpenFiles={(file, trigger) => {
      if (sidebarOverlay) setSidebarOpen(false);
      openFiles(file, sidebarOverlay ? sidebarTrigger.current : trigger);
    }} />;
  const hasUnreadChildren = unreadChildren.length > 0;
  const sidebarButton = <Button ref={sidebarTrigger} variant={sidebarOpen ? 'secondary' : 'ghost'} size="icon" className="relative ml-auto shrink-0"
    aria-label={sidebarLabel} title={hasUnreadChildren ? t('nest.unreadChildren') : sidebarLabel}
    aria-expanded={sidebarOverlay ? undefined : sidebarOpen} aria-controls={sidebarOverlay ? undefined : sidebarId}
    onClick={sidebarOverlay ? undefined : () => setSidebarOpen(open => !open)}>
    <PanelRight />
    {hasUnreadChildren && <UnreadDot label={t('nest.unreadChildren')} className="absolute top-1 right-1" />}
  </Button>;
  const sidebarAction = sidebarOverlay ? <Sheet open={sidebarOpen} onOpenChange={setSidebarOpen}>
    <SheetTrigger render={sidebarButton} />
    <SheetContent showCloseButton={false} className="gap-0 pt-[env(safe-area-inset-top)] outline-none data-[side=right]:w-[min(22rem,calc(100%-2rem))]"
      finalFocus={() => filesOpen ? false : sidebarTrigger.current ?? false}>
      <SheetTitle className="sr-only">{sidebarLabel}</SheetTitle>
      {sidebarContent}
    </SheetContent>
  </Sheet> : sidebarButton;
  return <>
   {paneHeader(<div className="ml-auto flex shrink-0 items-center gap-1">
     {!itemView && <ConversationMembers id={rootID} owner={x.user_id === sender} />}
     {hasSidebar && sidebarAction}
   </div>)}
   <div className="flex min-h-0 flex-1 overflow-hidden">
   <div className="flex min-h-0 min-w-0 flex-1 flex-col">
    {itemDetail && toolbar}
    {itemView && !detail ? itemId
      ? linkedItem.isError ? <div className="p-4"><ErrorState error={linkedItem.error} /></div> : <Loading variant="detail" />
      : canManage ? <ConversationItemBinding conversation={x} agents={availableAgents} hasMessages={messages.length > 0}
          preferredAgent={initialTargets?.[0] ?? recentMessages.find(message => message.author_agent_id)?.author_agent_id}
          onRequested={() => {
            setConversationView('conversation');
            if (selectedRound !== undefined || selectedMessage) navigate(workspaceHref('/explorer/conversations/' + encodeURIComponent(id)));
          }} /> : <p className="p-5 text-muted-foreground">{t('v4.unboundItem')}</p>
    : (
    <div ref={messageScroll} className="conversation-scroll min-h-0 flex-1 overflow-y-auto" onScroll={({ currentTarget }) => {
      followLatest.current = currentTarget.scrollHeight - currentTarget.clientHeight - currentTarget.scrollTop <= 48;
    }}>
      <div className={cn("conversation-column grid grid-cols-1 py-5 sm:py-6", header ? "gap-6 sm:gap-8" : "gap-5", columnWidth)}>
        {!itemDetail && !x.item_id && toolbar}

        {!itemView && selectedRound !== undefined && <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 p-3"><span>{t('nest.round', {n:selectedRound})} · {t(q.data.rounds[0]?.finished_at !== undefined ? 'nest.roundEnded' : 'nest.roundActive')}</span><a className="ui-link" href={workspaceHref(`/conversations/${id}`)}>{t('nest.fullConversation')}</a></div>}
        {(remove.isError || resolve.isError) && <ErrorState error={remove.error || resolve.error} />}

        {itemView && detail ? <ItemPanel detail={detail} selectedUpdate={selectedUpdate} readOnly={!canManage}>
          {!header && itemProperties && <CompactItemProperties {...itemProperties} />}
        </ItemPanel> : messages.map(message => {
          const runs = runsByMessage.get(message.id) ?? [];
          // A handoff is the native task input, available in Run details.
          // Its spoken counterpart has its own independent transcript.
          const startingRound = x.parent_conversation_id && q.data.rounds.find(round => round.start_message_seq === message.seq);
          if (message.source === 'voice_task' && !runs.length && runInputs.has(message.id)
              && !startingRound && !message.agent_errors && selectedMessage !== message.id) return null;
          const resultRuns = runs.filter(run => message.author_role === 'agent' && run.result_message_id === message.id);
          const authorId = message.author_agent_id || message.author_user_id || '';
          const authorName =
            (message.author_role === 'external' && (message.external_sender_name || message.external_sender_id)) ||
            (message.author_role === 'agent' && (message.author_name || agentNames.get(authorId))) ||
            (message.author_role === 'user' && (memberNames.get(authorId) || message.author_name)) ||
            authorId || t(message.author_role === 'agent' ? 'nav.rail.agents' : 'common.user');
          const runDetails = (run: Run, inline: boolean) => <RunView key={run.id} run={run} agentName={inline ? authorName : agentNames.get(run.agent_id) || run.agent_id}
            inline={inline} messages={messages} round={selectedRound} onOpenFile={openFiles} conversation={x} canManage={canManage} />;
          return <div id={`message-${message.id}`} key={message.id} className={cn("grid min-w-0 grid-cols-1 gap-2 rounded-xl",
            message.id === selectedMessage && "outline outline-2 outline-offset-4 outline-ring")}>
            {startingRound && <RoundStatus round={startingRound} />}
            {message.source === 'voice_task' ? <>
              {(!runInputs.has(message.id) || selectedMessage === message.id) && <details className="text-sm text-muted-foreground">
                <summary className="cursor-pointer">{t('voice.task')}</summary>
                <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{message.content}</p>
              </details>}
              <MessageErrors message={message} agentNames={agentNames} />
            </> : <MessageView m={message} authorName={authorName} avatar={agentAvatars.get(authorId)} runDetails={resultRuns.map(run => runDetails(run, true))}
              isRunResult={resultRuns.length > 0} onOpenFile={openFiles} spacious={!!header}
              ownMessage={!!sender && message.author_user_id === sender} memberNames={memberNames} agentNames={agentNames} />}
            {runs.filter(run => !resultRuns.includes(run)).map(run => runDetails(run, false))}
          </div>;
        })}
        {!itemView && q.data.pending_decisions?.map(decision => <DecisionCard key={decision.request_id}
          q={decision} conversation={x} canManage={canManage} agentName={agentNames.get(decision.agent_id ?? '')} />)}
        <div ref={bottom} />
      </div>
    </div>)}
    {!itemView && selectedRound === undefined && canWriteConversation && <div ref={composer} className={cn("conversation-column pb-4 pt-2 sm:pb-6", columnWidth)}>
      {reply.isError && <div className="pb-2"><ErrorState error={reply.error} /></div>}
      {voiceRun && sender === x.user_id && x.item_status !== "closed" && <VoiceCall key={voiceRun.session_id} conversation={x.id} run={voiceRun.id} device={voiceRun.device_id} idle={x.status === "idle"} name={agentNames.get(voiceRun.agent_id) || voiceRun.agent_id} />}
      <MentionComposer files={fileDraft.files} onFiles={fileDraft.addFiles} onRemoveFile={fileDraft.remove} key={`${id}:${sender}:${x.item_status === 'closed'}`}
        allowAgents={canManage && x.item_status !== 'closed'} initialTargets={initialTargets} agents={availableAgents} users={members.data}
        placeholder={t(!canManage || x.item_status === 'closed' ? 'item.notePlaceholder' : 'conversation.replyPlaceholder')}
        busy={reply.isPending} onSend={(prompt, targets, users) => reply.mutateAsync({ conversation: x, prompt, targets, users })} />

    </div>}
   </div>
   {!header && itemSidebar && <aside className="hidden min-h-0 w-64 shrink-0 flex-col border-l bg-panel/70 lg:flex xl:w-72 2xl:w-80" aria-label={sidebarLabel}>
     {itemSidebar}
   </aside>}
   {dockedSidebar && <aside id={sidebarId} aria-label={sidebarLabel} aria-hidden={!sidebarOpen}
     ref={pane => { if (pane) pane.inert = !sidebarOpen; }}
     className={cn('min-h-0 shrink-0 overflow-hidden motion-safe:transition-[width] motion-safe:duration-200 motion-safe:ease-out',
       sidebarOpen ? 'w-72 xl:w-80' : 'w-0')}
     onKeyDown={event => { if (event.key === 'Escape') closeSidebar(); }}>
     <div ref={sidebarPane} tabIndex={-1} className="relative flex h-full w-72 flex-col border-l bg-panel outline-none xl:w-80">
       <LoadingScope>{sidebarContent}</LoadingScope>
     </div>
   </aside>}
   <FileManager open={filesOpen} onOpenChange={setFilesOpen} conversation={id}
     selected={selectedFile} onSelect={setSelectedFile} onAttach={attachFile} busy={reply.isPending} readOnly={selectedRound !== undefined || !canWriteConversation}
     getReturnFocus={() => fileReturnFocus.current?.isConnected ? fileReturnFocus.current : false}
     referenced={new Set(messages.flatMap(message => message.attachments.map(file => file.id)))} />
   </div>
  </>;
}

function ConversationResources({ conversation, open, unreadChildren, onOpenFiles, onOpenChild }: {
  conversation: Conversation; open: boolean; unreadChildren: string[];
  onOpenFiles: (file: Attachment | undefined, trigger: HTMLElement) => void; onOpenChild: () => void;
}) {
  const t = useT();
  const collaborative = conversation.mode === 'collaborative';
  const files = useAttachments(conversation.id, open);
  const children = useChildren(conversation.id, open && collaborative);
  const plans = useCoordinationPlans(conversation.id, open && collaborative);
  return <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-[env(safe-area-inset-bottom)]">
      <section className="p-3">
        <header className="mb-1 flex items-center justify-between gap-2 px-1">
          <h2 className="flex items-center gap-2">
            <FolderOpen className="size-4 text-muted-foreground" />{t('attachment.files')}
            {files.isSuccess && <span className="font-normal tabular-nums text-muted-foreground">{files.data.length}</span>}
          </h2>
          <Button variant="ghost" size="sm" aria-haspopup="dialog" onClick={event => onOpenFiles(undefined, event.currentTarget)}>{t('attachment.manager')}<ChevronRight /></Button>
        </header>
        {files.isPending ? open && <Loading /> : files.isError ? <ErrorState error={files.error} /> :
          files.data.length ? <ul>
            {files.data.slice(0, 4).map(file => <li key={file.id}>
              <Button variant="ghost" size="sm" className="h-9 w-full min-w-0 justify-start gap-2 px-2 font-normal" title={file.relative_path}
                onClick={event => onOpenFiles(file, event.currentTarget)}>
                <FileIcon mime={file.content_type} /><span className="truncate">{file.filename}</span>
              </Button>
            </li>)}
          </ul> : <p className="px-1 py-2 text-muted-foreground">{t('attachment.empty')}</p>}
      </section>
      {collaborative && <section className="border-t p-3" data-coordination-plans={conversation.id}>
        <h2 className="mb-2 flex items-center gap-2 px-1">
          <ClipboardList className="size-4 text-muted-foreground" />{t('nest.plans')}
        </h2>
        {plans.isPending ? open && <Loading /> : plans.isError ? <ErrorState error={plans.error} /> :
          plans.data.length ? plans.data.map(plan => (
            <details key={plan.agent_id} open className="group min-w-0 rounded-md">
              <summary className="flex cursor-pointer items-center gap-2 rounded-md px-1 py-1.5 hover:bg-accent">
                <ChevronRight className="size-3.5 shrink-0 text-muted-foreground group-open:rotate-90" />
                <span className="truncate" title={plan.agent_id}>{plan.agent_name || plan.agent_id}</span>
              </summary>
              <Markdown density="compact" className="mx-2 my-1 max-h-72 overflow-auto border-l pl-3">{plan.markdown}</Markdown>
            </details>
          )) : <p className="px-1 py-2 text-muted-foreground">{t('nest.noPlans')}</p>}
      </section>}
      {collaborative && <section className="border-t p-3" data-conversation-children={conversation.id}>
        <h2 className="mb-2 flex items-center gap-2 px-1">
          <MessagesSquare className="size-4 text-muted-foreground" />{t('nest.children')}
          {children.isSuccess && <span className="font-normal tabular-nums text-muted-foreground">{children.data.length}</span>}
        </h2>
        {children.isPending ? open && <Loading /> : children.isError ? <ErrorState error={children.error} /> :
          children.data.length ? <ul className="space-y-0.5">
            {children.data.map(child => <li key={child.id}>
              <a className="grid min-h-10 grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 rounded-lg px-2 py-1.5 hover:bg-accent focus-visible:outline-ring"
                href={workspaceHref(`/conversations/${child.id}`)} onClick={onOpenChild}>
                <span className="flex min-w-0 items-center gap-2">
                  {unreadChildren.includes(child.id) && <UnreadDot />}
                  <span className="truncate" title={child.title}>{child.title || child.id}</span>
                </span>
                <StatusBadge tone={STATUS_TONE[child.status]}>{statusLabel(child.status)}</StatusBadge>
                <ChevronRight className="size-3.5 text-muted-foreground" />
              </a>
            </li>)}
          </ul> : <p className="px-1 py-2 text-muted-foreground">{t('nest.noChildren')}</p>}
      </section>}
  </div>;
}

function RoundStatus({round}:{round:ConversationRound}) {
 const t=useT();
 return <div className="mt-2 flex flex-wrap items-center gap-2 border-t pt-3 text-muted-foreground" data-conversation-round={round.seq}>
  <a className="ui-link" href={workspaceHref(`/conversations/${round.conversation_id}?round=${round.seq}`)}>{t('nest.round',{n:round.seq})}</a>
  <span>{t(round.finished_at === undefined ? 'nest.roundActive' : 'nest.roundEnded')}</span>
  {round.parent_delivery && <span className={cn(round.parent_delivery==='failed'&&'text-destructive')} title={round.parent_delivery_error}>{t(`nest.delivery.${round.parent_delivery}`)}{round.parent_delivery_error&&` · ${round.parent_delivery_error}`}</span>}
 </div>;
}

function MessageRecipients({ message, memberNames, isRunResult }: {
  message: Message; memberNames: Map<string, string>; isRunResult: boolean;
}) {
  const agents = message.to_agent_ids.filter(id => !hasMention(message.content, id));
  // The execution service automatically addresses a run result to the person
  // who sent its first input. Explicit user recipients on other messages still appear.
  const users = isRunResult ? [] : message.to_user_ids.filter(id =>
    !hasMention(message.content, memberNames.get(id) || id) && !hasMention(message.content, id));
  if (!agents.length && !users.length) return null;
  return <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 text-muted-foreground" data-message-targets={message.id}>
    {agents.map(id => <span key={`agent:${id}`} className="break-all">@{id}</span>)}
    {users.map(id => <span key={`user:${id}`} className="min-w-0 [overflow-wrap:anywhere]" title={id}>@{memberNames.get(id) || id}</span>)}
  </div>;
}

function MessageView({ m, authorName, avatar, runDetails, isRunResult, onOpenFile, spacious, ownMessage, memberNames, agentNames }: {
  m: Message; authorName: string; avatar?: string; runDetails: ReactNode; isRunResult: boolean;
  onOpenFile: (file: Attachment) => void; spacious: boolean; ownMessage: boolean;
  memberNames: Map<string, string>; agentNames: Map<string, string>;
}) {
 const t = useT();
 const mic = m.source === 'voice' && <span title={t('voice.transcript')} className="shrink-0 text-muted-foreground">
   <Mic className="size-3.5" role="img" aria-label={t('voice.transcript')} />
 </span>;
 const recipients = <MessageRecipients message={m} memberNames={memberNames} isRunResult={isRunResult} />;
 const errors = <MessageErrors message={m} agentNames={agentNames} />;
 if (m.author_role === 'child_conversation') {
  return <details className="group min-w-0 rounded-md border bg-panel/50" data-child-notification={m.id}>
   <summary className="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-md px-3 py-2 text-muted-foreground hover:bg-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
    <ChevronRight className="size-3.5 shrink-0 transition-transform group-open:rotate-90" />
    <MessagesSquare className="size-3.5 shrink-0" />
    <span className="min-w-0 flex-1 truncate" title={m.author_name || t('nest.deletedChild')}>{t('nest.childAuthor')} · {m.author_name || t('nest.deletedChild')}</span>
    <span className="shrink-0">{t('nest.round',{n:m.author_round_seq ?? 0})} · {t('nest.roundEnded')}</span>
   </summary>
   <div className="grid gap-3 border-t px-3 py-3">
    <p className="text-muted-foreground">{t('nest.roundNotice',{n:m.author_round_seq ?? 0})}</p>
    <a className="w-fit ui-link" href={workspaceHref(`/conversations/${m.author_conversation_id}?round=${m.author_round_seq}`)}>{t('nest.readRound')}</a>
    {recipients}{errors}
   </div>
  </details>;
 }
 if (m.author_role === 'user' || m.author_role === 'external') {
  return <div className={cn("grid min-w-0 max-w-[90%] grid-cols-1 gap-1", ownMessage ? "ml-auto justify-items-end" : "mr-auto justify-items-start",
    spacious ? "sm:max-w-[78%]" : "sm:max-w-[85%]")} title={fmtTime(m.external_created_at || m.created_at)} data-message-id={m.id} data-voice-role={m.source === 'voice' ? m.author_role : undefined}>
    <span className="inline-flex max-w-full items-center gap-1.5 px-1">
      <span className="min-w-0 font-semibold [overflow-wrap:anywhere]" data-message-author>{authorName}</span>
      {m.author_role === 'external' && <span className="shrink-0 text-muted-foreground" title={m.external_sender_id}>· {t('channels.external')}</span>}
      {mic}
    </span>
    <div className={cn("grid w-fit min-w-0 max-w-full grid-cols-1 gap-1.5 bg-muted px-4 leading-6",
      spacious ? "rounded-2xl py-3" : "rounded-xl py-2.5")}>
      {recipients}
      {m.content && <div className="whitespace-pre-wrap [overflow-wrap:anywhere]">{m.content}</div>}
      <MessageFiles files={m.attachments} onOpen={onOpenFile} />
      {errors}
    </div>
  </div>;
 }
 return <div className="grid min-w-0 grid-cols-1 gap-2" title={fmtTime(m.created_at)} data-message-id={m.id} data-voice-role={m.source === 'voice' ? m.author_role : undefined}>
  <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
    <span className="inline-flex min-w-0 max-w-full items-center gap-2">
      <AgentAvatar avatar={avatar} />
      <span className="min-w-0 font-semibold [overflow-wrap:anywhere]" data-message-author>{authorName}</span>
      {mic}
    </span>
    {runDetails}
  </div>
  {recipients}
  {m.source === 'voice' ? <div className="whitespace-pre-wrap leading-6 [overflow-wrap:anywhere]">{m.content}</div>
    : <Markdown density={spacious ? 'document' : 'compact'}>{m.content}</Markdown>}
  <MessageFiles files={m.attachments} onOpen={onOpenFile} />
  {errors}
 </div>;
}

function MessageErrors({ message, agentNames }: { message: Message; agentNames: Map<string, string> }) {
 const t = useT();
 return Object.entries(message.agent_errors ?? {}).map(([agent, receipt]) => <p key={agent}
   className={cn('break-words', receipt.uncertain ? 'text-muted-foreground' : 'text-destructive')} data-message-error={agent}>
   {agentNames.get(agent) || agent} · {t(receipt.uncertain ? 'run.unconfirmed' : 'run.rejected')}：{receipt.error}
 </p>);
}

type RunViewProps = { run: Run; messages: Message[]; round?: number; conversation: ConversationScope; canManage: boolean; onOpenFile: (file: Attachment) => void };

function isActiveRun(run: Run) {
  return run.status === 'running' || run.status === 'waiting';
}

function runDuration(seconds: number, locale: string) {
 const units = [
   ['hour', Math.floor(seconds / 3600)],
   ['minute', Math.floor(seconds / 60) % 60],
   ['second', seconds % 60],
 ] as const;
 return units.filter(([, count]) => count > 0).map(([unit, count]) =>
   new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'short' }).format(count)).join(' ');
}

function RunView({ run, agentName, inline, messages, round, conversation, canManage, onOpenFile }: RunViewProps & {
  agentName: string; inline: boolean;
}) {
 const t = useT();
 const locale = useLocale();
 const [open, setOpen] = useState(false);
 const active = isActiveRun(run);
 // A manual toggle applies to the current phase. Completion starts collapsed.
 const [processOverride, setProcessOverride] = useState<{ active: boolean; open: boolean }>();
 const processOpen = processOverride?.active === active ? processOverride.open : active;
 const processId = useId();
 const { Icon, className } = runSummaryStyles[run.status];
 const status = t(`run.status.${run.status}`);
 const elapsed = run.updated_at - run.created_at;
 const summary = run.status === 'completed' && elapsed > 0 ? t('run.workedFor', { duration: runDuration(elapsed, locale) }) : status;
 const detailsLabel = t('mention.detailsFor', { agent: agentName });
 const processLabel = t(processOpen ? 'run.processCollapse' : 'run.processExpand');
 return <div className={inline ? 'contents' : 'min-w-0'} data-run-id={run.id}>
  <div className="inline-flex min-w-0 max-w-full items-center gap-1">
    <button type="button" title={processLabel} aria-label={`${summary} · ${processLabel}`} aria-expanded={processOpen}
      aria-controls={processId} data-run-summary onClick={() => setProcessOverride({ active, open: !processOpen })} className={cn(
      'inline-flex min-h-8 min-w-0 items-center gap-1.5 rounded-md px-2 text-left transition-colors hover:bg-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
      className,
    )}>
      {!inline && <>
        <Icon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="min-w-0 truncate font-semibold">{agentName}</span>
        <span aria-hidden="true">·</span>
      </>}
      <span className="min-w-0">{summary}</span>
      <ChevronRight className={cn('size-3.5 shrink-0 opacity-70 transition-transform', processOpen && 'rotate-90')} aria-hidden="true" />
    </button>
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={<Button type="button" variant="ghost" size="icon" className="size-8 shrink-0 text-muted-foreground" />}
        aria-label={detailsLabel} title={detailsLabel} data-run-details>
        <Info className="size-3.5" aria-hidden="true" />
      </DialogTrigger>
      <DialogContent showCloseButton={false} className="block max-h-[85dvh] overflow-hidden p-0 sm:max-w-2xl" data-run-detail={run.id}>
       <div className="max-h-[85dvh] overflow-y-auto overflow-x-hidden p-4 [overflow-wrap:anywhere]">
         <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
           <DialogTitle>{agentName} · {t('run.details')}</DialogTitle>
           <DialogDescription className="mt-1 text-muted-foreground">{summary}</DialogDescription>
          </div>
          <DialogClose render={<Button size="icon" variant="ghost" aria-label={t('common.close')} />}><X /></DialogClose>
         </div>
         <RunTokenUsage usage={run.usage} />
         <dl className="my-4 grid grid-cols-[auto_minmax(0,1fr)] gap-2">
          <dt>{t('run.id')}</dt><dd className="break-all">{run.id}</dd>
          <dt>{t('run.harness')}</dt><dd>{run.harness}{run.harness_revision && ` · ${run.harness_revision}`}</dd>
          <dt>{t('run.model')}</dt><dd className="break-all" data-run-model>{run.model ?? t('run.modelUnknown')}</dd>
          <dt>{t('run.clientSession')}</dt><dd className="break-all">{run.session_id}</dd>
          <dt>{t('run.device')}</dt><dd className="break-all">{run.device_id}</dd>
         </dl>
         {open && <RunDetails run={run} messages={messages} round={round} conversation={conversation} canManage={canManage} onOpenFile={file=>{setOpen(false);onOpenFile(file);}} />}
       </div>
      </DialogContent>
    </Dialog>
  </div>
  <div id={processId} role="region" aria-label={t('run.process')} hidden={!processOpen}
    className="min-w-0 basis-full pb-2" data-inline-run-process>
    {processOpen && <RunProcess conversationId={conversation.id} runId={run.id} enabled live={active} />}
  </div>
 </div>;
}

function RunDetails({run,messages,round,conversation,canManage,onOpenFile}:RunViewProps){
 const t=useT();
 const details = useRunDetails(conversation.id, run.id);
 const cancel=useCancelRun(conversation,run.id);
 const active=isActiveRun(run);
 const inputs = details.data?.inputs.filter(input => round === undefined || messages.some(message => message.id === input.message_id)) ?? [];
 const output = details.data?.run.output;
 const error = details.data?.run.error;
 return <>
  {details.isPending ? <Loading /> : details.isError ? <ErrorState error={details.error} /> : <>
   <section className="my-4 grid grid-cols-1 gap-2" aria-label={t('run.inputs')}>
    <h3>{t('run.inputs')} · {inputs.length}</h3>
    {inputs.map(input=>{
     const message=messages.find(m=>m.id===input.message_id);
     return <details key={input.input_id} className="group/input rounded-lg border" data-run-input={input.input_id}>
      <summary className="flex cursor-pointer list-none items-center gap-2 rounded-lg p-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
       <ChevronRight className="size-3.5 shrink-0 transition-transform group-open/input:rotate-90" />
       <span className="line-clamp-2 min-w-0 flex-1">{message?.author_role==='child_conversation' ? `${t('nest.childAuthor')} · ${message.author_name || t('nest.deletedChild')}` : message?.content || input.message_id}</span>
       <span className="hidden shrink-0 text-muted-foreground sm:inline">{fmtTime(input.created_at)}</span>
      </summary>
      <div className="grid grid-cols-1 gap-3 border-t p-3">
       <p className="break-all text-muted-foreground">{t('run.inputId')} · {input.input_id}</p>
       <p className="text-muted-foreground sm:hidden">{fmtTime(input.created_at)}</p>
       {message && <><Markdown>{message.content}</Markdown><MessageFiles files={message.attachments} onOpen={onOpenFile} /></>}
      </div>
     </details>;
    })}
   </section>
   {output&&<Markdown>{output}</Markdown>}
   {error&&<p className="text-destructive">{error}</p>}
   <div className="my-4 grid grid-cols-1 gap-3">{details.data.questions?.map(q=><DecisionCard key={q.request_id} q={q} conversation={conversation} canManage={canManage}/>)}</div>
  </>}
  {canManage&&active&&<Button size="sm" variant="outline" disabled={cancel.isPending} onClick={()=>cancel.mutate()}>{t('run.cancel')}</Button>}
  {cancel.isSuccess&&active&&<p className="mt-2 text-muted-foreground">{t('run.cancelPending')}</p>}
  {cancel.isError&&<ErrorState error={cancel.error}/>}
  <RunEvents conversationId={conversation.id} runId={run.id} live={isActiveRun(run)} />
 </>;
}

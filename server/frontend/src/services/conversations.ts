import type { QueryClient } from '@tanstack/react-query';
import { useQueryClient, useMutation, useQuery, type QueryFilters } from '@tanstack/react-query';
import { useEffect } from 'react';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { useWorkspaceID } from '@/lib/workspace';
import type { Conversation } from '@/lib/types';
import { useCurrentUser } from '@/services/session';
import { useWorkspaces } from '@/services/workspaces';

const keys = {
  list: ['conversations'] as const,
  children: (parent: string) => ['conversations', 'children', parent] as const,
  summary: (id: string) => ['conversations', 'summary', id] as const,
  members: (id: string) => ['conversations', 'members', id] as const,
  candidates: (id: string) => ['conversations', 'member-candidates', id] as const,
};

export const inboxQuery = { queryKey: ['conversation-inbox'] as const };
export type ConversationPerson = components['schemas']['ConversationPerson'];
export type ConversationScope = Pick<Conversation, 'id' | 'parent_conversation_id' | 'issue_id'>;

export function isInvalidConversationRound(round?: number) {
  return round !== undefined && (!Number.isSafeInteger(round) || round <= 0);
}

export function useConversations(enabled = true) {
  return useQuery({
    queryKey: keys.list,
    enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations', { signal })),
    refetchOnWindowFocus: false,
  });
}

export function useInbox() {
  return useQuery({ queryKey: inboxQuery.queryKey, queryFn: ({ signal }) => apiData(api.GET('/api/conversations/inbox', { signal })) });
}

export function useUnreadChildren(id: string, enabled: boolean) {
  return useQuery({
    queryKey: [...inboxQuery.queryKey, 'children', id],
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations/{id}/unread-children', {
      params: { path: { id } }, signal,
    })),
    enabled,
  });
}

export function useMarkInboxRead(id: string | undefined, seq: number) {
  const client = useQueryClient();
  useEffect(() => {
    if (!id || seq <= 0) return;
    const request = new AbortController();
    let sent = false;
    const mark = () => {
      if (sent || document.visibilityState !== 'visible') return;
      sent = true;
      void api.PUT('/api/conversations/{id}/read', {
        params: { path: { id } }, body: { message_seq: seq }, signal: request.signal,
      }).then(() => {
        if (!request.signal.aborted) void client.invalidateQueries(inboxQuery);
      }).catch(() => { sent = false; });
    };
    mark();
    document.addEventListener('visibilitychange', mark);
    return () => {
      request.abort();
      document.removeEventListener('visibilitychange', mark);
    };
  }, [client, id, seq]);
}

export function useConversationMembers(id: string) {
  return useQuery({
    queryKey: keys.members(id), enabled: !!id,
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations/{id}/members', { params: { path: { id } }, signal })),
  });
}

export function useConversationMemberCandidates(id: string, enabled: boolean) {
  return useQuery({
    queryKey: keys.candidates(id), enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations/{id}/member-candidates', { params: { path: { id } }, signal })),
  });
}

export function useChangeConversationMember(id: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ user_id, add }: { user_id: string; add: boolean }) => {
      const params = { path: { id, user_id } };
      return apiData(add ? api.PUT('/api/conversations/{id}/members/{user_id}', { params })
        : api.DELETE('/api/conversations/{id}/members/{user_id}', { params }));
    },
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: keys.members(id) }),
        client.invalidateQueries({ queryKey: keys.candidates(id) }),
      ]);
    },
  });
}

export function useCanManageConversation(conversation?: Conversation) {
  const user = useCurrentUser().data;
  const workspaceID = useWorkspaceID();
  const workspace = useWorkspaces(false).data?.find(workspace => workspace.workspace_id === workspaceID);
  return !!conversation && (conversation.user_id === user?.id || workspace?.role === 'admin');
}

export const coordinationPlansKey = (id: string) => ['conversations', 'plans', id] as const;

export function useCoordinationPlans(id: string, enabled: boolean) {
  return useQuery({
    queryKey: coordinationPlansKey(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations/{id}/plans', { params: { path: { id } }, signal })),
    enabled,
  });
}

export function useChildren(parent: string, enabled = true) {
  return useQuery({
    queryKey: keys.children(parent),
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations', { params: { query: { parent_conversation_id: parent } }, signal })),
    enabled,
    refetchOnWindowFocus: false,
  });
}

export function useConversation(id: string, round?: number) {
  return useQuery({
    queryKey: round === undefined ? keys.summary(id) : [...keys.summary(id), 'round', round],
    queryFn: ({ signal }) => apiData(api.GET('/api/conversations/{id}', {
      params: { path: { id }, query: { view: 'summary', round } }, signal,
    })),
    enabled: !!id && !isInvalidConversationRound(round),
    refetchOnWindowFocus: false,
  });
}

export function conversationChangeQueries(id?: string, parent?: string): QueryFilters[] {
  const list = { queryKey: parent ? keys.children(parent) : keys.list, exact: true };
  const lists = [list, inboxQuery, ...(parent ? [{ queryKey: keys.summary(parent), exact: true }] : [])];
  return id ? [{ queryKey: keys.summary(id) }, ...lists] : lists;
}

export function invalidateConversation(queryClient: QueryClient, conversation: ConversationScope) {
  if (conversation.issue_id) {
    void queryClient.invalidateQueries({ queryKey: ['issues'] });
  }
  for (const filter of conversationChangeQueries(conversation.id, conversation.parent_conversation_id)) {
    void queryClient.invalidateQueries(filter);
  }
}

export async function createConversation(queryClient: QueryClient, mode: Conversation['mode']) {
  const { conversation } = await apiData(api.POST('/api/conversations', { body: { mode } }));
  invalidateConversation(queryClient, conversation);
  return conversation;
}

export async function sendConversationMessage(queryClient: QueryClient, conversation: ConversationScope, input: {
  prompt: string;
  targets: string[];
  users: string[];
  attachmentIds: string[];
  createItem?: boolean;
}) {
  await apiData(api.POST('/api/conversations/{id}/messages', {
    params: { path: { id: conversation.id } },
    body: { prompt: input.prompt, to_agent_ids: input.targets, to_user_ids: input.users, attachment_ids: input.attachmentIds, create_item: input.createItem },
  }));
  invalidateConversation(queryClient, conversation);
}

export function useRenameConversation(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (title: string) => apiData(api.PATCH('/api/conversations/{id}', { params: { path: { id } }, body: { title } })),
    onSuccess: conversation => invalidateConversation(queryClient, conversation),
  });
}

export function useSetConversationResolved(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (resolved: boolean) => apiData(api.POST(resolved ? '/api/conversations/{id}/resolve' : '/api/conversations/{id}/reopen', {
      params: { path: { id } },
    })),
    onSuccess: conversation => invalidateConversation(queryClient, conversation),
  });
}

export function useDeleteConversation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (conversation: ConversationScope & Pick<Conversation, 'mode'>) =>
      apiData(api.DELETE('/api/conversations/{id}', {
        params: { path: { id: conversation.id }, query: conversation.mode === 'collaborative' ? { recursive: true } : undefined },
      })),
    onSuccess: (_, conversation) => invalidateConversation(queryClient, conversation),
  });
}

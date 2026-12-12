import { useQueryClient, useInfiniteQuery, useMutation, useQuery, type QueryFilters } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { invalidateConversation } from '@/services/conversations';
import type { IssueViewFilters } from '@/services/views';

export type ItemTag = components['schemas']['ItemTag'];
export type Issue = components['schemas']['Issue'];
export type IssueDetail = components['schemas']['IssueDetail'];
export type CreateItemComment = components['schemas']['CreateItemCommentRequest'];
export type IssueUpdate = components['schemas']['IssueUpdate'];
const key = (id: number) => ['issues', 'detail', id] as const;
const issuePath = (id: number) => ({ issue_id: String(id) });

export function useIssues(filter: IssueViewFilters, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: ['issues', 'list', filter],
    enabled,
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/issues', {
      params: { query: { filters: filter.length ? JSON.stringify(filter) : undefined, before: pageParam } },
      signal,
    })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    refetchOnWindowFocus: false,
  });
}

export function useIssueFilterPeople() {
  return useQuery({
    queryKey: ['issue-filter-people'],
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/filter-people', { signal })),
  });
}

const itemTagsQuery = { queryKey: ['item-tags'] as const, exact: true };
export const itemTagChangeQueries: QueryFilters[] = [itemTagsQuery, { queryKey: ['issues'] }];

export function useItemTags(enabled = true) {
  return useQuery({
    ...itemTagsQuery,
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/tags', { signal })),
    enabled,
    staleTime: 60_000,
  });
}

export function useChangeItemTag(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (change: { name: string } | { tagID: string }) => {
      const path = issuePath(id);
      if ('name' in change) {
        await apiData(api.PUT('/api/issues/{issue_id}/tags', { params: { path }, body: { name: change.name } }));
      } else {
        await apiData(api.DELETE('/api/issues/{issue_id}/tags/{tag_id}', { params: { path: { ...path, tag_id: change.tagID } } }));
      }
    },
    onSuccess: () => Promise.all(itemTagChangeQueries.map(filter => client.invalidateQueries(filter))),
  });
}

export function useIssue(id: number) {
  return useQuery({
    queryKey: key(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/{issue_id}', { params: { path: issuePath(id) }, signal })),
    enabled: id >= 10000000 && id <= 99999999,
    refetchOnWindowFocus: false,
  });
}

export function useIssueUpdates(id: number, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...key(id), 'updates'],
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/issues/{issue_id}/updates', { params: { path: issuePath(id), query: { before: pageParam } }, signal })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    enabled,
    refetchOnWindowFocus: false,
  });
}

export function useCreateItemComment(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateItemComment) => apiData(api.POST('/api/issues/{issue_id}/comments', {
      params: { path: issuePath(id) }, body,
    })),
    onSuccess: () => Promise.all([
      client.invalidateQueries({ queryKey: key(id) }),
      client.invalidateQueries(itemInboxQuery),
    ]),
  });
}

export function useIssueUpdate(id: number, update?: string) {
  return useQuery({
    queryKey: [...key(id), 'update', update],
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/{issue_id}/updates/{update_id}', { params: { path: { ...issuePath(id), update_id: update ?? '' } }, signal })),
    enabled: !!update,
    refetchOnWindowFocus: false,
  });
}

export function useIssueVersions(id: number, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...key(id), 'versions'],
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/issues/{issue_id}/versions', { params: { path: issuePath(id), query: { before: pageParam } }, signal })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    enabled,
    refetchOnWindowFocus: false,
  });
}

export function useIssueVersion(id: number, version?: number) {
  return useQuery({
    queryKey: [...key(id), 'version', version],
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/{issue_id}/versions/{version}', {
      params: { path: { ...issuePath(id), version: String(version) } }, signal,
    })),
    enabled: version !== undefined,
    refetchOnWindowFocus: false,
  });
}

export function useCreateIssue() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: components['schemas']['CreateIssueRequest']) => apiData(api.POST('/api/issues', { body })),
    onSuccess: ({ issue }) => {
      if (issue.conversation_id) invalidateConversation(queryClient, { id: issue.conversation_id });
      void queryClient.invalidateQueries({ queryKey: ['issues', 'list'] });
    },
  });
}

export function useEditIssueBody(id: number) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: components['schemas']['IssueBodyRequest']) => apiData(api.PATCH('/api/issues/{issue_id}/body', { params: { path: issuePath(id) }, body })),
    onSuccess: body => {
      queryClient.setQueryData<IssueDetail>(key(id), previous => previous && ({
        issue: { ...previous.issue, version: body.version },
        body,
      }));
      void queryClient.invalidateQueries({ queryKey: key(id) });
    },
  });
}

export function useBindIssue() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: number } & components['schemas']['BindIssueConversation']) =>
      apiData(api.PUT('/api/issues/{issue_id}/conversation', { params: { path: issuePath(id) }, body })),
    onSuccess: data => {
      client.setQueryData(key(data.issue.issue_id), data);
      if (data.issue.conversation_id) invalidateConversation(client, { id: data.issue.conversation_id, issue_id: data.issue.issue_id });
      void client.invalidateQueries({ queryKey: ['issues', 'list'] });
    },
  });
}

export function useIssueState(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (close: boolean) => apiData(api.POST(close ? '/api/issues/{issue_id}/close' : '/api/issues/{issue_id}/reopen', { params: { path: issuePath(id) } })),
    onSuccess: data => {
      client.setQueryData(key(id), data);
      void client.invalidateQueries({ queryKey: ['issues', 'list'] });
    },
  });
}

export function useDeleteIssue(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => apiData(api.DELETE('/api/issues/{issue_id}', { params: { path: issuePath(id) } })),
    onSuccess: () => { void client.invalidateQueries({ queryKey: ['issues'] }); },
  });
}

const relationsKey = (id: number) => [...key(id), 'relations'] as const;

export function useItemRelations(id: number) {
  return useQuery({
    queryKey: relationsKey(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/{issue_id}/relations', { params: { path: issuePath(id) }, signal })),
  });
}

export function useChangeItemRelation(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ relatedID, link }: { relatedID: number; link: boolean }) => {
      const options = { params: { path: { ...issuePath(id), related_id: String(relatedID) } } };
      return link ? apiData(api.PUT('/api/issues/{issue_id}/relations/{related_id}', options))
        : apiData(api.DELETE('/api/issues/{issue_id}/relations/{related_id}', options));
    },
    onSuccess: (_, { relatedID }) => Promise.all([id, relatedID].map(item =>
      client.invalidateQueries({ queryKey: relationsKey(item) }))),
  });
}

export type ItemFollowLevel = components['schemas']['SetItemFollowerRequest']['level'];

const followersKey = (id: number) => [...key(id), 'followers'] as const;
export const itemInboxQuery = { queryKey: ['item-inbox'] as const, exact: true };

export function useItemFollowers(id: number) {
  return useQuery({
    queryKey: followersKey(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/{issue_id}/followers', { params: { path: issuePath(id) }, signal })),
  });
}

export function useSetItemFollower(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ userID, level }: { userID: string; level?: ItemFollowLevel }) => {
      const params = { path: { ...issuePath(id), user_id: userID } };
      return level ? apiData(api.PUT('/api/issues/{issue_id}/followers/{user_id}', { params, body: { level } }))
        : apiData(api.DELETE('/api/issues/{issue_id}/followers/{user_id}', { params }));
    },
    onSuccess: () => Promise.all([
      client.invalidateQueries({ queryKey: ['issues'] }),
      client.invalidateQueries(itemInboxQuery),
    ]),
  });
}

export function useItemInbox() {
  return useQuery({
    ...itemInboxQuery,
    queryFn: ({ signal }) => apiData(api.GET('/api/issues/inbox', { signal })),
  });
}

export function useReadItemInbox() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, seq, kind }: { id: number; seq: number; kind: ItemFollowLevel }) => apiData(api.PUT('/api/issues/{issue_id}/inbox/read', {
      params: { path: issuePath(id) },
      body: { activity_seq: seq, kind },
    })),
    onSuccess: () => client.invalidateQueries(itemInboxQuery),
  });
}

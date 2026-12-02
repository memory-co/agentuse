import { useQueryClient, useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { invalidateConversation } from '@/services/conversations';

export type Issue = components['schemas']['Issue'];
export type IssueDetail = components['schemas']['IssueDetail'];
export type IssueUpdate = components['schemas']['IssueUpdate'];
const key = (id: number) => ['issues', 'detail', id] as const;
const issuePath = (id: number) => ({ issue_id: String(id) });

export function useIssues(parent?: number) {
  return useInfiniteQuery({
    queryKey: ['issues', 'list', parent],
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/issues', { params: { query: { before: pageParam, parent_issue_id: parent } }, signal })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    refetchOnWindowFocus: false,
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
      invalidateConversation(queryClient, { id: issue.conversation_id });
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

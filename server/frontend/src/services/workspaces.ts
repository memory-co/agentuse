import { useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { queryClient } from '@/lib/query';

export type Workspace = components['schemas']['Workspace'];

const key = ['workspaces'] as const;

export function useWorkspaces() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) => apiData(api.GET('/api/workspaces', { signal })),
  }, queryClient);
}

export function useCreateWorkspace() {
  return useMutation({
    mutationFn: (name: string) => apiData(api.POST('/api/workspaces', { body: { name } })),
    onSuccess: workspace => queryClient.setQueryData<Workspace[]>(key, items => [...(items ?? []), workspace]),
  }, queryClient);
}

export function refreshWorkspaces() {
  return queryClient.invalidateQueries({ queryKey: key, exact: true });
}

export function useRenameWorkspace(workspace_id: string) {
  return useMutation({
    mutationFn: (name: string) =>
      apiData(api.PATCH('/api/workspaces/{workspace_id}', { params: { path: { workspace_id } }, body: { name } })),
    onSuccess: updated => queryClient.setQueryData<Workspace[]>(key, items => items?.map(
      item => item.workspace_id === workspace_id ? updated : item,
    )),
  }, queryClient);
}

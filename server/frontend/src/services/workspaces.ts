import { useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { queryClient, workspacesKey as key } from '@/lib/query';

export type Workspace = components['schemas']['Workspace'];

export type ItemDefinition = components['schemas']['UpdateItemDefinitionRequest'];

export function useWorkspaces(enabled = true) {
  return useQuery({
    queryKey: key,
    enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/workspaces', { signal })),
  }, queryClient);
}

export function useCreateWorkspace() {
  return useMutation({
    mutationFn: (name: string) => apiData(api.POST('/api/workspaces', { body: { name } })),
    onSuccess: workspace => queryClient.setQueryData<Workspace[]>(key, items => [...(items ?? []), workspace]),
  }, queryClient);
}

export function useUpdateItemDefinition(id: string) {
  return useMutation({
    mutationFn: (body: ItemDefinition) => apiData(api.PUT('/api/workspaces/{workspace_id}/item-definition', {
      params: { path: { workspace_id: id } }, body,
    })),
    onSuccess: workspace => queryClient.setQueryData<Workspace[]>(key, items =>
      items?.map(item => item.workspace_id === workspace.workspace_id ? workspace : item)),
  }, queryClient);
}

export function refreshWorkspaces() {
  return queryClient.invalidateQueries({ queryKey: key, exact: true });
}

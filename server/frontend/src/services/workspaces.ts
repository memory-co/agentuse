import { useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData, getResource, type Resource } from '@/api/client';
import type { components } from '@/api/schema';
import { queryClient, workspacesKey as key } from '@/lib/query';

export type Workspace = components['schemas']['Workspace'];

export type ItemDefinition = components['schemas']['UpdateItemDefinitionRequest'];

type Namespace = Resource<
  { displayName: string; itemName: string; itemCode: string; itemIcon: string; navigation?: Workspace['navigation'] },
  { role: Workspace['role'] }
>;

export function useWorkspaces(enabled = true) {
  return useQuery({
    queryKey: key,
    enabled,
    queryFn: async ({ signal }) => {
      const { items } = await getResource<{ items: Namespace[] }>('/api/v1/namespaces', signal);
      return items.map(({ metadata, spec, status }): Workspace => ({
        workspace_id: metadata.name, name: spec.displayName, role: status.role,
        item_code: spec.itemCode, item_name: spec.itemName, item_icon: spec.itemIcon, navigation: spec.navigation ?? [],
        created_at: Date.parse(metadata.creationTimestamp) / 1000,
      }));
    },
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

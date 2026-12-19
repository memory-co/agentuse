import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getResource, writeResource, type Resource } from '@/api/client';
import { useWorkspaceID } from '@/lib/workspace';

import type { ViewFilters } from '@/services/views';

type Node = Resource<{
  type: 'machine' | 'container'; provider: string; management: 'managed' | 'observed'; parentRef?: string;
}, {
  phase: string; owner?: string; sn?: string; expiresAt?: number; conditions?: string[];
  capabilities: Record<string, boolean>; connections: { deviceID: string; pending: boolean; targetLocked: boolean; connected: boolean }[];
  containers: { name: string; state: string }[]; externalIdentity?: string[];
}>;
type Operation = {
  id: string; action: string; actorType: string; actorID: string; status: string; createdAt: number;
};
type Write = { path: string; method?: 'POST' | 'DELETE'; body?: unknown };
function useNodeList(filters: ViewFilters, enabled: boolean) {
  const query = filters.length ? '?filters=' + encodeURIComponent(JSON.stringify(filters)) : '';
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'list', filters],
    queryFn: async ({ signal }) => {
      const list = await getResource<{ items: Node[] }>('/api/nodes' + query, signal);
      return list.items.map(node => ({ ...node, id: node.metadata.name }));
    },
    enabled,
    refetchInterval: query => query.state.data?.some(n => ['Pending', 'Deleting'].includes(n.status.phase)) ? 2500 : false,
  });
}

export function useNodes(filters: ViewFilters, enabled: boolean) {
  const client = useQueryClient();
  const key = ['nodes', useWorkspaceID()];
  const nodes = useNodeList(filters, enabled);
  // Keep the full inventory for parent navigation and client binding, even
  // when the current view hides a connection's node.
  const inventory = useNodeList([], enabled && !!filters.length);
  const profiles = useQuery({
    queryKey: [...key, 'profiles'],
    queryFn: ({ signal }) => getResource<{ name: string; provider: string; region: string }[]>('/api/cloudprofiles', signal),
  });
  const write = useMutation({
    mutationFn: ({ path, method = 'POST', body }: Write) => writeResource(path, method, body),
    onSuccess: () => client.invalidateQueries({ queryKey: key }),
  });
  return { nodes, profiles, write, inventory: filters.length ? inventory : nodes,
    refresh: () => client.invalidateQueries({ queryKey: key }) };
}
export function useNodeEvents(name: string, phase: string) {
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'events', name, phase],
    queryFn: ({ signal }) => getResource<Operation[]>(`/api/nodes/${name}/events`, signal),
    enabled: !!name,
  });
}

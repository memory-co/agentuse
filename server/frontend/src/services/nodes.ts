import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchFile, getResource, writeResource, type Resource } from '@/api/client';
import { useWorkspaceID } from '@/lib/workspace';

import type { ViewFilters } from '@/services/views';

export type NodeProcess = {
  kind: string; name: string; state?: string; pid?: number; startedAt?: number;
  restarts: number; cpuPercent?: number; rssBytes?: number;
};
export type Node = Resource<{
  category?: string; providerRef?: string; region?: string; type: 'machine' | 'container' | 'process'; pid?: number; command?: string; cwd?: string; containerID?: string; provider: string; management: 'managed' | 'observed'; parentRef?: string;
}, {
  system?: boolean; process?: NodeProcess;
  phase: string; owner?: string; sn?: string; expiresAt?: number; conditions?: string[];
  capabilities: Record<string, boolean>; connections: { deviceID: string; pending: boolean; targetLocked: boolean; connected: boolean }[];
  containers: { name: string; state: string }[]; externalIdentity?: string[]; externalID?: string;
}>;
type Operation = {
  id: string; action: string; actorType: string; actorID: string; status: string; createdAt: number;
};
type Write = { path: string; method?: 'POST' | 'DELETE'; body?: unknown };
function useNodeList(filters: ViewFilters, enabled: boolean, category?: string) {
  const params = new URLSearchParams();
  if (filters.length) params.set('filters', JSON.stringify(filters));
  if (category) params.set('category', category);
  const query = params.size ? '?' + params : '';
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'list', filters, category],
    queryFn: async ({ signal }) => {
      const list = await getResource<{ items: Node[] }>('/api/nodes' + query, signal);
      return list.items.map(node => ({ ...node, id: node.metadata.name }));
    },
    enabled,
    refetchInterval: query => query.state.data?.some(n => ['Pending', 'Deleting'].includes(n.status.phase)) ? 2500
      : query.state.data?.some(n => n.status.process && n.status.phase !== 'Stopped') ? 5000 : false,
  });
}

export function useNodes(filters: ViewFilters, enabled: boolean, category?: string) {
  const client = useQueryClient();
  const key = ['nodes', useWorkspaceID()];
  const nodes = useNodeList(filters, enabled, category);
  const scoped = !!(filters.length || category);
  // Keep the full inventory for parent navigation and client binding, even
  // when the current view hides a connection's node.
  const inventory = useNodeList([], enabled && scoped);
  const write = useMutation({
    mutationFn: ({ path, method = 'POST', body }: Write) => writeResource(path, method, body),
    onSuccess: (_, { path }) => Promise.all([
      client.invalidateQueries({ queryKey: key }),
      client.invalidateQueries({ queryKey: ['channels'] }),
      ...(path.includes('/connections') ? [client.invalidateQueries({ queryKey: ['devices'] })] : []),
    ]),
  });
  return { nodes, write, inventory: scoped ? inventory : nodes,
    refresh: () => client.invalidateQueries({ queryKey: key }) };
}
export function useProcessLogs(name: string, enabled: boolean) {
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'logs', name],
    queryFn: async ({ signal }) => (await fetchFile('/api/nodes/' + encodeURIComponent(name) + '/logs', signal)).text(),
    enabled, refetchInterval: 5000,
  });
}
export function useNodeEvents(name: string, phase: string, pid?: number) {
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'events', name, phase, pid],
    queryFn: ({ signal }) => getResource<Operation[]>(`/api/nodes/${name}/events`, signal),
    enabled: !!name,
  });
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { getResource, writeResource, type Resource } from '@/api/client';
import { useWorkspaceID } from '@/lib/workspace';

type Node = Resource<{
  type: string; provider: string; management: string; parentRef?: string;
}, {
  phase: string; owner?: string; sn?: string; expiresAt?: number; conditions?: string[];
  capabilities: Record<string, boolean>; connections: { deviceID: string; connected: boolean }[];
  containers: { name: string; state: string }[]; externalIdentity?: string[];
}>;
type Operation = {
  id: string; action: string; actorType: string; actorID: string; status: string; createdAt: number;
};
type Write = { path: string; method?: 'POST' | 'DELETE'; body?: unknown };
export function useNodes() {
  const client = useQueryClient();
  const key = ['nodes', useWorkspaceID()];
  const nodes = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) => (await getResource<{ items: Node[] }>('/api/nodes', signal)).items,
    refetchInterval: query => query.state.data?.some(n => ['Pending', 'Deleting'].includes(n.status.phase)) ? 2500 : false,
  });
  const profiles = useQuery({
    queryKey: [...key, 'profiles'],
    queryFn: ({ signal }) => getResource<{ name: string; provider: string; region: string }[]>('/api/cloudprofiles', signal),
  });
  const write = useMutation({
    mutationFn: ({ path, method = 'POST', body }: Write) => writeResource(path, method, body),
    onSuccess: () => client.invalidateQueries({ queryKey: key }),
  });
  return { nodes, profiles, write };
}
export function useNodeEvents(name: string, phase: string) {
  return useQuery({
    queryKey: ['nodes', useWorkspaceID(), 'events', name, phase],
    queryFn: ({ signal }) => getResource<Operation[]>(`/api/nodes/${name}/events`, signal),
    enabled: !!name,
  });
}

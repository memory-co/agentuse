import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { agentChangeQueries } from './agents';

export type Grant = components['schemas']['AccessGrant'];
export type ResourceKind = 'agents' | 'devices' | 'assets';
export type AccessInfo = Pick<components['schemas']['Agent'], 'visibility' | 'access_role' | 'shared'>;

export function canUse(resource: AccessInfo) {
  return resource.access_role === 'user' || resource.access_role === 'editor' || resource.access_role === 'owner';
}

// Creation keeps the grant list in the form until the resource is created.
export function useResourceAccess(kind: ResourceKind, id?: string) {
  const client = useQueryClient();
  const path = `/api/${kind}/{id}/access` as const;
  const params = { path: { id: id ?? '' } };
  const query = useQuery({
    queryKey: ['access', kind, id],
    queryFn: ({ signal }) => apiData(api.GET(path, { params, signal })),
    enabled: !!id,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const save = useMutation({
    mutationFn: (access: Grant[]) => apiData(api.PUT(path, { params, body: { access } })),
    onSuccess: () => {
      const queries = kind === 'agents' ? agentChangeQueries(id) : [{ queryKey: [kind] }];
      for (const filter of queries) void client.invalidateQueries(filter);
    },
  });
  return { query, save };
}

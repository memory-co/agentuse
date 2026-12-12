import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { agentChangeQueries } from './agents';

export type Grant = components['schemas']['AccessGrant'];
export type ResourceKind = 'agents' | 'devices' | 'assets' | 'pages' | 'deviceports';
export type AccessInfo = Pick<components['schemas']['Agent'], 'namespace_role' | 'access_role' | 'shared'>;

export function canUse(resource: AccessInfo) {
  return resource.access_role === 'user' || resource.access_role === 'editor' || resource.access_role === 'owner';
}

export function canUseInNamespace(resource: AccessInfo) {
  return resource.namespace_role === 'user' || resource.namespace_role === 'editor';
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
      const queries = kind === 'agents' ? agentChangeQueries(id) : [{ queryKey: [kind === 'deviceports' ? 'devices' : kind] }];
      for (const filter of queries) void client.invalidateQueries(filter);
    },
  });
  return { query, save };
}

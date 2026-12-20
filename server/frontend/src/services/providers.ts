import { useQuery } from '@tanstack/react-query';
import { getResource, sendResource, type Resource } from '@/api/client';
import { useWorkspaceID } from '@/lib/workspace';

export type Adapter = Resource<{
  name: string; displayName: string; version: string; defaultRegion: string; accountRequired: boolean;
  authTypes: { name: string; fields: string[] }[];
  options: { name: string; required: boolean; discovery: boolean }[];
  resources: Partial<Record<'machine' | 'container', string[]>>;
}, { available: boolean; missing?: string[] }>;

export function useAdapters(enabled = true) {
  return useQuery({
    queryKey: ['provider-adapters', useWorkspaceID()],
    queryFn: async ({ signal }) => (await getResource<{ items: Adapter[] }>('/api/provideradapters', signal)).items,
    enabled,
  });
}

export type Provider = Resource<{
  type: string; account: string; regions?: string[]; authType: string;
  options?: Record<string, string>; manage?: boolean;
}, { state: string; verifiedAt?: number }> & { metadata: { resourceVersion: string } };

export function useProviders(enabled = true) {
  return useQuery({
    queryKey: ['providers', useWorkspaceID()],
    queryFn: async ({ signal }) => (await getResource<{ items: Provider[] }>('/api/providers', signal)).items,
    enabled,
  });
}

export const providerPath = (name: string) => '/api/providers/' + encodeURIComponent(name);
export type Candidate = {
  name: string; id: string; sn: string; phase: string; scope: string; imported: boolean;
  type: 'machine' | 'container'; region: string; nodeName?: string; privateIP?: string;
  publicIP?: string; zone?: string; model?: string;
};
export type Inventory = {
  fetchedAt: number;
  scopes: { region: string; type: Candidate['type']; failed?: boolean; fetchedAt: number }[];
  items: Candidate[];
};

export function useInventory(provider: Provider) {
  return useQuery({
    queryKey: ['provider-inventory', useWorkspaceID(), provider.metadata.uid, provider.metadata.resourceVersion],
    queryFn: ({ signal }) => getResource<Inventory>(providerPath(provider.metadata.name) + '/inventory', signal),
    gcTime: 0,
  });
}

export async function refreshInventory(name: string, region: string, type: string) {
  await sendResource(providerPath(name) + '/discover', 'POST', { region, type });
}

export async function importSelected(name: string, selection: { category?: string; ids: string[] }):
Promise<{ addedIDs?: string[]; added: number; updated: number; skipped: number }> {
  const res = await sendResource(providerPath(name) + '/import', 'POST', selection);
  return res.json();
}

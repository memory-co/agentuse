import { useQuery } from '@tanstack/react-query';
import { getResource, sendResource, type Resource } from '@/api/client';
import { useWorkspaceID } from '@/lib/workspace';

export type Cloud = 'aws' | 'aliyun' | 'gcp';
export type Provider = Resource<{
  type: Cloud; account: string; regions: string[]; authType: string;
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
export type Candidate = { name: string; id: string; sn: string; phase: string; scope: string; imported: boolean };
type Selection = { region: string; type: string };

export async function discover(name: string, selection: Selection): Promise<Candidate[]> {
  const res = await sendResource(providerPath(name) + '/discover', 'POST', selection);
  return (await res.json()).items;
}

export async function importSelected(name: string, selection: Selection & { category?: string; ids: string[] }):
Promise<{ added: number; updated: number; skipped: number }> {
  const res = await sendResource(providerPath(name) + '/import', 'POST', selection);
  return res.json();
}

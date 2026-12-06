import { useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';

type DTO = components['schemas'];
export type ModelUsage = DTO['ModelUsage'];

export function useExploreOverview(enabled: boolean) {
  return useQuery({
    queryKey: ['explore-overview'],
    queryFn: ({ signal }) => apiData(api.GET('/api/explore/overview', { signal })),
    enabled,
    refetchOnWindowFocus: false,
  });
}

export function useModelUsage() {
  return useQuery({ queryKey: ['models'], queryFn: ({ signal }) => apiData(api.GET('/api/models', { signal })) });
}

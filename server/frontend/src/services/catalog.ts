import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';

type DTO = components['schemas'];
export type AssetReference = DTO['AssetReference'];
export type ModelUsage = DTO['ModelUsage'];
export type SavedIssueView = DTO['IssueView'];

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

export function useAssetReferences() {
  return useQuery({ queryKey: ['assets'], queryFn: ({ signal }) => apiData(api.GET('/api/assets', { signal })) });
}

export function useAddAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: DTO['CreateAssetReference']) => apiData(api.POST('/api/assets', { body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['assets'] }),
  });
}

export function useDropAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => apiData(api.DELETE('/api/assets/{id}', { params: { path: { id } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['assets'] }),
  });
}

export function useSavedIssueViews() {
  return useQuery({ queryKey: ['issues', 'views'], queryFn: ({ signal }) => apiData(api.GET('/api/issues/views', { signal })) });
}

export function useSaveIssueView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: DTO['SaveIssueView']) => apiData(api.POST('/api/issues/views', { body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['issues', 'views'] }),
  });
}

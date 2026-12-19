import { activeCategory } from '@/lib/workspace';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData, multipartBody } from '@/api/client';
import type { ViewFilters } from '@/services/views';
import type { components } from '@/api/schema';

type DTO = components['schemas'];
export type Asset = DTO['Asset'];
export type AssetVersion = DTO['AssetVersion'];

const assetKey = ['assets'] as const;

export function useAssets(filters: ViewFilters = [], enabled = true, category?: string) {
  return useQuery({
    queryKey: filters.length || category ? [...assetKey, 'list', filters, category] : assetKey,
    queryFn: ({ signal }) => apiData(api.GET('/api/assets', {
      signal, params: { query: { category, filters: filters.length ? JSON.stringify(filters) : undefined } },
    })),
    enabled,
  });
}

export function useAsset(id: string, placeholderData?: Asset) {
  return useQuery({
    queryKey: [...assetKey, 'detail', id],
    queryFn: ({ signal }) => apiData(api.GET('/api/assets/{id}', { signal, params: { path: { id } } })),
    placeholderData, enabled: !!id,
  });
}

export function useAssetVersions(id: string, enabled = true) {
  return useQuery({
    queryKey: [...assetKey, id, 'versions'], enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/assets/{id}/versions', { params: { path: { id } }, signal })),
  });
}

export function useAddAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: DTO['CreateAsset']) => apiData(api.POST('/api/assets', { body: { ...body, category: activeCategory('asset') } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKey }),
  });
}

export function useUploadAsset() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ access, ...body }: Pick<Asset, 'name' | 'kind' | 'description' | 'code'> & { file: File; access: DTO['AccessGrant'][] }) =>
      apiData(api.POST('/api/assets/upload', { body: { ...body, category: activeCategory('asset'), access: JSON.stringify(access) }, bodySerializer: multipartBody })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKey }),
  });
}

export function usePublishAssetVersion(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: { file: File; base_version: number }) => apiData(api.POST('/api/assets/{id}/versions', {
      params: { path: { id } },
      body,
      bodySerializer: ({ file, base_version }) => multipartBody({ file, base_version: String(base_version) }),
    })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKey }),
  });
}

export function useDropAsset(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => apiData(api.DELETE('/api/assets/{id}', { params: { path: { id } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assetKey }),
  });
}

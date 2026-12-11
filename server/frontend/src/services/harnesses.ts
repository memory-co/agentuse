import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData, downloadFile, multipartBody } from '@/api/client';

const key = ['harness-catalog'] as const;
export const harnessCatalogQuery = { queryKey: key, exact: true };

export function useHarnessCatalog() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) => apiData(api.GET('/api/harnesses/catalog', { signal })),
  });
}

export function usePublishHarness() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (file: File) => apiData(api.POST('/api/harnesses/catalog', { body: { file }, bodySerializer: multipartBody })),
    onSuccess: () => queryClient.invalidateQueries(harnessCatalogQuery),
  });
}

export function useSelectHarness() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, version }: { id: string; version: string }) =>
      apiData(api.PUT('/api/harnesses/catalog/{id}/selection', { params: { path: { id } }, body: { version_id: version } })),
    onSuccess: () => queryClient.invalidateQueries(harnessCatalogQuery),
  });
}

export function useDownloadHarness() {
  return useMutation({
    mutationFn: ({ name, version, id }: { name: string; version: string; id: string }) =>
      downloadFile('/api/harnesses/versions/' + encodeURIComponent(id) + '/archive', name + '-' + version + '.zip'),
  });
}

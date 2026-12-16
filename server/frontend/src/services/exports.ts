import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';

const exportsQuery = { queryKey: ['server-exports'] as const };

export function useServerExports() {
  const client = useQueryClient();
  const refresh = () => client.invalidateQueries(exportsQuery);
  const jobs = useQuery({
    ...exportsQuery,
    queryFn: ({ signal }) => apiData(api.GET('/api/exports', { signal })),
    refetchInterval: query => query.state.data?.some(job => job.status === 'running') ? 2000 : false,
  });
  const start = useMutation({
    mutationFn: (include: boolean) => apiData(api.POST('/api/exports', { body: { include_attachments: include } })),
    onSettled: refresh,
  });
  const remove = useMutation({
    mutationFn: (id: string) => apiData(api.DELETE('/api/exports/{id}', { params: { path: { id } } })),
    onSettled: refresh,
  });
  return { jobs, start, remove };
}

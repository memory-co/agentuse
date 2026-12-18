import { useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';

export function useDecisions(user: string, view: 'count' | 'pending' | 'replied', page = 1) {
  return useQuery({
    queryKey: ['my-decisions', user, view, page],
    queryFn: ({ signal }) => apiData(api.GET('/api/me/decisions', {
      params: { query: { view, page } }, signal,
    })),
    refetchInterval: view === 'count' ? 30000 : view === 'pending' ? 5000 : false,
    gcTime: 0,
  });
}

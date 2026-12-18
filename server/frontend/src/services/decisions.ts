import { useQuery } from '@tanstack/react-query';
import type { ViewFilters } from '@/services/views';
import { api, apiData } from '@/api/client';

export function useDecisions(user: string, view: 'count' | 'all', page = 1, filters: ViewFilters = [], enabled = true) {
  return useQuery({
    queryKey: ['my-decisions', user, view, page, filters],
    enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/me/decisions', {
      params: { query: { view, page, filters: filters.length ? JSON.stringify(filters) : undefined } }, signal,
    })),
    refetchInterval: view === 'count' ? 30000 : 5000,
    gcTime: 0,
  });
}

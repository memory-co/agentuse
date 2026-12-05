import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import { orderedNavigation, type NavigationSurface } from '@/lib/navigation';

export function useNavigationView(surface: NavigationSurface) {
  const queryClient = useQueryClient();
  const key = ['navigation-view', surface] as const;
  const params = { path: { surface } };
  const view = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => apiData(api.GET('/api/views/navigation/{surface}', { params, signal })),
  });
  const save = useMutation({
    mutationFn: (items: string[]) => apiData(api.PUT('/api/views/navigation/{surface}', { params, body: { items } })),
    onSuccess: async saved => {
      await queryClient.cancelQueries({ queryKey: key });
      queryClient.setQueryData(key, saved);
    },
  });

  const entries = orderedNavigation(surface, view.data?.items);
  return { entries, view, save, canEdit: view.isSuccess && !save.isPending };
}

import { activeCategory } from '@/lib/workspace';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { orderedNavigation, useDestinations, type NavigationSurface } from '@/lib/navigation';

type DTO = components['schemas'];
export type ListKind = Exclude<DTO['View']['kind'], 'navigation'>;
export type ViewFilters = DTO['UpdateViewFilters']['filters'];
export type FilterCondition = ViewFilters[number][number];
export type ListConfig = { layout: DTO['ItemViewConfig']['layout']; filters: ViewFilters };
type ViewSettings = Pick<DTO['View'], 'name' | 'public'>;
export type SavedView = ListConfig & ViewSettings & { id: string; owner: string };

function listViews(kind: DTO['View']['kind'], signal: AbortSignal, key?: string, category?: string) {
  return apiData(api.GET('/api/views', { params: { query: { kind, key, category } }, signal }));
}

function savedView(kind: ListKind, view: DTO['View']): SavedView {
  const { config, key, owner, name, public: shared } = view;
  if (kind !== view.kind || 'items' in config || (kind === 'item') !== ('layout' in config)) {
    throw new Error('Invalid saved view');
  }
  return {
    id: key, owner, name, public: shared, filters: config.filters ?? [],
    layout: 'layout' in config ? config.layout : 'list',
  };
}

const listKey = (kind: ListKind) => ['views', kind, activeCategory(kind)] as const;

export function useSavedViews(kind: ListKind) {
  return useQuery({
    queryKey: listKey(kind),
    queryFn: async ({ signal, queryKey }) => (await listViews(kind, signal, undefined, queryKey[2])).map(view => savedView(kind, view)),
  });
}

export function useSaveView(kind: ListKind) {
  const queryClient = useQueryClient();
  const queryKey = listKey(kind);
  return useMutation({
    mutationFn: async ({ config, ...settings }: ViewSettings & { config: ListConfig }) => {
      const body: DTO['SaveView'] = { kind, category: queryKey[2], ...settings, config: {
        ...(kind === 'item' && { layout: config.layout }),
        filters: config.filters,
      } as Exclude<DTO['SaveView']['config'], DTO['NavigationViewConfig']> };
      return savedView(kind, await apiData(api.POST('/api/views', { body })));
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });
}

export function useUpdateViewFilters(kind: ListKind) {
  const queryClient = useQueryClient();
  const queryKey = listKey(kind);
  return useMutation({
    mutationFn: async ({ key, filters }: { key: string; filters: ViewFilters }) =>
      savedView(kind, await apiData(api.PATCH('/api/views/{key}', { params: { path: { key } }, body: { filters } }))),
    onSuccess: async updated => {
      await queryClient.cancelQueries({ queryKey });
      queryClient.setQueryData<SavedView[]>(queryKey, views => views?.map(view => view.id === updated.id ? updated : view));
      void queryClient.invalidateQueries({ queryKey });
    },
  });
}

export function useDeleteView(kind: ListKind) {
  const queryClient = useQueryClient();
  const queryKey = listKey(kind);
  return useMutation({
    mutationFn: (key: string) => apiData(api.DELETE('/api/views/{key}', { params: { path: { key } } })),
    onSuccess: async (_, key) => {
      await queryClient.cancelQueries({ queryKey });
      queryClient.setQueryData<SavedView[]>(queryKey, views => views?.filter(view => view.id !== key));
      void queryClient.invalidateQueries({ queryKey });
    },
  });
}

function navigationConfig(view: DTO['View'] | undefined) {
  if (!view || view.kind !== 'navigation' || !('items' in view.config)) throw new Error('Invalid navigation view');
  return view.config;
}

export function useNavigationView(surface: NavigationSurface) {
  const queryClient = useQueryClient();
  const key = ['views', 'navigation', surface] as const;
  const view = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) => navigationConfig((await listViews('navigation', signal, surface))[0]),
  });
  const save = useMutation({
    mutationFn: async (items: string[]) => navigationConfig(await apiData(
      api.POST('/api/views', { body: { kind: 'navigation', key: surface, config: { items } } })
    )),
    onSuccess: async saved => {
      await queryClient.cancelQueries({ queryKey: key });
      queryClient.setQueryData(key, saved);
    },
  });

  const available = useDestinations();
  const entries = orderedNavigation(surface, available, view.data?.items);
  return { entries, available, view, save, canEdit: view.isSuccess && !save.isPending };
}

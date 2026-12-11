import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { orderedNavigation, useDestinations, type NavigationSurface } from '@/lib/navigation';

type DTO = components['schemas'];
type IssueConfig = DTO['IssueViewConfig'];
export type IssueViewConfig = Omit<IssueConfig, 'scope'>;
export type IssueViewFilters = Omit<IssueViewConfig, 'layout'>;
type IssueViewSettings = Pick<DTO['View'], 'name' | 'public'>;
export type SavedIssueView = IssueViewConfig & IssueViewSettings & { id: string; owner: string };

function listViews(kind: DTO['View']['kind'], signal: AbortSignal, key?: string) {
  return apiData(api.GET('/api/views', { params: { query: { kind, key } }, signal }));
}

function issueView(view: DTO['View']): SavedIssueView {
  if (view.kind !== 'issue' || !('layout' in view.config)) throw new Error('Invalid Issue view');
  const { scope, ...config } = view.config;
  const people: Partial<IssueViewFilters> = scope === 'mine' ? { created_by: view.owner }
    : scope === 'participating' ? {
      created_by: view.owner, follower: view.owner,
      conversation_member: view.owner, match_any_person: true,
    } : {};
  return { ...people, ...config, id: view.key, owner: view.owner, name: view.name, public: view.public };
}

const issueViews = ['views', 'issue'] as const;

export function useSavedIssueViews() {
  return useQuery({
    queryKey: issueViews,
    queryFn: async ({ signal }) => (await listViews('issue', signal)).map(issueView),
  });
}

export function useSaveIssueView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (view: IssueViewSettings & { config: IssueViewConfig }) =>
      issueView(await apiData(api.POST('/api/views', { body: { kind: 'issue', ...view } }))),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: issueViews }),
  });
}

export function useDeleteIssueView() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (key: string) => apiData(api.DELETE('/api/views/{key}', { params: { path: { key } } })),
    onSuccess: async (_, key) => {
      await queryClient.cancelQueries({ queryKey: issueViews });
      queryClient.setQueryData<SavedIssueView[]>(issueViews, views => views?.filter(view => view.id !== key));
      void queryClient.invalidateQueries({ queryKey: issueViews });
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

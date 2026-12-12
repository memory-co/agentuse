import { useQueryClient, useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import { usersKey } from '@/lib/query';
import type { User } from '@/lib/types';

export const userChangeQuery = { queryKey: usersKey };

export function useFilterPeople(me: User) {
  const people = useQuery({
    queryKey: [...usersKey, 'filter-people'],
    queryFn: ({ signal }) => apiData(api.GET('/api/users/filter-people', { signal })),
  });
  const names = new Map<string, string>([[me.id, me.name || me.id]]);
  for (const person of people.data ?? []) names.set(person.user_id, person.name || person.user_id);
  return { names, error: people.error };
}

export function useUsers(enabled = true) {
  return useQuery({
    queryKey: usersKey,
    queryFn: ({ signal }) => apiData(api.GET('/api/users', { signal })),
    enabled,
  });
}

export function useInviteUser() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ email, role }: { email: string; role: User['role'] }) =>
      apiData(api.POST('/api/users/invitations', { body: { email: email.trim(), role } })),
    onSuccess: () => { void queryClient.invalidateQueries(userChangeQuery); },
    gcTime: 0,
  });
}

export function useChangeWorkspaceMember(workspace_id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, role }: { id: string; role?: User['role'] }) => {
      const params = { path: { workspace_id, id } };
      return role
        ? apiData(api.PUT('/api/workspaces/{workspace_id}/members/{id}', { params, body: { role } }))
        : apiData(api.DELETE('/api/workspaces/{workspace_id}/members/{id}', { params }));
    },
    onSuccess: () => { void queryClient.invalidateQueries(userChangeQuery); },
  });
}

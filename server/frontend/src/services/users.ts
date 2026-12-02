import { useQueryClient, useMutation, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import { usersKey } from '@/lib/query';
import type { User } from '@/lib/types';

export const userChangeQuery = { queryKey: usersKey, exact: true };

export function useUsers(enabled = true) {
  return useQuery({
    queryKey: usersKey,
    queryFn: ({ signal }) => apiData(api.GET('/api/users', { signal })),
    enabled,
  });
}

export function useCreateUser() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, name, role }: Pick<User, 'id' | 'name' | 'role'>) =>
      apiData(api.POST('/api/users', { body: { id: id.trim(), name: name.trim(), role } })),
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

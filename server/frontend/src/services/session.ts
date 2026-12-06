import { useMutation, useQuery } from '@tanstack/react-query';
import { api, ApiError, apiData } from '@/api/client';
import { clearCurrentUser, currentUserKey, queryClient } from '@/lib/query';

async function readCurrentUser(signal?: AbortSignal) {
  try {
    return await apiData(api.GET('/api/me', { signal }));
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null;
    throw error;
  }
}

export function useCurrentUser() {
  return useQuery({
    queryKey: currentUserKey,
    queryFn: ({ signal }) => readCurrentUser(signal),
    staleTime: Infinity,
  }, queryClient);
}

function refreshSession() {
  void queryClient.invalidateQueries({ queryKey: currentUserKey, exact: true });
}

export function useLogin(onLogin: () => void) {
  return useMutation({
    mutationFn: (token: string) => apiData(api.POST('/api/login', { body: { token: token.trim() } })),
    onSuccess: () => {
      onLogin();
      refreshSession();
    },
    gcTime: 0,
  });
}

export function useEmailLogin(onLogin: () => void, onChangeRequired: () => void) {
  return useMutation({
    mutationFn: (body: { email: string; password: string; new_password?: string }) =>
      apiData(api.POST('/api/login/email', { body })),
    onSuccess: result => {
      if (result.password_change_required) {
        onChangeRequired();
        return;
      }
      onLogin();
      refreshSession();
    },
    gcTime: 0,
  });
}

export function useSetUpPassword() {
  return useMutation({
    mutationFn: (body: { email: string; password: string }) => apiData(api.POST('/api/me/password', { body })),
    onSuccess: refreshSession,
    gcTime: 0,
  });
}

export function useLogout() {
  return useMutation({
    mutationFn: () => apiData(api.POST('/api/logout')),
    onSuccess: async () => {
      await queryClient.cancelQueries();
      // Keep the query observed by App so it sees the signed-out state.
      clearCurrentUser();
      queryClient.removeQueries({ predicate: query => query.queryKey[0] !== currentUserKey[0] });
      queryClient.getMutationCache().clear();
    },
  });
}

export function verifyBrowserSession(stillCurrent: () => boolean) {
  void readCurrentUser().then(user => {
    if (user === null && stillCurrent()) clearCurrentUser();
  }).catch(() => undefined);
}

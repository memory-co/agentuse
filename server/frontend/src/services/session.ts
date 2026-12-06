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

export type LoginActivation = { email: string; password: string; setup?: boolean };

export function takeLoginActivation(): LoginActivation | null {
  const fragment = new URLSearchParams(location.hash.slice(1));
  const email = fragment.get('email');
  const password = fragment.get('otp');
  const setup = fragment.get('setup') === '1';
  if (!password || (!email && !setup)) return null;
  history.replaceState(history.state, '', location.pathname + location.search);
  return { email: setup ? '' : email ?? '', password, setup: setup || undefined };
}

export function useEmailLogin(onChangeRequired: () => void, onSignedIn?: () => void) {
  return useMutation({
    mutationFn: (body: { email: string; password: string; new_password?: string; setup?: boolean }) =>
      apiData(api.POST('/api/login/email', { body })),
    onSuccess: async result => {
      if (result.password_change_required) {
        onChangeRequired();
        return;
      }
      await queryClient.invalidateQueries({ queryKey: currentUserKey, exact: true });
      onSignedIn?.();
    },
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

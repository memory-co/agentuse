import { activeCategory } from '@/lib/workspace';
import { useQueryClient, useInfiniteQuery, useMutation, useQuery, type QueryFilters } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { components } from '@/api/schema';
import { invalidateConversation } from '@/services/conversations';
import type { ViewFilters } from '@/services/views';

export type ItemTag = components['schemas']['ItemTag'];
export type Item = components['schemas']['Item'];
export const itemStatuses = ['open', 'closed'] as const;
export type ItemDetail = components['schemas']['ItemDetail'];
export type CreateItemComment = components['schemas']['CreateItemCommentRequest'];
export type ItemUpdate = components['schemas']['ItemUpdate'];
const key = (id: number) => ['items', 'detail', id] as const;
const itemPath = (id: number) => ({ item_id: String(id) });

export function useItems(filter: ViewFilters, enabled: boolean, options?: {
  category?: string; search?: string; unbound?: boolean; created_by?: string; status?: Item['status'];
}) {
  return useInfiniteQuery({
    queryKey: ['items', 'list', filter, options],
    enabled,
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/items', {
      params: { query: { ...options, filters: filter.length ? JSON.stringify(filter) : undefined, before: pageParam } },
      signal,
    })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    refetchOnWindowFocus: false,
  });
}

const itemTagsQuery = { queryKey: ['item-tags'] as const, exact: true };
export const itemTagChangeQueries: QueryFilters[] = [itemTagsQuery, { queryKey: ['items'] }];

export function useItemTags(enabled = true) {
  return useQuery({
    ...itemTagsQuery,
    queryFn: ({ signal }) => apiData(api.GET('/api/items/tags', { signal })),
    enabled,
    staleTime: 60_000,
  });
}

export function useChangeItemTag(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (change: { name: string } | { tagID: string }) => {
      const path = itemPath(id);
      if ('name' in change) {
        await apiData(api.PUT('/api/items/{item_id}/tags', { params: { path }, body: { name: change.name } }));
      } else {
        await apiData(api.DELETE('/api/items/{item_id}/tags/{tag_id}', { params: { path: { ...path, tag_id: change.tagID } } }));
      }
    },
    onSuccess: () => Promise.all(itemTagChangeQueries.map(filter => client.invalidateQueries(filter))),
  });
}

export function useItem(id: number) {
  return useQuery({
    queryKey: key(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/items/{item_id}', { params: { path: itemPath(id) }, signal })),
    enabled: id >= 10000000 && id <= 99999999,
    refetchOnWindowFocus: false,
  });
}

export function useItemUpdates(id: number, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: [...key(id), 'updates'],
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/items/{item_id}/updates', { params: { path: itemPath(id), query: { before: pageParam } }, signal })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    enabled,
    refetchOnWindowFocus: false,
  });
}

export function useCreateItemComment(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateItemComment) => apiData(api.POST('/api/items/{item_id}/comments', {
      params: { path: itemPath(id) }, body,
    })),
    onSuccess: () => Promise.all([
      client.invalidateQueries({ queryKey: key(id) }),
      client.invalidateQueries(itemInboxQuery),
    ]),
  });
}

export function useItemUpdate(id: number, update?: string) {
  return useQuery({
    queryKey: [...key(id), 'update', update],
    queryFn: ({ signal }) => apiData(api.GET('/api/items/{item_id}/updates/{update_id}', { params: { path: { ...itemPath(id), update_id: update ?? '' } }, signal })),
    enabled: !!update,
    refetchOnWindowFocus: false,
  });
}

export function useItemVersions(id: number) {
  return useInfiniteQuery({
    queryKey: [...key(id), 'versions'],
    queryFn: ({ pageParam, signal }) => apiData(api.GET('/api/items/{item_id}/versions', { params: { path: itemPath(id), query: { before: pageParam } }, signal })),
    initialPageParam: 0,
    getNextPageParam: last => last.next_cursor,
    refetchOnWindowFocus: false,
  });
}

export function useItemVersion(id: number, version: number) {
  return useQuery({
    queryKey: [...key(id), 'version', version],
    queryFn: ({ signal }) => apiData(api.GET('/api/items/{item_id}/versions/{version}', {
      params: { path: { ...itemPath(id), version: String(version) } }, signal,
    })),
    refetchOnWindowFocus: false,
  });
}

export function useCreateItem() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: components['schemas']['CreateItemRequest']) => apiData(api.POST('/api/items', { body: { ...body, category: activeCategory('item') } })),
    onSuccess: ({ item }) => {
      if (item.conversation_id) invalidateConversation(queryClient, { id: item.conversation_id });
      void queryClient.invalidateQueries({ queryKey: ['items', 'list'] });
    },
  });
}

export function useEditItemBody(id: number) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: components['schemas']['ItemBodyRequest']) => apiData(api.PATCH('/api/items/{item_id}/body', { params: { path: itemPath(id) }, body })),
    onSuccess: body => {
      queryClient.setQueryData<ItemDetail>(key(id), previous => previous && ({
        item: { ...previous.item, version: body.version },
        body,
      }));
      void queryClient.invalidateQueries({ queryKey: key(id) });
    },
  });
}

export function useBindItem() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, ...body }: { id: number } & components['schemas']['BindItemConversation']) =>
      apiData(api.PUT('/api/items/{item_id}/conversation', { params: { path: itemPath(id) }, body })),
    onSuccess: data => {
      client.setQueryData(key(data.item.item_id), data);
      if (data.item.conversation_id) invalidateConversation(client, { id: data.item.conversation_id, item_id: data.item.item_id });
      void client.invalidateQueries({ queryKey: ['items', 'list'] });
    },
  });
}

export function useItemState(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (close: boolean) => apiData(api.POST(close ? '/api/items/{item_id}/close' : '/api/items/{item_id}/reopen', { params: { path: itemPath(id) } })),
    onSuccess: data => {
      client.setQueryData(key(id), data);
      void client.invalidateQueries({ queryKey: ['items', 'list'] });
    },
  });
}

export function useDeleteItem(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => apiData(api.DELETE('/api/items/{item_id}', { params: { path: itemPath(id) } })),
    onSuccess: () => { void client.invalidateQueries({ queryKey: ['items'] }); },
  });
}

const relationsKey = (id: number) => [...key(id), 'relations'] as const;

export function useItemRelations(id: number) {
  return useQuery({
    queryKey: relationsKey(id),
    queryFn: ({ signal }) => apiData(api.GET('/api/items/{item_id}/relations', { params: { path: itemPath(id) }, signal })),
  });
}

export function useChangeItemRelation(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ relatedID, link }: { relatedID: number; link: boolean }) => {
      const options = { params: { path: { ...itemPath(id), related_id: String(relatedID) } } };
      return link ? apiData(api.PUT('/api/items/{item_id}/relations/{related_id}', options))
        : apiData(api.DELETE('/api/items/{item_id}/relations/{related_id}', options));
    },
    onSuccess: (_, { relatedID }) => Promise.all([id, relatedID].map(item =>
      client.invalidateQueries({ queryKey: relationsKey(item) }))),
  });
}

export type ItemFollowLevel = components['schemas']['SetItemFollowerRequest']['level'];

const followersKey = (id: number) => [...key(id), 'followers'] as const;
export const itemInboxQuery = { queryKey: ['item-inbox'] as const, exact: true };

export function useItemFollowers(id: number, enabled = true) {
  return useQuery({
    queryKey: followersKey(id),
    enabled,
    queryFn: ({ signal }) => apiData(api.GET('/api/items/{item_id}/followers', { params: { path: itemPath(id) }, signal })),
  });
}

export function useSetItemFollower(id: number) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ userID, level }: { userID: string; level?: ItemFollowLevel }) => {
      const params = { path: { ...itemPath(id), user_id: userID } };
      return level ? apiData(api.PUT('/api/items/{item_id}/followers/{user_id}', { params, body: { level } }))
        : apiData(api.DELETE('/api/items/{item_id}/followers/{user_id}', { params }));
    },
    onSuccess: () => Promise.all([
      client.invalidateQueries({ queryKey: ['items'] }),
      client.invalidateQueries(itemInboxQuery),
    ]),
  });
}

export function useItemInbox() {
  return useQuery({
    ...itemInboxQuery,
    queryFn: ({ signal }) => apiData(api.GET('/api/items/inbox', { signal })),
  });
}

export function useReadItemInbox() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, seq, kind }: { id: number; seq: number; kind: ItemFollowLevel }) => apiData(api.PUT('/api/items/{item_id}/inbox/read', {
      params: { path: itemPath(id) },
      body: { activity_seq: seq, kind },
    })),
    onSuccess: () => client.invalidateQueries(itemInboxQuery),
  });
}

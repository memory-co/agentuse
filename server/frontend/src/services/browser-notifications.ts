import type { QueryClient, QueryFilters } from '@tanstack/react-query';
import { agentChangeQueries } from '@/services/agents';
import { attachmentListQuery } from '@/services/attachments';
import { conversationChangeQueries, coordinationPlansKey, inboxQuery } from '@/services/conversations';
import { harnessCatalogQuery } from '@/services/harnesses';
import { itemInboxQuery, itemTagChangeQueries } from '@/services/items';
import { deviceChangeQuery } from '@/services/devices';
import { runChangeQueries } from '@/services/runs';
import { upgradeChangeQuery } from '@/services/upgrades';
import { userChangeQuery } from '@/services/users';

type Change = { resource: string; id?: string; parent_conversation_id?: string; item_id?: number; detail_only?: boolean };

export type BrowserNotice = { type: string; changes?: Change[] };

function queriesForChange(change: Change): QueryFilters[] {
  const { resource, id, item_id: itemId, parent_conversation_id: parent, detail_only: detailOnly } = change;
  switch (resource) {
    case 'inbox': return [inboxQuery];
    case 'item_tags': return itemTagChangeQueries;
    case 'item_inbox': return [itemInboxQuery];
    case 'conversation_members': return [{ queryKey: ['conversations'] }, inboxQuery, itemInboxQuery, { queryKey: ['explore-overview'] }];
    case 'conversations': {
      const runs = id ? [runChangeQueries(id, !!detailOnly)] : [];
      if (detailOnly) return runs;
      return [
        ...conversationChangeQueries(id, parent), ...runs, { queryKey: ['explore-overview'] }, { queryKey: ['models'] },
        ...(itemId ? [{ queryKey: ['items'] }, itemInboxQuery] : []),
      ];
    }
    case 'coordination_plans': return id ? [{ queryKey: coordinationPlansKey(id) }] : [];
    case 'attachments': return id ? [attachmentListQuery(id), { queryKey: ['assets'] }] : [];
    case 'items': return [{ queryKey: ['items'] }, itemInboxQuery];
    case 'agents': return agentChangeQueries(id);
    case 'assets': return [{ queryKey: ['assets'] }];
    case 'harness_catalog': return [harnessCatalogQuery];
    case 'pages': return [{ queryKey: ['pages'] }];
    case 'nodes':
    case 'deviceports':
    case 'devices': return [deviceChangeQuery, { queryKey: ['nodes'] }];
    case 'users': return [userChangeQuery];
    case 'upgrades': return [upgradeChangeQuery];
    default: return [];
  }
}

export function createBrowserQueryRefresh(queryClient: QueryClient, stillCurrent: () => boolean) {
  const waiting = new Set<string>();
  const cache = queryClient.getQueryCache();
  return (changes: Change[]) => {
    const filters = changes.some(change => change.resource === 'reset') ? [{}] : changes.flatMap(queriesForChange);
    const queries = new Set(filters.flatMap(filter => cache.findAll(filter)));
    for (const query of queries) {
      if (waiting.has(query.queryHash)) continue;
      waiting.add(query.queryHash);
      const inFlight = query.state.fetchStatus === 'fetching' ? query.promise : undefined;
      // Keep one trailing refresh for changes that arrive during a read.
      void Promise.resolve(inFlight).catch(() => undefined).then(() => {
        waiting.delete(query.queryHash);
        if (stillCurrent()) void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true }, { cancelRefetch: false });
      });
    }
  };
}

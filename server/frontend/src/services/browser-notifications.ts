import type { QueryClient, QueryFilters } from '@tanstack/react-query';
import { agentChangeQueries } from '@/services/agents';
import { attachmentListQuery } from '@/services/attachments';
import { conversationChangeQueries, inboxQuery } from '@/services/conversations';
import { harnessCatalogQuery } from '@/services/harnesses';
import { itemInboxQuery, itemTagChangeQueries } from '@/services/issues';
import { deviceChangeQuery } from '@/services/devices';
import { runChangeQueries } from '@/services/runs';
import { skillChangeQueries } from '@/services/skills';
import { upgradeChangeQuery } from '@/services/upgrades';
import { userChangeQuery } from '@/services/users';

type Change = { resource: string; id?: string; parent_conversation_id?: string; issue_id?: number; detail_only?: boolean };

export type BrowserNotice = { type: string; changes?: Change[] };

function queriesForChange(change: Change): QueryFilters[] {
  const { resource, id, issue_id: issueId, parent_conversation_id: parent, detail_only: detailOnly } = change;
  switch (resource) {
    case 'inbox': return [inboxQuery];
    case 'item_tags': return itemTagChangeQueries;
    case 'item_inbox': return [itemInboxQuery];
    case 'conversation_members': return [{ queryKey: ['conversations'] }, inboxQuery, itemInboxQuery, { queryKey: ['explore-overview'] }, { queryKey: ['issues'] }];
    case 'conversations': {
      const runs = id ? [runChangeQueries(id, !!detailOnly)] : [];
      if (detailOnly) return runs;
      return [
        ...conversationChangeQueries(id, parent), ...runs, { queryKey: ['explore-overview'] }, { queryKey: ['models'] },
        ...(issueId ? [{ queryKey: ['issues'] }, itemInboxQuery] : []),
      ];
    }
    case 'attachments': return id ? [attachmentListQuery(id), { queryKey: ['assets'] }] : [];
    case 'issues': return [{ queryKey: ['issues'] }, itemInboxQuery];
    case 'agents': return agentChangeQueries(id);
    case 'skills': return skillChangeQueries(id);
    case 'harness_catalog': return [harnessCatalogQuery];
    case 'devices': return [deviceChangeQuery];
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

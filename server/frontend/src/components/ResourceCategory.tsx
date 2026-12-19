import { useContext } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, apiData, writeResource } from '@/api/client';
import { ErrorState } from '@/components/Shared';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useT } from '@/lib/i18n';
import { navigationItemIcon } from '@/lib/item-icons';
import { destinations, NavigationContext } from '@/lib/navigation';
import { categoryHref, moduleMenus, navigate } from '@/lib/workspace';
import type { ListKind } from '@/services/views';

export type CategoryResource = {
  id: string;
  category?: string;
  editable: boolean;
  pendingClientID?: string;
};

function assign(kind: ListKind, id: string, category: string) {
  const body = { category };
  const params = { path: { id } };
  switch (kind) {
    case 'item': return apiData(api.PUT('/api/items/{item_id}/category', { params: { path: { item_id: id } }, body }));
    case 'agent': return apiData(api.PUT('/api/agents/{id}/category', { params, body }));
    case 'node': return writeResource('/api/nodes/' + encodeURIComponent(id) + '/category', 'PUT', body);
    case 'device': return apiData(api.PUT('/api/devices/{id}/category', { params, body }));
    case 'asset': return apiData(api.PUT('/api/assets/{id}/category', { params, body }));
    case 'page': return apiData(api.PUT('/api/pages/{name}/category', { params: { path: { name: id } }, body }));
    default: throw new Error('Unsupported category');
  }
}

export function ResourceCategory({ kind, scope, resource, onMoved }: {
  kind: ListKind; scope?: string; resource?: CategoryResource; onMoved?: () => void;
}) {
  const t = useT();
  const routes = useContext(NavigationContext)?.routes ?? [];
  const client = useQueryClient();
  const move = useMutation({
    mutationFn: (code: string) => resource?.pendingClientID ? assign('device', resource.pendingClientID, code) : assign(kind, resource!.id, code),
    onSuccess: async (_, code) => {
      if (scope && scope !== code) onMoved?.();
      await client.invalidateQueries({ queryKey: [kind + 's'] });
      if (kind === 'node') await client.invalidateQueries({ queryKey: ['devices'] });
      if (kind === 'agent') await client.invalidateQueries({ queryKey: ['agent', resource!.id] });
    },
  });
  const root = routes.find(r => r.module === kind && !r.category);
  const options = routes.filter(r => r.module === kind && r.category);
  if (!root || !options.length) return null;
  const value = (resource ? resource.category : scope) ?? '';
  const fallback = destinations.find(entry => entry.id === moduleMenus[root.module])!.icon;
  const empty = t(resource ? 'router.none' : 'router.all');
  const selected = options.find(option => option.category === value);
  const label = selected?.name || empty;
  if (resource && !resource.editable) return value ? <span className="text-muted-foreground">{label}</span> : null;
  return <>
    <Select value={value} disabled={move.isPending} onValueChange={next => {
      if (next === null || next === value) return;
      if (resource) move.mutate(next);
      else navigate(categoryHref(kind, next));
    }}>
      <SelectTrigger size="sm" className="max-w-36" title={label} aria-label={t('router.category')}>
        <SelectValue><span className="truncate">{label}</span></SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="">{empty}</SelectItem>
        {options.map(option => {
          const icon = option.icon || root.icon;
          const Icon = icon ? navigationItemIcon(icon) : fallback;
          return <SelectItem key={option.category} value={option.category!}><Icon className="size-4" />{option.name}</SelectItem>;
        })}
      </SelectContent>
    </Select>
    {move.isError && <ErrorState error={move.error} />}
  </>;
}

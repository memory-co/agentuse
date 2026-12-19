import { useState } from 'react';
import { CloudDownload } from 'lucide-react';
import { ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useLocale, useT } from '@/lib/i18n';
import { workspaceHref } from '@/lib/workspace';
import { useProviders } from '@/services/providers';
import { ProviderInventory } from './ProviderInventory';

export function ImportNodes({ category, compact }: { category?: string; compact: boolean }) {
  const t = useT();
  const zh = useLocale() === 'zh';
  const [open, setOpen] = useState(false);
  const [name, setName] = useState('');
  const list = useProviders(open);
  const provider = list.data?.find(p => p.metadata.name === name) ?? list.data?.[0];
  return <>
    <Button size={compact ? 'icon-sm' : 'sm'} variant="outline" title={t('providers.import')} aria-label={t('providers.import')} onClick={() => setOpen(true)}>
      <CloudDownload />{!compact && t('providers.import')}
    </Button>
    {open && <Dialog open onOpenChange={setOpen}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader><DialogTitle>{t('providers.import')}</DialogTitle></DialogHeader>
        {list.isLoading ? <Loading /> : list.error ? <ErrorState error={list.error} /> : provider ? <>
          <select className="w-full min-w-0 rounded-md border bg-background p-2" aria-label={t('providers.title')} value={provider.metadata.name} onChange={e => setName(e.target.value)}>
            {list.data?.map(p => <option key={p.metadata.uid} value={p.metadata.name}>{p.metadata.name} · {p.spec.type} · {p.spec.account}</option>)}
          </select>
          <ProviderInventory key={provider.metadata.uid} provider={provider} category={category} importing />
        </> : <a className="underline" href={workspaceHref('/settings/providers')}>{zh ? '先到设置中新增供应商' : 'Add a provider in Settings'}</a>}
      </DialogContent>
    </Dialog>}
  </>;
}

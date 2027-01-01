import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { Terminal } from 'lucide-react';
import { Button } from '@/components/ui/button';

type LocalHarness = { name: string; version?: string; found: boolean; disabled?: boolean; server?: string; workspace_id?: string };

export function HarnessCatalog({ load }: { load: (signal: AbortSignal) => Promise<LocalHarness[]> }) {
  return <Dialog.Root>
    <Dialog.Trigger asChild>
      <Button variant="ghost" className="justify-start" aria-label="本机运行框架">
        <Terminal className="size-4" />
        <span className="group-data-[collapsible=icon]:hidden">本机运行框架</span>
      </Button>
    </Dialog.Trigger>
    <Dialog.Portal>
      <Dialog.Overlay className="fixed inset-0 z-50 bg-black/50" />
      <Dialog.Content className="fixed left-1/2 top-1/2 z-50 grid max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 -translate-y-1/2 gap-4 overflow-auto rounded-xl border bg-background p-5 shadow-lg">
        <Dialog.Title className="font-semibold">本机运行框架</Dialog.Title>
        <Dialog.Description className="sr-only">已缓存的运行框架和本机探测状态</Dialog.Description>
        <InstalledHarnesses load={load} />
        <Dialog.Close asChild><Button variant="outline" className="justify-self-end">关闭</Button></Dialog.Close>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}

function InstalledHarnesses({ load }: { load: (signal: AbortSignal) => Promise<LocalHarness[]> }) {
  const list = useQuery({ queryKey: ['installed-harnesses'], queryFn: ({ signal }) => load(signal) });
  if (list.isPending) return <p className="text-sm text-muted-foreground">正在读取…</p>;
  if (list.isError) return <p className="text-sm">读取失败。{list.error.message}</p>;
  if (!list.data.length) return <p className="text-sm text-muted-foreground">本机还没有运行框架。连接 Server 同步，或用 <code>agentuse harness list --install</code> 导入 ZIP。</p>;
  return <ul className="divide-y rounded-lg border px-2">
    {list.data.map(adapter => <li key={JSON.stringify([adapter.name, adapter.server, adapter.workspace_id])} className="flex flex-wrap justify-between gap-2 px-2 py-2.5 text-sm">
      <div className="min-w-0">
        <div className="font-medium">{adapter.name}</div>
        {adapter.server && <div className="break-all text-muted-foreground">{adapter.server}{adapter.workspace_id && ` · ${adapter.workspace_id}`}</div>}
      </div>
      <span className="text-muted-foreground">{adapter.version || '—'} · {adapter.disabled ? '已禁用' : adapter.found ? '可用' : '依赖未就绪'}</span>
    </li>)}
  </ul>;
}

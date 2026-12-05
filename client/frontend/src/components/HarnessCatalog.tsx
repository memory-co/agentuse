import * as Dialog from '@radix-ui/react-dialog';
import { ArrowUpRight, Terminal } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { builtInHarnesses } from '../../../../harnessctl/catalog';

export function HarnessCatalog() {
  return <Dialog.Root>
    <Dialog.Trigger asChild>
      <Button variant="ghost" className="justify-start" aria-label="执行器目录">
        <Terminal className="size-4" />
        <span className="group-data-[collapsible=icon]:hidden">执行器目录</span>
      </Button>
    </Dialog.Trigger>
    <Dialog.Portal>
      <Dialog.Overlay className="fixed inset-0 z-50 bg-black/50" />
      <Dialog.Content className="fixed left-1/2 top-1/2 z-50 grid max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 -translate-y-1/2 gap-4 overflow-auto rounded-xl border bg-background p-5 shadow-lg">
        <div className="grid gap-1">
          <Dialog.Title className="font-semibold">执行器目录</Dialog.Title>
          <Dialog.Description className="text-sm text-muted-foreground">查看内置适配器的版本和接入说明。</Dialog.Description>
        </div>
        <ul className="divide-y rounded-lg border px-2">
          {builtInHarnesses.map(adapter => <li key={adapter.name}>
            <a href={adapter.documentation} target="_blank" rel="noopener noreferrer"
              className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-md px-2 py-2.5 text-sm hover:bg-muted focus-visible:outline-ring">
              <span className="grid gap-0.5 font-medium">
                {adapter.displayName}
                <code className="text-xs font-normal text-muted-foreground">{adapter.name}</code>
              </span>
              <span className="flex items-center gap-2 text-xs tabular-nums text-muted-foreground">
                {adapter.protocol} · {adapter.version}<ArrowUpRight aria-hidden="true" className="size-3.5" />
              </span>
            </a>
          </li>)}
        </ul>
        <Dialog.Close asChild><Button variant="outline" className="justify-self-end">关闭</Button></Dialog.Close>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}

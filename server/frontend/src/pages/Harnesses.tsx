import { ArrowUpRight } from 'lucide-react';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ErrorState, Loading } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { useHarnesses } from '@/services/devices';

type Manifest = { name: string; version: string; protocol: string };
const adapterRepo = 'https://github.com/memory-co/agentuse/tree/main/harnessctl/harness';
const adapters = Object.values(import.meta.glob<Manifest>('../../../../harnessctl/harness/*/manifest.json', { eager: true, import: 'default' }))
  .sort((a, b) => a.name.localeCompare(b.name));
const adapterNames: Record<string, string> = { agy: 'Google Antigravity CLI', claude: 'Claude Code', claudecode: 'Claude Code', codex: 'Codex', pi: 'Pi' };

export function Harnesses() {
  const t = useT();
  const reported = useHarnesses();
  return <div className="grid gap-4">
    <Card>
      <CardHeader>
        <CardTitle>{t('harnesses.adapters')}</CardTitle>
        <CardDescription>{t('harnesses.adaptersText')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y">
          {adapters.map(adapter => <li key={adapter.name}>
            <a href={`${adapterRepo}/${adapter.name}`} target="_blank" rel="noopener noreferrer"
              className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-md px-2 py-2.5 hover:bg-accent focus-visible:outline-ring">
              <span className="grid gap-0.5 text-sm font-medium">
                {adapterNames[adapter.name] ?? adapter.name}
                <code className="text-xs font-normal text-muted-foreground">{adapter.name}</code>
              </span>
              <span className="flex items-center gap-2 text-xs tabular-nums text-muted-foreground">
                {adapter.protocol} · {adapter.version}<ArrowUpRight aria-hidden="true" className="size-3.5" />
              </span>
            </a>
          </li>)}
        </ul>
      </CardContent>
    </Card>
    <Card>
      <CardHeader>
        <CardTitle>{t('harnesses.reported')}</CardTitle>
        <CardDescription>{t('harnesses.reportedText')}</CardDescription>
      </CardHeader>
      <CardContent>
        {reported.isPending ? <Loading /> : reported.isError ? <ErrorState error={reported.error} />
          : reported.data.length ? <ul className="flex flex-wrap gap-2 text-sm">
            {reported.data.map(harness => <li key={harness.name} className="flex flex-wrap items-center gap-x-2 rounded-md border px-2.5 py-1.5">
              <span className="break-all font-medium">{adapterNames[harness.name] ?? harness.display_name ?? harness.name}</span>
              {adapterNames[harness.name] && <code className="text-xs text-muted-foreground">{harness.name}</code>}
            </li>)}
          </ul> : <p className="text-sm text-muted-foreground">{t('harnesses.noneReported')}</p>}
      </CardContent>
    </Card>
  </div>;
}

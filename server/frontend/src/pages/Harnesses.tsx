import { ArrowUpRight } from 'lucide-react';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { useT } from '@/lib/i18n';
import { builtInHarnesses } from '../../../../harnessctl/catalog';

export function Harnesses() {
  const t = useT();
  return <Card>
    <CardHeader>
      <CardTitle>{t('harnesses.adapters')}</CardTitle>
      <CardDescription>{t('harnesses.adaptersText')}</CardDescription>
    </CardHeader>
    <CardContent>
      <ul className="divide-y">
        {builtInHarnesses.map(adapter => <li key={adapter.name}>
          <a href={adapter.documentation} target="_blank" rel="noopener noreferrer"
            className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-md px-2 py-2.5 hover:bg-accent focus-visible:outline-ring">
            <span className="grid gap-0.5 text-sm font-medium">
              {adapter.displayName}
              <code className="text-xs font-normal text-muted-foreground">{adapter.name}</code>
            </span>
            <span className="flex items-center gap-2 text-xs tabular-nums text-muted-foreground">
              {adapter.protocol} · {adapter.version}<ArrowUpRight aria-hidden="true" className="size-3.5" />
            </span>
          </a>
        </li>)}
      </ul>
    </CardContent>
  </Card>;
}

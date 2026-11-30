import type { RunUsage } from '@/lib/types';
import { useT } from '@/lib/i18n';

const counters = [
  ['input_tokens', 'run.tokenInput'],
  ['output_tokens', 'run.tokenOutput'],
  ['cache_read_tokens', 'run.tokenCacheRead'],
  ['cache_write_tokens', 'run.tokenCacheWrite'],
] as const;

export function RunTokenUsage({ usage }: { usage: RunUsage | null }) {
  const t = useT();
  const count = (key: keyof RunUsage) => usage?.[key]?.toLocaleString() ?? t('run.tokenUnreported');

  return <section className="my-4 grid gap-2" aria-label={t('run.tokenUsage')} data-run-token-usage>
    <h3 className="text-sm font-medium">{t('run.tokenUsage')}</h3>
    <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
      {counters.map(([key, label]) => <div key={key} className="min-w-0 rounded-lg border bg-muted/20 px-3 py-2.5" data-usage-field={key}>
        <dt className="text-xs text-muted-foreground">{t(label)}</dt>
        <dd className="mt-1 break-words text-base font-medium tabular-nums">{count(key)}</dd>
      </div>)}
    </dl>
    <p className="text-xs leading-5 text-muted-foreground">{t('run.tokenHint')}</p>
  </section>;
}

import { Catalog } from '@/components/Catalog';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { useAgents } from '@/services/agents';
import { useModelUsage, type ModelUsage } from '@/services/catalog';
import { fmtTime } from '@/lib/utils';
import { useLocale, useT } from '@/lib/i18n';

type CatalogModel = Pick<ModelUsage, 'model' | 'harness' | 'agents' | 'mine'> & { report?: ModelUsage };

export function Models() {
  const t = useT();
  const locale = useLocale();
  const usage = useModelUsage();
  const agents = useAgents();
  const key = (model: Pick<CatalogModel, 'model' | 'harness'>) => JSON.stringify([model.model, model.harness]);
  const entries = new Map<string, CatalogModel>();
  for (const report of usage.data ?? []) entries.set(key(report), { ...report, report });
  for (const agent of agents.data ?? []) {
    const runtimes = [...(agent.executors ?? []), ...(agent.manager ? [agent.manager] : [])];
    for (const runtime of runtimes) {
      if (!runtime.model) continue;
      const source = { model: runtime.model, harness: runtime.harness };
      const observed = entries.get(key(source));
      if (!observed) entries.set(key(source), { ...source, agents: [agent.id], mine: false });
      else if (!observed.report && !observed.agents.includes(agent.id)) observed.agents.push(agent.id);
    }
  }
  const rows = [...entries.values()];
  const state = (item: CatalogModel) => item.report
    ? <StatusBadge tone={item.report.failures ? 'warn' : 'ok'}>{item.report.failures ? t('v4.failed') : t('v4.days')}</StatusBadge>
    : <StatusBadge tone="muted">{t('v4.unreported')}</StatusBadge>;
  const number = (value?: number | null) => value === undefined || value === null ? '—' : value.toLocaleString(locale);
  return <Catalog title={t('nav.models')} helpSection="models" entries={rows} identify={key} name={item => item.model}
    empty={usage.isPending || agents.isPending ? <Loading />
      : usage.isError || agents.isError ? <ErrorState error={usage.error ?? agents.error} /> : undefined}
    actions={rows.length > 0 && (usage.isError || agents.isError) ? <ErrorState error={usage.error ?? agents.error} /> : <span className="text-xs text-muted-foreground">{t('v4.days')}</span>}
    personal={[{ id: 'mine', label: t('v4.used'), matches: item => item.mine }]}
    shared={[{ id: 'all', label: t('v4.all'), matches: () => true }, { id: 'failed', label: t('v4.failed'), matches: item => !!item.report?.failures },
      { id: 'unreported', label: t('v4.unreported'), matches: item => !item.report }]}
    columns={[
      { key: 'status', label: t('issue.status'), compact: true, value: state },
      { key: 'harness', label: t('v4.harness'), value: item => item.harness },
      { key: 'runs', label: t('v4.runs'), value: item => number(item.report?.runs) },
    ]}
    detail={item => <div className="grid gap-4">
      <div className="flex flex-wrap items-center gap-2">{state(item)}<span className="text-sm text-muted-foreground">{item.harness}</span></div>
      <dl className="grid grid-cols-2 gap-4 rounded-lg border p-4 text-sm">
        <div><dt className="text-muted-foreground">{t('nav.rail.agents')}</dt><dd className="break-words">{item.agents.join(', ') || '—'}</dd></div>
        <div><dt className="text-muted-foreground">{t('v4.runs')}</dt><dd>{number(item.report?.runs)}</dd></div>
        <div><dt className="text-muted-foreground">{t('run.tokenInput')}</dt><dd>{number(item.report?.usage?.input_tokens)}</dd></div>
        <div><dt className="text-muted-foreground">{t('run.tokenOutput')}</dt><dd>{number(item.report?.usage?.output_tokens)}</dd></div>
        {item.report?.last_failed && <div><dt className="text-muted-foreground">{t('v4.latestFailure')}</dt><dd>{fmtTime(item.report.last_failed)}</dd></div>}
      </dl>
    </div>} />;
}

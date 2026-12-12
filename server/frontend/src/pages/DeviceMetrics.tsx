import { DeviceHistory } from './DeviceHistory';
import type { Device } from '@/lib/types';
import { useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';

type Metrics = NonNullable<Device['metrics']>;
type Usage = Metrics['memory'];

function percent(usage: Usage) {
  if (!usage?.total) return undefined;
  return Math.round(100 * usage.used / usage.total);
}

function cpuUsage(cpu: Metrics['cpu']) {
  return cpu && { used: cpu.used_cores, total: cpu.total_cores };
}

function bytes(n: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return `${Number(n.toFixed(1))} ${units[i]}`;
}

export function DeviceUsageSummary({ device }: { device: Device }) {
  const t = useT();
  const m = device.metrics;
  if (device.status !== 'online' || !m) return null;
  const stats = [
    ['CPU', percent(cpuUsage(m.cpu))],
    [t('devices.memory'), percent(m.memory)],
    [t('devices.disk'), percent(m.disk)],
  ].filter(([, value]) => value !== undefined);
  return <span className="mt-1 flex flex-wrap gap-x-2 text-xs font-normal tabular-nums text-muted-foreground">
    {stats.map(([label, value]) => <span key={label} className="whitespace-nowrap">{label} {value}%</span>)}
  </span>;
}

function Meter({ label, usage, text }: { label: string; usage: Usage; text?: string }) {
  const pct = percent(usage);
  return <div className="grid min-w-0 grid-cols-[1fr_auto] items-center gap-1.5 text-sm">
    <dt>{label}</dt>
    <dd className="font-medium">{pct === undefined ? '—' : `${pct}%`}</dd>
    <dd aria-hidden className="col-span-2 h-1.5 overflow-hidden rounded-full bg-muted">
      {pct !== undefined && <div className={`h-full rounded-full ${pct >= 90 ? 'bg-amber-500' : 'bg-foreground/60'}`} style={{ width: `${pct}%` }} />}
    </dd>
    <dd className="col-span-2 text-xs text-muted-foreground">
      {usage ? text ?? `${bytes(usage.used)} / ${bytes(usage.total)}` : '—'}
    </dd>
  </div>;
}

export function DeviceMetrics({ device }: { device: Device }) {
  const t = useT();
  const m = device.metrics;
  return <section className="mb-4 grid gap-4 border-b pb-4 tabular-nums">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="text-sm font-medium">{t('devices.metrics')}</h3>
      <span className="text-xs text-muted-foreground">{m
        ? t(device.status === 'online' ? 'devices.sampled' : 'devices.lastSample', { time: fmtTime(m.sampled_at) })
        : t('devices.noSample')}</span>
    </div>
    {m && <>
      <dl className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,11rem),1fr))] gap-x-6 gap-y-4">
        <Meter label="CPU" usage={cpuUsage(m.cpu)} text={m.cpu && t('devices.cores', { used: m.cpu.used_cores.toFixed(2), total: m.cpu.total_cores })} />
        <Meter label={t('devices.memory')} usage={m.memory} />
        <Meter label={t('devices.workDisk')} usage={m.disk} />
      </dl>
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm">
        <span>{t('devices.load')}</span>
        <dl className="flex flex-wrap gap-x-5 gap-y-1">
          {([1, 5, 15] as const).map((n, i) => <div key={n} className="flex items-baseline gap-1.5">
            <dt className="text-xs text-muted-foreground">{t('devices.period', { n })}</dt>
            <dd>{[m.load?.one, m.load?.five, m.load?.fifteen][i]?.toFixed(2) ?? '—'}</dd>
          </div>)}
        </dl>
      </div>
    </>}
    <DeviceHistory device={device} />
  </section>;
}

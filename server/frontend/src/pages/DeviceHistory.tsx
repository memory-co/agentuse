import { useState } from 'react';
import { useT } from '@/lib/i18n';
import type { Device } from '@/lib/types';
import { useDeviceHistory } from '@/services/metrics';

const periods = [1, 6, 24, 168];

function tick(seconds: number, days: boolean) {
  const at = new Date(seconds * 1000);
  return days ? at.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
    : at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', hour12: false });
}

export function DeviceHistory({ device }: { device: Device }) {
  const t = useT();
  const [metric, setMetric] = useState('cpu');
  const [hours, setHours] = useState(1);
  const [cursor, setCursor] = useState<number>();
  const { data = [], isPending, isError, refetch } = useDeviceHistory(device, metric, hours);
  const options = {
    cpu: 'CPU', memory: t('devices.memory'), disk: t('devices.disk'),
    load1: t('devices.load') + ' · 1m', load5: t('devices.load') + ' · 5m', load15: t('devices.load') + ' · 15m',
  };
  const samples = data.filter(p => Number.isFinite(p.value));
  const isLoad = metric.startsWith('load');
  const max = isLoad ? Math.max(1, Math.ceil(Math.max(...samples.map(p => p.value)))) : 100;
  const points = data.map(({ value }, i) => Number.isFinite(value)
    ? { x: i / (data.length - 1) * 100, y: 100 - value / max * 100 } : null);
  const path = points.map((p, i) => p ? `${points[i - 1] ? 'L' : 'M'}${p.x} ${p.y}` : '').join(' ');
  const current = cursor === undefined ? undefined : data[cursor];
  const text = (n: number) => isLoad ? String(Number(n.toFixed(2))) : `${Number(n.toFixed(1))}%`;

  return <div className="min-w-0 space-y-3 border-t pt-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h4 className="text-sm font-medium">{t('devices.history')}</h4>
      <div className="flex gap-2 text-xs">
        <select aria-label={t('devices.metrics')} value={metric} onChange={e => setMetric(e.target.value)}
          className="rounded-md border bg-background px-2 py-1.5">
          {Object.entries(options).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
        </select>
        <select aria-label={t('devices.range')} value={hours} onChange={e => setHours(Number(e.target.value))}
          className="rounded-md border bg-background px-2 py-1.5">
          {periods.map(h => <option key={h} value={h}>{h === 168 ? t('devices.week') : t('devices.hours', { n: h })}</option>)}
        </select>
      </div>
    </div>
    {samples.length === 0 ? <div className="grid h-32 place-items-center text-xs text-muted-foreground" aria-live="polite">
      {isPending ? <div className="h-full w-full animate-pulse rounded-lg bg-muted/50" /> : isError
        ? <button type="button" onClick={() => void refetch()}>{t('devices.historyError')}</button> : t('devices.noHistory')}
    </div> : <div className="flex gap-3 text-xs text-muted-foreground">
      <div className="flex h-28 flex-col justify-between text-right">{[max, max / 2, 0].map(v => <span key={v}>{text(v)}</span>)}</div>
      <div className="min-w-0 flex-1 px-1 pt-2">
        <div className="relative h-24 touch-pan-y border-y" onPointerLeave={() => setCursor(undefined)}
          onPointerMove={e => {
            const { left, width } = e.currentTarget.getBoundingClientRect();
            setCursor(Math.round(Math.max(0, Math.min(1, (e.clientX - left) / width)) * (data.length - 1)));
          }}>
          <div className="absolute inset-x-0 top-1/2 border-t border-dashed" />
          <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute size-full overflow-visible text-sky-600 dark:text-sky-400"
            role="img" aria-label={t('devices.peak', { value: text(Math.max(...samples.map(p => p.value))) })}>
            <path d={path} fill="none" stroke="currentColor" strokeWidth="2" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
          </svg>
          {points.map((p, i) => p && !points[i-1] && !points[i+1] && <span key={i}
            className="absolute size-1.5 -translate-1/2 rounded-full bg-sky-600" style={{ left: `${p.x}%`, top: `${p.y}%` }} />)}
          {current && cursor !== undefined && <div className="pointer-events-none absolute inset-y-0 border-l border-foreground/40"
            style={{ left: `${cursor / (data.length - 1) * 100}%` }}>
            <span className={`absolute top-1 whitespace-nowrap rounded-md border bg-background px-2 py-1 text-foreground shadow-sm ${cursor > data.length / 2 ? 'right-1' : 'left-1'}`}>
              {tick(current.time, hours > 24)} · {Number.isFinite(current.value) ? text(current.value) : '—'}
            </span>
          </div>}
        </div>
        <div className="mt-3 flex justify-between">{[0, 0.5, 1].map(x => <span key={x}>{tick(data[(data.length - 1) * x].time, hours > 24)}</span>)}</div>
      </div>
    </div>}
  </div>;
}

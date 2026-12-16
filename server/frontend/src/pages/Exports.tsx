import { useState } from 'react';
import { Download, FileArchive, RefreshCw, Trash2 } from 'lucide-react';
import { Button, buttonVariants } from '@/components/ui/button';
import { Empty, ErrorState, Loading } from '@/components/Shared';
import { LoadingDots } from '@/components/PaneLoading';
import { useT } from '@/lib/i18n';
import { fmtTime } from '@/lib/utils';
import type { components } from '@/api/schema';
import { useServerExports } from '@/services/exports';

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  const unit = bytes >= 2 ** 30 ? 3 : bytes >= 2 ** 20 ? 2 : 1;
  return `${(bytes / 1024 ** unit).toFixed(1)} ${['B', 'KiB', 'MiB', 'GiB'][unit]}`;
}

function ExportProgress({ job }: { job: components['schemas']['ServerExport'] }) {
  const t = useT();
  const label = job.phase === 'tables' ? t('exports.tables')
    : job.phase === 'archives' ? t('exports.archives')
    : job.phase === 'attachments' ? t('exports.attachments') : t('exports.publishing');
  const format = (n: number) => job.phase === 'attachments' ? formatSize(n) : n.toLocaleString();
  return <div className="mt-1 grid gap-1.5 text-sm">
    <div className="flex flex-wrap justify-between gap-x-4 tabular-nums">
      <span>{label}</span>
      {job.phase_total > 0 && <span>{format(job.phase_current)} / {format(job.phase_total)}</span>}
    </div>
    <progress aria-label={label} className="h-1.5 w-full overflow-hidden rounded-full accent-primary"
      max={job.phase_total || 1} value={job.phase_total ? job.phase_current : undefined} />
    <span className="text-muted-foreground">{t('exports.summary', { rows: job.row_count.toLocaleString(), files: job.file_count.toLocaleString() })}</span>
  </div>;
}

export function Exports() {
  const t = useT();
  const [include, setInclude] = useState(false);
  const { jobs, start, remove } = useServerExports();
  if (jobs.isPending) return <Loading />;
  if (!jobs.data) return <ErrorState error={jobs.error} />;
  const busy = start.isPending || jobs.data.some(job => job.status === 'running');
  const error = jobs.error ?? start.error ?? remove.error;
  return <div className="grid gap-7">
    <section className="grid gap-3">
      <div>
        <h2 className="font-semibold">{t('exports.title')}</h2>
        <p className="mt-1 text-muted-foreground">{t('exports.scope')}</p>
      </div>
      <div className="divide-y rounded-xl border bg-card">
        <label className="flex cursor-pointer items-center justify-between gap-4 p-4">
          <span className="grid gap-1">
            <span className="font-medium">{t('exports.include')}</span>
            <span className="text-sm text-muted-foreground">{t('exports.files')}</span>
          </span>
          <input type="checkbox" className="size-4 shrink-0 accent-primary" checked={include} onChange={e => setInclude(e.target.checked)} />
        </label>
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <p className="min-w-48 flex-1 text-sm text-muted-foreground">{t('exports.warning')}</p>
          <Button disabled={busy} onClick={() => start.mutate(include)}>
            {busy ? <LoadingDots /> : <FileArchive />}{t(busy ? 'exports.running' : 'exports.start')}
          </Button>
        </div>
      </div>
      {error && <ErrorState error={error} />}
    </section>
    <section className="grid gap-2">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">{t('exports.history')}</h2>
        <Button variant="ghost" size="sm" disabled={jobs.isFetching} onClick={() => void jobs.refetch()}><RefreshCw />{t('upgrade.refresh')}</Button>
      </div>
      {!jobs.data.length ? <Empty>{t('exports.empty')}</Empty> :
        <ul className="divide-y rounded-xl border bg-card" aria-live="polite">
          {jobs.data.map(job => <li key={job.id} className="flex flex-wrap items-center justify-between gap-3 p-4">
            <div className="grid min-w-0 flex-auto gap-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{fmtTime(job.created_at)}</span>
                <span className="rounded-md bg-muted px-1.5 py-0.5 text-xs">{job.include_attachments ? t('exports.withFiles') : 'JSON'}</span>
              </div>
              <div className="break-all text-sm text-muted-foreground">{t('upgrade.requestedBy')} · {job.requested_by}</div>
              {job.status === 'completed'
                ? <div className="text-sm text-muted-foreground">{t('exports.summary', { rows: job.row_count.toLocaleString(), files: job.file_count.toLocaleString() })} · {formatSize(job.size_bytes)}</div>
                : job.status === 'failed' ? <span className="text-destructive">{t('exports.failed')}</span> : <ExportProgress job={job} />}
            </div>
            {job.status !== 'running' && <div className="flex items-center gap-2">
              {job.status === 'completed' && <a className={buttonVariants({ variant: 'outline', size: 'sm' })} href={`/api/exports/${job.id}/download`} download>
                <Download />{t('exports.download')}
              </a>}
              <Button variant="ghost" size="icon-sm" aria-label={t('common.delete')} disabled={remove.isPending}
                onClick={() => { if (window.confirm(t('exports.confirm'))) remove.mutate(job.id); }}><Trash2 /></Button>
            </div>}
          </li>)}
        </ul>}
    </section>
  </div>;
}

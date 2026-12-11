import { useRef, useState } from 'react';
import { Download, Upload } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { useDevices } from '@/services/devices';
import { useDownloadHarness, useHarnessCatalog, usePublishHarness, useSelectHarness } from '@/services/harnesses';

export function Harnesses({ canManage }: { canManage: boolean }) {
  const t = useT();
  const catalog = useHarnessCatalog();
  const devices = useDevices();
  const publish = usePublishHarness();
  const select = useSelectHarness();
  const download = useDownloadHarness();
  const [file, setFile] = useState<File>();
  const input = useRef<HTMLInputElement>(null);

  return <div className="grid gap-5">
    {canManage && <form className="flex flex-wrap items-center gap-3 rounded-xl border p-4" onSubmit={event => {
      event.preventDefault();
      if (file) publish.mutate(file, { onSuccess: () => {
        if (input.current) input.current.value = '';
        setFile(undefined);
      } });
    }}>
      <input ref={input} type="file" accept=".zip,application/zip" aria-label={t('harnesses.packageFile')}
        disabled={publish.isPending} onChange={event => setFile(event.target.files?.[0])}
        className="max-w-full text-sm file:mr-2 file:rounded-md file:border-0 file:bg-muted file:px-2 file:py-1.5" />
      <Button type="submit" size="sm" disabled={!file || publish.isPending}><Upload />{t('harnesses.upload')}</Button>
    </form>}
    {(publish.isError || select.isError || download.isError) && <ErrorState error={publish.error ?? select.error ?? download.error} />}
    {catalog.isPending ? <Loading /> : catalog.isError ? <ErrorState error={catalog.error} />
      : catalog.data.length === 0 ? <p className="text-sm text-muted-foreground">{t('harnesses.empty')}</p>
        : catalog.data.map(group => {
          const selected = group.versions.find(version => version.id === group.selected_version_id);
          const reported = devices.data?.flatMap(device => device.harnesses
            .filter(harness => harness.harness === group.name)
            .map(harness => ({ device, harness }))) ?? [];
          return <section key={group.id} className="overflow-hidden rounded-xl border">
            <div className="flex flex-wrap items-center justify-between gap-2 bg-panel px-4 py-3">
              <h2 className="font-semibold">{group.name}</h2>
              <span className="text-sm text-muted-foreground">{t(group.source === 'builtin' ? 'harnesses.builtin' : 'harnesses.custom')}</span>
            </div>
            <ul className="divide-y border-t">
              {group.versions.map(version => <li key={version.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5">
                <span className="min-w-0 flex-1 text-sm font-medium">
                  {version.version} <span className="font-normal text-muted-foreground">· {version.protocol}{version.platforms.length > 0 && ' · ' + version.platforms.join(', ')}</span>
                </span>
                {selected?.id === version.id ? <StatusBadge tone="ok">{t('harnesses.selected')}</StatusBadge> :
                  canManage && <Button size="sm" variant="outline" disabled={select.isPending}
                    onClick={() => select.mutate({ id: group.id, version: version.id })}>{t('harnesses.selectVersion')}</Button>}
                <Button size="icon-sm" variant="ghost" aria-label={t('harnesses.downloadVersion', { version: version.version })}
                  title={t('harnesses.downloadVersion', { version: version.version })} disabled={download.isPending}
                  onClick={() => download.mutate({ name: group.name, version: version.version, id: version.id })}><Download /></Button>
              </li>)}
            </ul>
            {selected && <div className="border-t px-4 py-3">
              <h3 className="mb-1 text-sm font-medium">{t('harnesses.deviceVersions')}</h3>
              {devices.isError ? <ErrorState error={devices.error} /> : devices.isPending ? <Loading /> : !reported.length ?
                <p className="text-sm text-muted-foreground">{t('harnesses.noReports')}</p> :
                <ul className="grid gap-2">{reported.map(({ device, harness }) => {
                  const online = device.status === 'online';
                  const ready = online && harness.available && harness.harness_revision === selected.revision;
                  return <li key={device.id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
                    <span className="break-words">{device.name} <span className="text-muted-foreground">· {harness.version || '—'}</span></span>
                    <StatusBadge tone={ready ? 'ok' : 'muted'}>
                      {t(ready ? 'harnesses.applied' : online ? 'harnesses.pendingSync' : 'harnesses.deviceOffline')}
                    </StatusBadge>
                  </li>;
                })}</ul>}
            </div>}
          </section>;
        })}
  </div>;
}

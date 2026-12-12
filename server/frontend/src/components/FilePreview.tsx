import { lazy, Suspense, useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Archive, ChevronLeft, ChevronRight, File, Folder } from 'lucide-react';
import { fetchFile } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Loading } from '@/components/Shared';
import { useLocale, useT } from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { previewOptions, usePreviewInfo, useTextPreview, useZIPPreview, type PreviewFile } from '@/services/previews';

const PDFPreview = lazy(() => import('./PDFPreview').catch(() => ({ default: PreviewFailure })));
export const imageLimit = 16 * 1024 * 1024;
export const isPreviewImage = (file: PreviewFile) => /^image\/(png|jpeg|gif|webp|avif)$/.test(file.content_type);

function Notice({ message }: { message: string }) {
  return <p role="status" className="grid h-full place-items-center p-6 text-center text-sm text-muted-foreground">{message}</p>;
}

function PreviewFailure() {
  const t = useT();
  return <Notice message={t('preview.failed')} />;
}

export function FilePreview({ file, fitWidth = false }: { file: PreviewFile; fitWidth?: boolean }) {
  const t = useT();
  if (isPreviewImage(file)) return file.size_bytes > imageLimit
    ? <Notice message={t('attachment.tooLarge')} />
    : <ImagePreview file={file} fitWidth={fitWidth} />;
  return <DocumentPreview file={file} />;
}

function ImagePreview({ file, fitWidth }: { file: PreviewFile; fitWidth: boolean }) {
  const image = useQuery({
    ...previewOptions,
    queryKey: ['preview', file.download_path, 'image'],
    queryFn: async ({ signal }) => (await fetchFile(file.download_path, signal)).blob(),
  });
  const [url, setUrl] = useState('');
  useEffect(() => {
    if (!image.data) return;
    const next = URL.createObjectURL(image.data);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [image.data]);
  if (image.isError) return <PreviewFailure />;
  if (!url) return <Loading />;
  return <div className={cn('p-4 sm:p-6', !fitWidth && 'flex h-full items-center justify-center')}>
    <img src={url} alt={file.filename} className={cn('rounded-md', fitWidth ? 'h-auto w-full' : 'max-h-full max-w-full object-contain')} />
  </div>;
}

function DocumentPreview({ file }: { file: PreviewFile }) {
  const t = useT();
  const info = usePreviewInfo(file);
  if (info.isPending) return <Loading />;
  if (info.isError || info.data.reason === 'invalid_format') return <PreviewFailure />;
  if (!info.data.can_preview) return <Notice message={t(info.data.reason === 'limit_exceeded' ? 'attachment.tooLarge' : 'attachment.noPreview')} />;
  switch (info.data.kind) {
    case 'text': return <TextPreview file={file} />;
    case 'zip': return <ZIPPreview file={file} />;
    case 'pdf': return <Suspense fallback={<Loading />}><PDFPreview file={file} /></Suspense>;
    default: return <Notice message={t('attachment.noPreview')} />;
  }
}

function TextPreview({ file }: { file: PreviewFile }) {
  const t = useT();
  const query = useTextPreview(file);
  if (query.isPending) return <Loading />;
  if (query.isError) return <PreviewFailure />;
  if (file.size_bytes === 0) return <Notice message={t('preview.empty')} />;
  return <div className="h-full overflow-auto p-4 sm:p-6" onScroll={event => {
    const el = event.currentTarget;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 200 && query.hasNextPage && !query.isFetching) {
      void query.fetchNextPage();
    }
  }}>
    <pre className="whitespace-pre-wrap break-words font-mono text-xs leading-6 sm:text-sm">{query.data.pages.map(chunk => chunk.text)}</pre>
    {query.hasNextPage && <div className="mt-4 flex justify-center">
      <Button size="sm" variant="outline" disabled={query.isFetching} onClick={() => void query.fetchNextPage()}>
        {t(query.isFetching ? 'common.loading' : 'preview.more')}
      </Button>
    </div>}
  </div>;
}

function ZIPPreview({ file }: { file: PreviewFile }) {
  const t = useT();
  const [dir, setDir] = useState('');
  const folders = dir ? dir.split('/') : [];
  return <div className="flex h-full min-h-0 flex-col text-sm">
    <nav className="flex shrink-0 items-center gap-1 overflow-x-auto border-b px-3 py-2 text-xs" aria-label={t('preview.archive')}>
      <Button size="sm" variant="ghost" onClick={() => setDir('')}><Archive />{t('preview.archive')}</Button>
      {folders.map((folder, i) => <span className="flex shrink-0 items-center gap-1" key={i}>
        <ChevronRight className="size-3 text-muted-foreground" />
        <Button size="sm" variant="ghost" onClick={() => setDir(folders.slice(0, i + 1).join('/'))}>{folder}</Button>
      </span>)}
    </nav>
    <ZIPDirectory key={dir} dir={dir} file={file} onOpen={setDir} />
  </div>;
}

function ZIPDirectory({ dir, file, onOpen }: { dir: string; file: PreviewFile; onOpen: (dir: string) => void }) {
  const t = useT();
  const locale = useLocale();
  const [cursors, setCursors] = useState<string[]>([]);
  const { data, isPending, isError } = useZIPPreview(file, dir, cursors[cursors.length - 1]);
  if (isPending) return <Loading />;
  if (isError) return <PreviewFailure />;
  if (!data.entries.length) return <Notice message={t('preview.emptyDirectory')} />;
  const next = data.next_cursor;
  return <>
    <div className="min-h-0 flex-1 overflow-auto" key={cursors.length}>
      <table className="w-full table-fixed text-left text-xs tabular-nums">
        <thead className="sticky top-0 bg-muted text-muted-foreground">
          <tr><th className="px-4 py-2 font-medium">{t('preview.name')}</th>
            <th className="w-24 px-2 text-right font-medium sm:w-32">{t('preview.size')}</th>
            <th className="w-24 pr-4 text-right font-medium sm:w-32">{t('preview.compressed')}</th></tr>
        </thead>
        <tbody className="divide-y">{data.entries.map(entry => <tr key={entry.name} className="hover:bg-muted/40">
          <td className="px-4 py-2">
            {entry.kind === 'directory'
              ? <button className="flex w-full items-center gap-2 rounded text-left font-medium hover:underline" onClick={() => onOpen(dir ? dir + '/' + entry.name : entry.name)}>
                <Folder className="size-4 shrink-0" /><span className="break-all">{entry.name}</span></button>
              : <span className="flex items-center gap-2"><File className="size-4 shrink-0 text-muted-foreground" /><span className="break-all">{entry.name}</span></span>}
          </td>
          <td className="break-words px-2 text-right text-muted-foreground">{entry.size_bytes != null && entry.size_bytes.toLocaleString(locale) + ' B'}</td>
          <td className="break-words pr-4 text-right text-muted-foreground">{entry.compressed_bytes != null && entry.compressed_bytes.toLocaleString(locale) + ' B'}</td>
        </tr>)}</tbody>
      </table>
    </div>
    {(next || cursors.length > 0) && <div className="flex shrink-0 items-center justify-center gap-3 border-t py-1.5 text-xs">
      <Button size="icon-sm" variant="ghost" aria-label={t('preview.previous')} disabled={!cursors.length} onClick={() => setCursors(cursors.slice(0, -1))}><ChevronLeft /></Button>
      <span aria-live="polite">{cursors.length + 1}</span>
      <Button size="icon-sm" variant="ghost" aria-label={t('preview.next')} disabled={!next} onClick={() => next && setCursors([...cursors, next])}><ChevronRight /></Button>
    </div>}
  </>;
}

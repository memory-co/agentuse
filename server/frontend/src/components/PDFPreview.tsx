import { useEffect, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from 'lucide-react';
import { getDocument, GlobalWorkerOptions, PDFDataRangeTransport, type PDFDocumentProxy, type RenderTask } from 'pdfjs-dist';
import workerURL from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { Button } from '@/components/ui/button';
import { Loading } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { pdfBytes, type PreviewFile } from '@/services/previews';

GlobalWorkerOptions.workerSrc = workerURL;
const resources = import.meta.env.DEV ? '/node_modules/pdfjs-dist/' : '/assets/pdfjs/';

export default function PDFPreview({ file }: { file: PreviewFile }) {
  const t = useT();
  const [pdf, setPDF] = useState<PDFDocumentProxy>();
  const [page, setPage] = useState(1);
  const [zoom, setZoom] = useState(100);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (failed) return;
    const controller = new AbortController();
    const { signal } = controller;
    const fail = () => {
      if (signal.aborted) return;
      setFailed(true);
      controller.abort();
    };
    class Transport extends PDFDataRangeTransport {
      requestDataRange(begin: number, end: number) {
        void pdfBytes(file, begin, end, signal).then(bytes => {
          if (!signal.aborted) this.onDataRange(begin, bytes);
        }).catch(fail);
      }
      abort() { controller.abort(); }
    }
    // Supply bytes only through the authenticated Range API. No document URL,
    // link layer, JavaScript sandbox or remote resource URLs are installed.
    const task = getDocument({
      range: new Transport(file.size_bytes, null, true), rangeChunkSize: 64 * 1024,
      disableStream: true, disableAutoFetch: true, useWorkerFetch: false,
      cMapUrl: resources + 'cmaps/', standardFontDataUrl: resources + 'standard_fonts/',
      iccUrl: resources + 'iccs/', wasmUrl: resources + 'wasm/',
      enableXfa: false, maxImageSize: 32 * 1024 * 1024,
    });
    void task.promise.then(doc => { if (!signal.aborted) setPDF(doc); }).catch(fail);
    return () => {
      controller.abort();
      void task.destroy().catch(() => {});
    };
  }, [file, failed]);
  if (failed) return <p role="status" className="grid h-full place-items-center p-6 text-center text-sm text-muted-foreground">{t('preview.failed')}</p>;
  if (!pdf) return <Loading />;
  return <div className="flex h-full flex-col">
    <div className="flex shrink-0 flex-wrap items-center justify-center gap-1 border-b bg-background px-2 py-1.5 text-xs tabular-nums">
      <Button size="icon-sm" variant="ghost" disabled={page === 1} aria-label={t('preview.previous')} onClick={() => setPage(page - 1)}><ChevronLeft /></Button>
      <input type="number" key={page} min={1} max={pdf.numPages} defaultValue={page} aria-label={t('preview.page')}
        className="h-7 w-12 rounded-md border bg-background text-center [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none"
        onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }}
        onBlur={e => {
          const next = e.currentTarget.valueAsNumber;
          if (Number.isInteger(next) && next >= 1 && next <= pdf.numPages) setPage(next);
          else e.currentTarget.value = String(page);
        }} />
      <span className="px-1 text-muted-foreground">/ {pdf.numPages}</span>
      <Button size="icon-sm" variant="ghost" disabled={page === pdf.numPages} aria-label={t('preview.next')} onClick={() => setPage(page + 1)}><ChevronRight /></Button>
      <span className="mx-1 h-4 border-l" />
      <Button size="icon-sm" variant="ghost" disabled={zoom <= 50} aria-label={t('preview.zoomOut')} onClick={() => setZoom(zoom - 25)}><ZoomOut /></Button>
      <Button size="sm" variant="ghost" className="w-12 text-xs" aria-label={t('attachment.fitWidth')} onClick={() => setZoom(100)}>{zoom}%</Button>
      <Button size="icon-sm" variant="ghost" disabled={zoom >= 250} aria-label={t('preview.zoomIn')} onClick={() => setZoom(zoom + 25)}><ZoomIn /></Button>
    </div>
    <PDFPage key={page} pdf={pdf} page={page} zoom={zoom} onError={setFailed} />
  </div>;
}

function PDFPage({ pdf, page, zoom, onError }: {
  pdf: PDFDocumentProxy; page: number; zoom: number; onError: (value: boolean) => void;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [busy, setBusy] = useState(true);
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)));
    observer.observe(container.current!);
    return () => observer.disconnect();
  }, []);
  useEffect(() => {
    if (!width) return;
    let cancelled = false;
    let render: RenderTask | undefined;
    setBusy(true);
    void pdf.getPage(page).then(async source => {
      if (cancelled) return;
      const base = source.getViewport({ scale: 1 });
      const displayWidth = width * zoom / 100;
      // Bound canvas allocation even for oversized or unusually tall pages.
      const scale = Math.min(displayWidth * devicePixelRatio / base.width, 8192 / Math.max(base.width, base.height),
        Math.sqrt(12_000_000 / (base.width * base.height)));
      const viewport = source.getViewport({ scale });
      const canvas = document.createElement('canvas');
      canvas.width = Math.ceil(viewport.width);
      canvas.height = Math.ceil(viewport.height);
      canvas.style.width = displayWidth + 'px';
      canvas.className = 'mx-auto block max-w-none bg-white shadow-sm';
      canvas.setAttribute('role', 'img');
      canvas.setAttribute('aria-label', `PDF · ${page} / ${pdf.numPages}`);
      render = source.render({ canvas, viewport });
      await render.promise;
      if (cancelled) return;
      container.current?.replaceChildren(canvas);
      setBusy(false);
    }).catch(() => { if (!cancelled) onError(true); });
    return () => { cancelled = true; render?.cancel(); };
  }, [pdf, page, zoom, width, onError]);
  return <>
    {busy && <Loading />}
    <div ref={container} className="min-h-0 flex-1 overflow-auto bg-muted/60 p-3" />
  </>;
}

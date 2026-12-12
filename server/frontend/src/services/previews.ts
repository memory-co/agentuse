import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, apiData } from '@/api/client';
import type { Attachment } from '@/lib/types';
import type { AssetVersion } from './assets';

export type PreviewFile = Attachment | AssetVersion;
const asset = '/api/assets/{id}/versions/{version}/preview';
const attachment = '/api/conversations/{id}/attachments/{attachment_id}/preview';
const assetPath = (file: AssetVersion) => ({ id: file.asset_id, version: String(file.version) });
const attachmentPath = (file: Attachment) => ({ id: file.conversation_id, attachment_id: file.id });

// The download URL uniquely identifies the namespace, business resource and revision.
// Drop all preview data when the viewer closes and reauthorize on the next open.
export const previewOptions = { gcTime: 0, staleTime: Infinity } as const;

export function usePreviewInfo(file: PreviewFile) {
  return useQuery({
    ...previewOptions,
    queryKey: ['preview', file.download_path],
    queryFn: ({ signal }) => 'asset_id' in file
      ? apiData(api.GET(asset, { params: { path: assetPath(file) }, signal }))
      : apiData(api.GET(attachment, { params: { path: attachmentPath(file) }, signal })),
  });
}

export function useTextPreview(file: PreviewFile) {
  return useInfiniteQuery({
    ...previewOptions,
    queryKey: ['preview', file.download_path, 'text'],
    initialPageParam: 0,
    queryFn: ({ signal, pageParam: offset }) => 'asset_id' in file
      ? apiData(api.GET(`${asset}/text`, { params: { path: assetPath(file), query: { offset } }, signal }))
      : apiData(api.GET(`${attachment}/text`, { params: { path: attachmentPath(file), query: { offset } }, signal })),
    getNextPageParam: last => last.next_offset,
  });
}

export function useZIPPreview(file: PreviewFile, dir: string, cursor?: string) {
  const query = { dir, cursor };
  return useQuery({
    ...previewOptions,
    queryKey: ['preview', file.download_path, 'zip', dir, cursor],
    queryFn: ({ signal }) => 'asset_id' in file
      ? apiData(api.GET(`${asset}/zip`, { params: { path: assetPath(file), query }, signal }))
      : apiData(api.GET(`${attachment}/zip`, { params: { path: attachmentPath(file), query }, signal })),
  });
}

// PDF.js asks for half-open intervals and may combine adjacent chunks.
// Keep individual HTTP requests within the service's 1 MiB limit.
export async function pdfBytes(file: PreviewFile, begin: number, end: number, signal: AbortSignal) {
  const bytes = new Uint8Array(end - begin);
  for (let offset = begin; offset < end; offset += 1 << 20) {
    const last = Math.min(end, offset + (1 << 20)) - 1;
    const header = { Range: `bytes=${offset}-${last}` };
    const { data, response } = 'asset_id' in file
      ? await api.GET(`${asset}/pdf`, { params: { path: assetPath(file), header }, parseAs: 'arrayBuffer', signal })
      : await api.GET(`${attachment}/pdf`, { params: { path: attachmentPath(file), header }, parseAs: 'arrayBuffer', signal });
    if (response.status !== 206 || response.headers.get('Content-Range') !== `bytes ${offset}-${last}/${file.size_bytes}` ||
        data?.byteLength !== last - offset + 1) throw new Error('Invalid PDF byte range');
    bytes.set(new Uint8Array(data), offset - begin);
  }
  return bytes;
}

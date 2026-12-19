import createClient, { type ClientPathsWithMethod, type FetchOptions, type FetchResponse, type MaybeOptionalInit } from 'openapi-fetch';
import { clearCurrentUser } from '@/lib/query';
import { workspaceAPIPath } from '@/lib/workspace';
import type { paths } from '@/api/schema';

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

async function checkResponse(response: Response, path: string) {
  if (response.ok) return;
  if (response.status === 401 && path !== '/api/login/email' && path !== '/api/me') clearCurrentUser();
  const body: unknown = await response.json().catch(() => null);
  const error = body && typeof body === 'object' && 'error' in body ? body.error : undefined;
  const message = typeof error === 'string' && error ? error : response.statusText;
  throw new ApiError(response.status, message);
}

// Scope the URL before Request construction so uploads and JSON bodies retain their normal transport.
class WorkspaceRequest extends Request {
  constructor(input: RequestInfo | URL, init?: RequestInit, workspaceId?: string) {
    if (typeof input === 'string') {
      const url = new URL(input, location.origin);
      url.pathname = workspaceAPIPath(url.pathname, workspaceId);
      input = url;
    }
    super(input, init);
    // The UI uses typed views (including pagination and conversation snapshots).
    if (input instanceof URL && (input.pathname.startsWith('/apis/') || input.pathname.startsWith('/api/v1/namespaces'))) {
      this.headers.set('Accept', 'application/vnd.agentuse.dto+json');
    }
  }
}

function createTransport(workspaceId?: string) {
  class ScopedRequest extends WorkspaceRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      super(input, init, workspaceId);
    }
  }
  const client = createClient<paths>({ baseUrl: location.origin, Request: ScopedRequest });
  client.use({
    async onResponse({ response, schemaPath }) { await checkResponse(response, schemaPath); },
  });
  return client;
}

const transport = createTransport();

type SuccessData<Result> = Result extends { data: infer Data } ? Data : never;
type Method = 'get' | 'post' | 'put' | 'patch' | 'delete';
type APIPath<M extends Method> = ClientPathsWithMethod<typeof transport, M>;
type ParseOption<Operation> = Operation extends { responses: { 200: { content: Record<string, Blob> } } }
  ? { parseAs: 'blob' }
  : Operation extends { responses: { 206: { content: Record<string, Blob> } } }
    ? { parseAs: 'arrayBuffer' }
    : { parseAs?: never };
type APIResponse<M extends Method, P extends APIPath<M>> = FetchResponse<NonNullable<paths[P][M]>, ParseOption<paths[P][M]>, `${string}/${string}`>;
type APIOptions<M extends Method, P extends APIPath<M>> = Omit<FetchOptions<paths[P][M]>, 'parseAs'> & ParseOption<paths[P][M]>;
type APIArguments<M extends Method, P extends APIPath<M>> = undefined extends MaybeOptionalInit<paths[P], M>
  ? [options?: APIOptions<M, P>]
  : [options: APIOptions<M, P>];
type APIClient = {
  [M in Method as Uppercase<M>]: <P extends APIPath<M>>(path: P, ...args: NoInfer<APIArguments<M, P>>) => Promise<APIResponse<M, P>>;
};

// Infer options from the path alone so excess body and query fields are checked.
export const api = transport as APIClient;
export const workspaceApi = (id?: string): APIClient => id ? createTransport(id) as APIClient : api;

// The middleware throws on error responses before openapi-fetch parses the body.
export async function apiData<Result extends { data?: unknown; error?: unknown }>(request: Promise<Result>): Promise<SuccessData<Result>> {
  const result = await request;
  if ('error' in result) throw result.error;
  return result.data as SuccessData<Result>;
}

export function multipartBody(fields: Record<string, string | Blob | undefined>) {
  const body = new FormData();
  for (const [key, value] of Object.entries(fields)) {
    if (value !== undefined) body.append(key, value);
  }
  return body;
}

export type Resource<Spec, Status> = {
  metadata: { name: string; uid: string; namespace: string; creationTimestamp: string };
  spec: Spec;
  status: Status;
};

export async function getResource<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(workspaceAPIPath(path), { signal, headers: { Accept: 'application/json' } });
  await checkResponse(response, path);
  return response.json();
}

export async function fetchFile(path: string, signal?: AbortSignal) {
  const scoped = workspaceAPIPath(path);
  const response = await fetch(scoped, { signal });
  await checkResponse(response, path);
  return response;
}

export async function downloadFile(path: string, filename: string) {
  saveDownload(await (await fetchFile(path)).blob(), filename);
}

export function saveDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

// Kubernetes-style resource operations may return either a resource, Status,
// or an empty acknowledgement. Refetch the object after the write.
export async function sendResource(path: string, method: 'POST' | 'PUT' | 'DELETE', body?: unknown) {
  const response = await fetch(workspaceAPIPath(path), {
    method, headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  await checkResponse(response, path);
  return response;
}

export async function writeResource(...args: Parameters<typeof sendResource>) {
  await sendResource(...args);
}

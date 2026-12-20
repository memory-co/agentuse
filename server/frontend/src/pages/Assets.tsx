import { useId, useState } from 'react';
import { Activity, Database, FileText, GitBranch, Sparkles } from 'lucide-react';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useMutation, useQuery } from '@tanstack/react-query';
import { MarkdownEditor } from '@/components/MarkdownEditor';
import { FilePreview } from '@/components/FilePreview';
import { SavedResourcePage } from '@/components/SavedResourcePage';
import { useListView } from '@/components/SavedViewPage';
import { useFilterPeople } from '@/services/users';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { PageTree } from '@/components/PageTree';
import { api, apiData, downloadFile, fetchFile } from '@/api/client';
import { useLocale, useT } from '@/lib/i18n';
import type { User } from '@/lib/types';
import { fmtTime } from '@/lib/utils';
import { assetHref, workspaceHref } from '@/lib/workspace';
import { AccessLabel, ResourceAccess, RoleLabel } from '@/components/ResourceAccess';
import { type Grant } from '@/services/permissions';
import { Textarea } from '@/components/ui/textarea';
import { useAttachments } from '@/services/attachments';
import { useAddAsset, useAsset, useAssets, useAssetVersions, useDropAsset, usePublishAssetVersion, useUploadAsset, type Asset, type AssetVersion } from '@/services/assets';
import { useConversations } from '@/services/conversations';
const kinds = ['file', 'skill', 'database', 'timeseries', 'repository'] as const;
const kindIcons = { file: FileText, skill: Sparkles, database: Database, timeseries: Activity, repository: GitBranch };
const templates = {
  timeseries: { driver: 'prometheus', url: 'https://prometheus.example.com', timeout: '15s' },
  database: { driver: 'postgres', host: 'db.example.com', port: 5432, database: 'app', username: 'reader', credential_ref: 'db-reader' },
  repository: { url: 'https://git.example.com/team/project.git', ref: 'main', credential_ref: 'git-reader' },
};

export function Assets({ me, id, viewKey }: { me: User; id: string; viewKey: string }) {
  const t = useT();
  const state = useListView('asset', viewKey);
  const assets = useAssets(state.filters, !state.unresolved, state.category);
  const detail = useAsset(state.unresolved ? '' : id, assets.data?.find(asset => asset.id === id));
  const people = useFilterPeople(me);
  const [adding, setAdding] = useState(false);
  return <>
    <SavedResourcePage state={state} userID={me.id} list={assets} detail={detail}
      canCategorize={asset => asset.code !== 'agentuse' && (asset.owner === me.id || me.role === 'admin')} error={people.error}
      selected={id} href={id => assetHref({ id, viewKey })} name={item => item.name}
      fields={[
        { value: 'kind', label: t('v4.assetType'), choices: new Map(kinds.map(kind => [kind, t(`asset.${kind}`)])) },
        { value: 'owner', label: t('v4.owner'), choices: people.names },
        { value: 'access', label: t('access.scope'), choices: new Map([
          ['private', t('access.private')], ['shared', t('access.shared')], ['namespace', t('access.namespaceUse')], ['conversation', t('asset.conversation')],
        ]) },
      ]}
      actions={<Button size="sm" onClick={() => setAdding(true)}>{t('v4.addAsset')}</Button>}
      columns={[
        { key: 'kind', label: t('v4.assetType'), compact: true, value: item => t(`asset.${item.kind}`) },
        { key: 'version', label: t('v4.version'), value: item => 'v' + item.current_version },
        { key: 'access', label: t('access.scope'), value: item => item.conversation_id ? t('asset.conversation') : <AccessLabel resource={item} /> },
        { key: 'owner', label: t('v4.owner'), value: item => item.code === 'agentuse' ? t('asset.system') : people.names.get(item.owner) ?? item.owner },
      ]}
      renderDetail={(item, close) => <AssetDetails names={people.names} admin={me.role === 'admin'} onDelete={close} key={item.id} item={item} editable={item.code !== 'agentuse' && (item.owner === me.id || me.role === 'admin')} />}
    />
    <Dialog open={adding} onOpenChange={setAdding}><DialogContent className="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-2xl">
      <DialogTitle>{t('v4.addAsset')}</DialogTitle>
      {adding && <AddAssetForm names={people.names} owner={me.id} onSaved={() => setAdding(false)} />}
    </DialogContent></Dialog>
  </>;
}

function AssetContent({ kind, disabled, onChange, previous }: {
  kind: Asset['kind']; disabled: boolean; onChange: (file: File | undefined) => void; previous?: string;
}) {
  const t = useT();
  const config = kind === 'timeseries' || kind === 'database' || kind === 'repository';
  const source = useQuery({
    queryKey: ['assets', 'config', previous], enabled: config && !!previous,
    queryFn: async ({ signal }) => (await fetchFile(previous!, signal)).text(),
    staleTime: Infinity,
  });
  if (!config) return <>
    {kind === 'skill' && <p className="text-muted-foreground">{t('asset.skillHint')}</p>}
    <Input type="file" accept={kind === 'skill' ? '.zip' : undefined} aria-label={t('asset.selectFile')} required disabled={disabled}
      onChange={event => onChange(event.target.files?.[0])} />
  </>;
  if (previous && source.isPending) return <Loading />;
  if (previous && source.isError) return <ErrorState error={source.error} />;
  return <>
    <p className="text-muted-foreground">{t('asset.configHint')}</p>
    <Textarea className="min-h-44 font-mono" spellCheck={false} aria-label={t('asset.config')} required disabled={disabled}
      defaultValue={source.data ?? JSON.stringify(templates[kind], null, 2)}
      onChange={event => onChange(new File([event.target.value], kind + '.json', { type: 'application/json' }))} />
  </>;
}

function DataSourcePreview({ item, version, admin }: { item: Asset; version: AssetVersion; admin: boolean }) {
  const zh = useLocale() === 'zh';
  const [query, setQuery] = useState(item.kind === 'database' ? 'SELECT 1' : item.code === 'agentuse' ? 'sum(agentuse_device_online) or vector(0)' : 'up');
  const preview = useMutation({
    mutationFn: (test: boolean) => {
      const params = { path: { id: item.id } };
      const body = { version: version.version, query };
      return test ? apiData(api.POST('/api/assets/{id}/test', { params, body }))
        : apiData(api.POST('/api/assets/{id}/query', { params, body }));
    },
  });
  return <div className="grid min-w-0 gap-3 rounded-xl border p-4">
    {item.code !== 'agentuse' && <div className="grid gap-1 break-all text-muted-foreground">
      <code>ID · {item.id}</code>
      <code>SHA-256 · {version.sha256}</code>
      <a className="ui-link" href={workspaceHref('/settings/design/asset')}>{zh ? '配置数据源授权' : 'Configure data source access'}</a>
    </div>}
    <Textarea className="font-mono" aria-label={item.kind === 'database' ? 'SQL' : 'PromQL'} value={query}
      onChange={e => { setQuery(e.target.value); preview.reset(); }} />
    <div className="flex flex-wrap justify-end gap-2">
      {admin && <Button size="sm" variant="outline" disabled={preview.isPending} onClick={() => preview.mutate(true)}>{zh ? '测试连接' : 'Test connection'}</Button>}
      <Button size="sm" disabled={!query.trim() || preview.isPending} onClick={() => preview.mutate(false)}>{zh ? '查询预览' : 'Preview query'}</Button>
    </div>
    {preview.isPending && <Loading />}
    {preview.error && <ErrorState error={preview.error} />}
    {preview.isSuccess && (preview.variables ? <p>{zh ? '连接成功' : 'Connected'}</p> : preview.data.length
      ? <PageTree node={{ type: 'Table', frames: preview.data }} /> : <p>{zh ? '暂无数据' : 'No data'}</p>)}
  </div>;
}

const markdownExtension = /\.(?:md|markdown)$/i;

function markdownFile(name: string, text: string) {
  return new File([text], markdownExtension.test(name) ? name : name + '.md', { type: 'text/markdown' });
}

function EditDocument({ base, close }: { base: AssetVersion; close: () => void }) {
  const t = useT();
  const [draft, setDraft] = useState<string>();
  const publish = usePublishAssetVersion(base.asset_id);
  // Get the complete, pinned version. A paged file preview could truncate the next version.
  const source = useQuery({
    queryKey: ['assets', 'markdown', base.id],
    queryFn: async ({ signal }) => {
      const file = await fetchFile(base.download_path, signal);
      return new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer());
    },
    staleTime: Infinity,
  });
  const ready = !!draft?.trim() && draft !== source.data && !publish.isPending;
  return <form className="grid min-w-0 grid-cols-1 gap-3 rounded-lg border p-3" onSubmit={event => {
    event.preventDefault();
    if (ready && draft) publish.mutate({ file: markdownFile(base.filename, draft), base_version: base.version }, { onSuccess: close });
  }}>
    {source.isPending ? <Loading /> : source.isError ? <ErrorState error={source.error} /> :
      <MarkdownEditor label={base.filename} value={draft ?? source.data} disabled={publish.isPending} onChange={setDraft} />}
    <div className="flex justify-end gap-2">
      <Button type="button" size="sm" variant="ghost" disabled={publish.isPending} onClick={close}>{t('common.cancel')}</Button>
      <Button type="submit" size="sm" disabled={!ready}>{t('asset.publishVersion')}</Button>
    </div>
    {publish.isError && <ErrorState error={publish.error} />}
  </form>;
}

function AssetDetails({ item, editable, onDelete, admin, names }: { names: Map<string, string>; admin: boolean; item: Asset; editable: boolean; onDelete: () => void }) {
  const t = useT();
  const locale = useLocale();
  const viewer = !admin && item.access_role === 'viewer';
  const canEdit = editable || item.access_role === 'editor';
  const versions = useAssetVersions(item.id, !viewer);
  const remove = useDropAsset(item.id);
  const publish = usePublishAssetVersion(item.id);
  const current = versions.data?.find(v => v.version === item.current_version);
  const [base, setBase] = useState<AssetVersion>();
  const [documentBase, setDocumentBase] = useState<AssetVersion>();
  const [preview, setPreview] = useState<AssetVersion>();
  const [file, setFile] = useState<File>();
  const download = useMutation({
    mutationFn: (version: AssetVersion) => downloadFile(version.download_path, version.filename),
  });
  if (viewer) return <section className="grid gap-3">
    <p className="text-muted-foreground"><RoleLabel resource={item} /> · v{item.current_version}</p>
    {item.description && <p className="whitespace-pre-wrap break-words">{item.description}</p>}
  </section>;
  return <section className="grid gap-4">
    <div className="flex flex-wrap items-center gap-2">
      {editable && !item.conversation_id && <ResourceAccess kind="assets" owner={item.owner} names={names} resource={item} />}
      {!editable && item.access_role && <RoleLabel resource={item} />}
      {canEdit && !base && !documentBase && current && <>
        {item.kind === 'file' && markdownExtension.test(current.filename) && current.size_bytes <= 1024 * 1024 &&
          <Button size="sm" variant="outline" onClick={() => setDocumentBase(current)}>{t('asset.editDocument')}</Button>}
        <Button size="sm" onClick={() => { publish.reset(); setBase(current); }}>{t('asset.publishVersion')}</Button>
      </>}
      {item.conversation_id && <a className="ui-link" href={workspaceHref('/explore/conversations/' + encodeURIComponent(item.conversation_id))}>{t('asset.sourceConversation')}</a>}
      {editable && <Confirm title={t('common.delete')} description={t('asset.deleteDescription')}
        action={t('common.delete')} onConfirm={() => remove.mutate(undefined, { onSuccess: onDelete })}><Button variant="ghost" size="sm" disabled={remove.isPending}>{t('common.delete')}</Button></Confirm>}
    </div>
    {item.code && <div className="flex flex-wrap items-center gap-2">{t('asset.code')} <code>{item.code}</code>{item.code === 'agentuse' && <StatusBadge tone="muted">{t('asset.system')}</StatusBadge>}</div>}
    {item.description && <p className="whitespace-pre-wrap break-words">{item.description}</p>}
    {item.code && current && <DataSourcePreview key={current.id} item={item} version={current} admin={admin} />}
    {canEdit && documentBase && <EditDocument base={documentBase} close={() => setDocumentBase(undefined)} />}
    {canEdit && base !== undefined && <form className="grid gap-3 rounded-lg border p-3" onSubmit={event => {
      event.preventDefault();
      if (file) publish.mutate({ file, base_version: base.version }, { onSuccess: () => { setBase(undefined); setFile(undefined); } });
    }}>
      <AssetContent kind={item.kind} disabled={publish.isPending} onChange={setFile} previous={base.download_path} />
      <div className="flex justify-end gap-2">
        <Button type="button" size="sm" variant="ghost" disabled={publish.isPending} onClick={() => { setBase(undefined); setFile(undefined); }}>{t('common.cancel')}</Button>
        <Button type="submit" size="sm" disabled={!file || publish.isPending}>{t('asset.publishVersion')}</Button>
      </div>
      {publish.isError && <ErrorState error={publish.error} />}
    </form>}
    <h2>{t('asset.versions')}</h2>
    {versions.isPending && <Loading />}
    {versions.isError && <ErrorState error={versions.error} />}
    {versions.data && <ul className="divide-y rounded-lg border">
      {versions.data.map(version => <li key={version.id} className="flex flex-wrap items-center gap-2 p-3">
        <div className="min-w-0 flex-1 basis-44">
          <div className="flex flex-wrap items-center gap-2">
            <span>v{version.version}</span>
            <span className="min-w-0 break-all">{version.filename}</span>
            {version.version === item.current_version && <StatusBadge tone="muted">{t('asset.currentVersion')}</StatusBadge>}
          </div>
          <p className="mt-1 text-muted-foreground">{version.size_bytes.toLocaleString(locale)} B · {fmtTime(version.created_at)}</p>
        </div>
        <Button size="sm" variant="outline" onClick={() => setPreview(version)}>{t('preview.open')}</Button>
        <Button size="sm" variant="outline" disabled={download.isPending} onClick={() => download.mutate(version)}>{t('attachment.download')}</Button>
      </li>)}
    </ul>}
    <Dialog open={!!preview} onOpenChange={open => { if (!open) setPreview(undefined); }}>
      <DialogContent className="flex h-[85dvh] max-h-none w-[calc(100%-1rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl">
        {preview && <>
          <div className="flex shrink-0 items-center gap-3 border-b py-3 pl-4 pr-12">
            <DialogTitle className="min-w-0 flex-1 truncate">{preview.filename} · v{preview.version}</DialogTitle>
            <Button size="sm" variant="outline" disabled={download.isPending} onClick={() => download.mutate(preview)}>{t('attachment.download')}</Button>
          </div>
          <div className="min-h-0 flex-1 overflow-auto bg-muted/10"><FilePreview key={preview.id} file={preview} /></div>
          {download.isError && <ErrorState error={download.error} />}
        </>}
      </DialogContent>
    </Dialog>
    {(remove.isError || download.isError) && <ErrorState error={remove.error ?? download.error} />}
  </section>;
}

type NewAssetProps = { owner: string; names: Map<string, string>; onSaved: () => void };

function AddAssetForm(props: NewAssetProps) {
  const [kind, setKind] = useState<Asset['kind']>('file');
  return <AssetForm key={kind} kind={kind} onKind={setKind} {...props} />;
}

function AssetForm({ kind, onKind, onSaved, names, owner }: NewAssetProps & { kind: Asset['kind']; onKind: (value: Asset['kind']) => void }) {
  const t = useT();
  const [access, setAccess] = useState<Grant[]>([]);
  const [code, setCode] = useState('');
  const [description, setDescription] = useState('');
  const suggestions = useId();
  const [source, setSource] = useState<'upload' | 'conversation' | 'markdown'>('upload');
  const [markdown, setMarkdown] = useState('');
  const [name, setName] = useState('');
  const [conversation, setConversation] = useState('');
  const [attachment, setAttachment] = useState('');
  const [file, setFile] = useState<File>();
  const collect = useAddAsset();
  const upload = useUploadAsset();
  const fromConversation = source === 'conversation';
  const writing = source === 'markdown';
  const list = useConversations(fromConversation);
  const files = useAttachments(conversation, fromConversation && !!conversation);
  const pending = collect.isPending || upload.isPending;
  const ready = fromConversation ? !!attachment : writing ? !!name.trim() && !!markdown.trim() : !!file;
  return <form className="grid grid-cols-1 gap-4" onSubmit={event => {
    event.preventDefault();
    if (pending || !ready) return;
    if (fromConversation) {
      collect.mutate({ kind: 'file', name, conversation_id: conversation, attachment_id: attachment }, { onSuccess: onSaved });
    } else {
      const content = writing ? markdownFile(name.trim(), markdown) : file;
      if (content) upload.mutate({ file: content, name, code: code || undefined, description, kind, access }, { onSuccess: onSaved });
    }
  }}>
    {(list.isLoading || files.isLoading) && <Loading />}
    <fieldset disabled={pending} className="min-w-0">
      <legend className="mb-2">{t('v4.assetType')}</legend>
      <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-5">
        {kinds.map(k => {
          const Icon = kindIcons[k];
          return <button key={k} type="button" aria-pressed={kind === k} onClick={() => onKind(k)}
            className="flex min-w-0 flex-col items-center justify-center gap-1.5 rounded-lg border px-1 py-3 text-muted-foreground hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring aria-pressed:border-foreground aria-pressed:bg-muted aria-pressed:text-foreground">
            <Icon className="size-5" />{t(`asset.${k}`)}
          </button>;
        })}
      </div>
    </fieldset>
    {kind === 'file' && <div className="grid gap-2">
      <span>{t('asset.source')}</span>
      <Tabs value={source} onValueChange={value => {
        setSource(value === 'conversation' || value === 'markdown' ? value : 'upload');
        setFile(undefined);
        collect.reset();
        upload.reset();
      }}>
        <TabsList className="w-full" aria-label={t('asset.source')}>
          <TabsTrigger value="upload" disabled={pending}>{t('asset.upload')}</TabsTrigger>
          <TabsTrigger value="markdown" disabled={pending}>{t('asset.markdown')}</TabsTrigger>
          <TabsTrigger value="conversation" disabled={pending}>{t('asset.collect')}</TabsTrigger>
        </TabsList>
      </Tabs>
    </div>}
    {kind !== 'skill' && <Input required={kind !== 'file' || writing} aria-label={t('v4.assetName')} placeholder={t('v4.assetName')} maxLength={191} value={name} disabled={pending} onChange={event => setName(event.target.value)} />}
    {(kind === 'database' || kind === 'timeseries') && <Input required aria-label={t('asset.code')} placeholder={t('asset.code') + ' · production-' + (kind === 'database' ? 'db' : 'prometheus')} maxLength={128} pattern="[A-Za-z0-9][A-Za-z0-9_.\-]*" value={code} disabled={pending} onChange={event => setCode(event.target.value)} />}
    {!fromConversation && <>
      {kind !== 'skill' && <Input placeholder={t('asset.description')} aria-label={t('asset.description')} value={description} disabled={pending} onChange={event => setDescription(event.target.value)} />}
      <div className="flex items-center justify-between gap-2"><span className="shrink-0">{t('access.title')}</span><ResourceAccess kind="assets" owner={owner} names={names} value={access} onChange={setAccess} /></div>
    </>}
    {fromConversation ? <>
      <Input aria-label={t('v4.conversationID')} placeholder={t('v4.conversationID')} list={suggestions} required disabled={pending} value={conversation}
        onChange={event => { setConversation(event.target.value.trim()); setAttachment(''); }} />
      <datalist id={suggestions}>{list.data?.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</datalist>
      {conversation && files.isError && <ErrorState error={files.error} />}
      <select className="min-w-0 rounded-md border p-2" aria-label={t('attachment.files')} required disabled={pending} value={attachment} onChange={event => setAttachment(event.target.value)}>
        <option value="">{t('attachment.files')}</option>
        {files.data?.map(item => <option key={item.id} value={item.id}>{item.relative_path}</option>)}
      </select>
    </> : writing ? <MarkdownEditor label={t('asset.document')} disabled={pending} value={markdown} onChange={setMarkdown} />
      : <AssetContent kind={kind} disabled={pending} onChange={setFile} />}
    <Button type="submit" disabled={pending || !ready}>{t('common.create')}</Button>
    {(collect.isError || upload.isError) && <ErrorState error={collect.error ?? upload.error} />}
  </form>;
}

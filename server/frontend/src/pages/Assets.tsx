import { useId, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Catalog } from '@/components/Catalog';
import { Confirm, ErrorState, Loading, StatusBadge } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { downloadFile } from '@/api/client';
import { useLocale, useT } from '@/lib/i18n';
import type { Skill, User } from '@/lib/types';
import { fmtTime } from '@/lib/utils';
import { workspaceHref } from '@/lib/workspace';
import { SkillDetails, SkillUploadForm } from '@/pages/Skills';
import { useAttachments } from '@/services/attachments';
import { useAddAsset, useAssets, useAssetVersions, useDropAsset, usePublishAssetVersion, useUploadAsset, type Asset, type AssetVersion } from '@/services/assets';
import { useConversations } from '@/services/conversations';
import { useSkills } from '@/services/skills';

type AssetRow = { kind: 'skill'; id: string; owner: string; name: string; skill: Skill } | Asset;

export function Assets({ me }: { me: User }) {
  const t = useT();
  const skills = useSkills();
  const assets = useAssets();
  const [adding, setAdding] = useState(false);
  const [publish, setPublish] = useState<Skill | null>(null);
  const rows: AssetRow[] = [
    ...(skills.data ?? []).map((skill): AssetRow => ({ kind: 'skill', id: skill.id, owner: skill.user_id, name: skill.current_version.name, skill })),
    ...(assets.data ?? []),
  ];
  const kinds = { skill: 'Skills', artifact: t('v4.artifacts') };
  return <>
    <Catalog title={t('nav.assets')} helpSection="assets" entries={rows} identify={item => item.kind + ':' + item.id} name={item => item.name}
      actions={<Button size="sm" onClick={() => { setPublish(null); setAdding(true); }}>{t('v4.addAsset')}</Button>}
      pending={skills.isPending || assets.isPending}
      empty={skills.isError || assets.isError ? <ErrorState error={skills.error ?? assets.error} /> : undefined}
      personal={[{ id: 'mine', label: t('v4.myAssets'), matches: item => item.owner === me.id }]}
      shared={[{ id: 'all', label: t('v4.all'), matches: () => true }, ...Object.entries(kinds).map(([kind, label]) => ({
        id: kind, label, matches: (item: AssetRow) => item.kind === kind,
      }))]}
      columns={[
        { key: 'kind', label: t('v4.assetType'), compact: true, value: item => kinds[item.kind] },
        { key: 'version', label: t('v4.version'), value: item => 'v' + (item.kind === 'skill' ? item.skill.current_version.version : item.current_version) },
        { key: 'owner', label: t('v4.owner'), value: item => item.owner === me.id ? t('v4.me') : item.owner },
      ]}
      detail={item => item.kind === 'skill' ? <SkillDetails key={item.id} skill={item.skill} me={me} onPublish={() => { setPublish(item.skill); setAdding(true); }} />
        : <AssetDetails key={item.id} item={item} editable={item.owner === me.id || me.role === 'admin'} />}
    />
    <Dialog open={adding} onOpenChange={setAdding}><DialogContent>
      <DialogTitle>{publish ? publish.current_version.name : t('v4.addAsset')}</DialogTitle>
      {adding && (publish ? <SkillUploadForm skill={publish} onSaved={() => setAdding(false)} />
        : <AddAssetForm onSaved={() => setAdding(false)} />)}
    </DialogContent></Dialog>
  </>;
}

function AssetDetails({ item, editable }: { item: Asset; editable: boolean }) {
  const t = useT();
  const locale = useLocale();
  const versions = useAssetVersions(item.id);
  const remove = useDropAsset(item.id);
  const publish = usePublishAssetVersion(item.id);
  const [base, setBase] = useState<number>();
  const [file, setFile] = useState<File>();
  const download = useMutation({
    mutationFn: (version: AssetVersion) => downloadFile(version.download_path, version.filename),
  });
  return <section className="grid gap-4 text-sm">
    <div className="flex flex-wrap items-center gap-2">
      {editable && base === undefined && <Button size="sm" onClick={() => { publish.reset(); setBase(item.current_version); }}>{t('asset.publishVersion')}</Button>}
      {item.conversation_id && <a className="text-link underline" href={workspaceHref('/explore/conversations/' + encodeURIComponent(item.conversation_id))}>{t('asset.sourceConversation')}</a>}
      {editable && <Confirm title={t('common.delete')} description={t('asset.deleteDescription')}
        action={t('common.delete')} onConfirm={() => remove.mutate()}><Button variant="ghost" size="sm" disabled={remove.isPending}>{t('common.delete')}</Button></Confirm>}
    </div>
    {base !== undefined && <form className="grid gap-3 rounded-lg border p-3" onSubmit={event => {
      event.preventDefault();
      if (file) publish.mutate({ file, base_version: base }, { onSuccess: () => { setBase(undefined); setFile(undefined); } });
    }}>
      <Input type="file" aria-label={t('asset.selectFile')} required disabled={publish.isPending}
        onChange={event => setFile(event.target.files?.[0])} />
      <div className="flex justify-end gap-2">
        <Button type="button" size="sm" variant="ghost" disabled={publish.isPending} onClick={() => { setBase(undefined); setFile(undefined); }}>{t('common.cancel')}</Button>
        <Button type="submit" size="sm" disabled={!file || publish.isPending}>{t('asset.publishVersion')}</Button>
      </div>
      {publish.isError && <ErrorState error={publish.error} />}
    </form>}
    <h2 className="font-semibold">{t('asset.versions')}</h2>
    {versions.isPending && <Loading />}
    {versions.isError && <ErrorState error={versions.error} />}
    {versions.data && <ul className="divide-y rounded-lg border">
      {versions.data.map(version => <li key={version.id} className="flex flex-wrap items-center gap-2 p-3">
        <div className="min-w-0 flex-1 basis-44">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium">v{version.version}</span>
            <span className="min-w-0 break-all">{version.filename}</span>
            {version.version === item.current_version && <StatusBadge tone="muted">{t('asset.currentVersion')}</StatusBadge>}
          </div>
          <p className="mt-1 text-xs text-muted-foreground">{version.size_bytes.toLocaleString(locale)} B · {fmtTime(version.created_at)}</p>
        </div>
        <Button size="sm" variant="outline" disabled={download.isPending} onClick={() => download.mutate(version)}>{t('attachment.download')}</Button>
      </li>)}
    </ul>}
    {(remove.isError || download.isError) && <ErrorState error={remove.error ?? download.error} />}
  </section>;
}

function AddAssetForm({ onSaved }: { onSaved: () => void }) {
  const t = useT();
  const [kind, setKind] = useState<'artifact' | 'skill'>('artifact');
  return <div className="grid gap-3">
    <select className="rounded-md border p-2" value={kind} aria-label={t('v4.assetType')} onChange={event => setKind(event.target.value as typeof kind)}>
      <option value="artifact">{t('v4.artifacts')}</option><option value="skill">Skills</option>
    </select>
    {kind === 'skill' ? <SkillUploadForm skill={null} onSaved={onSaved} /> : <AddFileAssetForm onSaved={onSaved} />}
  </div>;
}

function AddFileAssetForm({ onSaved }: { onSaved: () => void }) {
  const t = useT();
  const suggestions = useId();
  const [source, setSource] = useState<'upload' | 'conversation'>('upload');
  const [name, setName] = useState('');
  const [conversation, setConversation] = useState('');
  const [attachment, setAttachment] = useState('');
  const [file, setFile] = useState<File>();
  const collect = useAddAsset();
  const upload = useUploadAsset();
  const fromConversation = source === 'conversation';
  const list = useConversations(fromConversation);
  const files = useAttachments(conversation, fromConversation && !!conversation);
  const pending = collect.isPending || upload.isPending;
  return <form className="grid gap-3" onSubmit={event => {
    event.preventDefault();
    if (pending) return;
    if (fromConversation) {
      collect.mutate({ kind: 'artifact', name, conversation_id: conversation, attachment_id: attachment }, { onSuccess: onSaved });
    } else if (file) {
      upload.mutate({ file, name }, { onSuccess: onSaved });
    }
  }}>
    {(list.isLoading || files.isLoading) && <Loading />}
    <select className="rounded-md border p-2" value={source} disabled={pending} aria-label={t('asset.source')}
      onChange={event => { setSource(event.target.value as typeof source); setFile(undefined); collect.reset(); upload.reset(); }}>
      <option value="upload">{t('asset.upload')}</option>
      <option value="conversation">{t('asset.collect')}</option>
    </select>
    <Input aria-label={t('v4.assetName')} placeholder={t('v4.assetName')} maxLength={191} value={name} disabled={pending} onChange={event => setName(event.target.value)} />
    {fromConversation ? <>
      <Input aria-label={t('v4.conversationID')} placeholder={t('v4.conversationID')} list={suggestions} required disabled={pending} value={conversation}
        onChange={event => { setConversation(event.target.value.trim()); setAttachment(''); }} />
      <datalist id={suggestions}>{list.data?.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</datalist>
      {conversation && files.isError && <ErrorState error={files.error} />}
      <select className="rounded-md border p-2" aria-label={t('attachment.files')} required disabled={pending} value={attachment} onChange={event => setAttachment(event.target.value)}>
        <option value="">{t('attachment.files')}</option>
        {files.data?.map(item => <option key={item.id} value={item.id}>{item.relative_path}</option>)}
      </select>
    </> : <Input type="file" aria-label={t('asset.selectFile')} required disabled={pending} onChange={event => setFile(event.target.files?.[0])} />}
    <Button type="submit" disabled={pending || (fromConversation ? !attachment : !file)}>{t('common.create')}</Button>
    {(collect.isError || upload.isError) && <ErrorState error={collect.error ?? upload.error} />}
  </form>;
}

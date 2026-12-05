import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Catalog } from '@/components/Catalog';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { downloadFile } from '@/api/client';
import { useT } from '@/lib/i18n';
import type { Skill, User } from '@/lib/types';
import { workspaceHref } from '@/lib/workspace';
import { SkillDetails, SkillUploadForm } from '@/pages/Skills';
import { useAttachments } from '@/services/attachments';
import { useAddAsset, useAssetReferences, useDropAsset, type AssetReference } from '@/services/catalog';
import { useConversations } from '@/services/conversations';
import { useSkills } from '@/services/skills';

type Asset = { kind: 'skill'; id: string; owner: string; name: string; skill: Skill } | AssetReference;

export function Assets({ me }: { me: User }) {
  const t = useT();
  const skills = useSkills();
  const assets = useAssetReferences();
  const drop = useDropAsset();
  const [adding, setAdding] = useState(false);
  const [publish, setPublish] = useState<Skill | null>(null);
  const download = useMutation({
    mutationFn: (item: AssetReference) => downloadFile(
      '/api/conversations/' + encodeURIComponent(item.conversation_id ?? '') + '/attachments/' + encodeURIComponent(item.attachment_id ?? '') + '/content',
      item.filename || item.name,
    ),
  });
  const rows: Asset[] = [
    ...(skills.data ?? []).map((skill): Asset => ({ kind: 'skill', id: skill.id, owner: skill.user_id, name: skill.current_version.name, skill })),
    ...(assets.data ?? []),
  ];
  const kinds = [{ kind: 'skill', label: 'Skills' }, { kind: 'repository', label: t('v4.repositories') }, { kind: 'artifact', label: t('v4.artifacts') }];
  return <>
    <Catalog title={t('nav.assets')} helpSection="assets" entries={rows} identify={item => item.kind + ':' + item.id} name={item => item.name}
      actions={<Button size="sm" onClick={() => { setPublish(null); setAdding(true); }}>{t('v4.addAsset')}</Button>}
      empty={skills.isPending || assets.isPending ? <Loading />
        : skills.isError || assets.isError ? <ErrorState error={skills.error ?? assets.error} /> : undefined}
      personal={[{ id: 'mine', label: t('v4.myAssets'), matches: item => item.owner === me.id }]}
      shared={[{ id: 'all', label: t('v4.all'), matches: () => true }, ...kinds.map(({ kind, label }) => ({
        id: kind, label, matches: (item: Asset) => item.kind === kind,
      }))]}
      columns={[
        { key: 'kind', label: t('v4.assetType'), compact: true, value: item => kinds.find(kind => kind.kind === item.kind)?.label },
        { key: 'version', label: t('v4.version'), value: item => item.kind === 'skill' ? 'v' + item.skill.current_version.version : item.filename || item.url || '—' },
        { key: 'owner', label: t('v4.owner'), value: item => item.owner === me.id ? t('v4.me') : item.owner },
      ]}
      detail={item => item.kind === 'skill' ? <SkillDetails key={item.id} skill={item.skill} me={me} onPublish={() => { setPublish(item.skill); setAdding(true); }} />
        : <section className="grid gap-3 text-sm">
          {item.kind === 'repository' && item.url && <a className="break-all text-link underline" href={item.url} target="_blank" rel="noreferrer">{item.url}</a>}
          {item.kind === 'artifact' && <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" onClick={() => download.mutate(item)} disabled={download.isPending}>{t('attachment.download')}</Button>
            <a className="text-link underline" href={workspaceHref('/explore/conversations/' + encodeURIComponent(item.conversation_id ?? ''))}>{t('nest.fullConversation')}</a>
          </div>}
          {(item.owner === me.id || me.role === 'admin') && <Confirm title={t('common.delete')} description={item.name}
            action={t('common.delete')} onConfirm={() => drop.mutate(item.id)}><Button variant="ghost" size="sm" className="w-fit">{t('common.delete')}</Button></Confirm>}
          {(drop.isError || download.isError) && <ErrorState error={drop.error ?? download.error} />}
        </section>}
    />
    <Dialog open={adding} onOpenChange={setAdding}><DialogContent>
      <DialogTitle>{publish ? publish.current_version.name : t('v4.addAsset')}</DialogTitle>
      {adding && (publish ? <SkillUploadForm skill={publish} onSaved={() => setAdding(false)} />
        : <AddAssetForm onSaved={() => setAdding(false)} />)}
    </DialogContent></Dialog>
  </>;
}

function AddAssetForm({ onSaved }: { onSaved: () => void }) {
  const t = useT();
  const [kind, setKind] = useState<'skill' | 'repository' | 'artifact'>('skill');
  const [name, setName] = useState('');
  const [url, setURL] = useState('');
  const [conversation, setConversation] = useState('');
  const [file, setFile] = useState('');
  const list = useConversations();
  const files = useAttachments(conversation, kind === 'artifact' && !!conversation);
  const create = useAddAsset();
  return <div className="grid gap-3">
    <select className="rounded-md border p-2" value={kind} aria-label={t('v4.assetType')} onChange={event => setKind(event.target.value as typeof kind)}>
      <option value="skill">Skills</option><option value="repository">{t('v4.repositories')}</option><option value="artifact">{t('v4.artifacts')}</option>
    </select>
    {kind === 'skill' ? <SkillUploadForm skill={null} onSaved={onSaved} /> : <form className="grid gap-3" onSubmit={event => {
      event.preventDefault();
      create.mutate(kind === 'repository' ? { kind, name, url } : { kind, name, conversation_id: conversation, attachment_id: file }, { onSuccess: onSaved });
    }}>
      <Input aria-label={t('v4.assetName')} placeholder={t('v4.assetName')} maxLength={191} required={kind === 'repository'} value={name} onChange={event => setName(event.target.value)} />
      {kind === 'repository' ? <Input type="url" aria-label={t('v4.repositoryURL')} placeholder={t('v4.repositoryURL')} required value={url} onChange={event => setURL(event.target.value)} />
        : <>
          <Input aria-label={t('v4.conversationID')} placeholder={t('v4.conversationID')} list="asset-conversations" required value={conversation} onChange={event => { setConversation(event.target.value.trim()); setFile(''); }} />
          <datalist id="asset-conversations">{list.data?.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</datalist>
          {conversation && files.isError && <ErrorState error={files.error} />}
          <select className="rounded-md border p-2" aria-label={t('attachment.files')} required value={file} onChange={event => setFile(event.target.value)}>
            <option value="">{t('attachment.files')}</option>{files.data?.map(item => <option key={item.id} value={item.id}>{item.relative_path}</option>)}
          </select>
        </>}
      <Button type="submit" disabled={create.isPending}>{t('common.create')}</Button>
      {create.isError && <ErrorState error={create.error} />}
    </form>}
  </div>;
}

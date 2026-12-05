import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Confirm, ErrorState, Loading } from '@/components/Shared';
import { useLocale, useT } from '@/lib/i18n';
import type { Skill, User } from '@/lib/types';
import { useDeleteSkill, useDownloadSkillVersion, useSkillVersions, useUploadSkill } from '@/services/skills';

export function SkillUploadForm({ skill, onSaved }: { skill: Skill | null; onSaved: () => void }) {
  const t = useT();
  const locale = useLocale();
  const [file, setFile] = useState<File | null>(null);
  const upload = useUploadSkill();
  return <form className="grid gap-3" onSubmit={event => {
    event.preventDefault();
    if (file) upload.mutate({ file, selected: skill }, { onSuccess: onSaved });
  }}>
    <p className="text-sm text-muted-foreground">{locale === 'zh' ? '上传根目录包含 SKILL.md 的 ZIP。发布后的版本保持不变。' : 'Upload a ZIP with SKILL.md at its root. Published versions are immutable.'}</p>
    <Input aria-label="Skill ZIP" type="file" accept=".zip,application/zip" onChange={event => setFile(event.target.files?.[0] ?? null)} required />
    <Button type="submit" disabled={!file || upload.isPending}>{skill ? t('v4.version') : t('common.create')}</Button>
    {upload.isError && <ErrorState error={upload.error} />}
  </form>;
}

export function SkillDetails({ skill, me, onPublish }: { skill: Skill; me: User; onPublish: () => void }) {
  const t = useT();
  const locale = useLocale();
  const [history, setHistory] = useState(false);
  const versions = useSkillVersions(history ? skill.id : '');
  const remove = useDeleteSkill();
  const download = useDownloadSkillVersion();
  return <div className="grid gap-3 text-sm">
    <p>v{skill.current_version.version} · {skill.current_version.description}</p>
    <div className="flex flex-wrap gap-2">
      <Button size="sm" variant="outline" onClick={() => download.mutate(skill.current_version)}>{locale === 'zh' ? '下载 ZIP' : 'Download ZIP'}</Button>
      <Button size="sm" variant="outline" aria-expanded={history} onClick={() => setHistory(value => !value)}>{locale === 'zh' ? '历史版本' : 'History'}</Button>
      {(me.role === 'admin' || me.id === skill.user_id) && <>
        <Button size="sm" variant="outline" onClick={onPublish}>{locale === 'zh' ? '上传新版本' : 'Upload version'}</Button>
        <Confirm title={t('common.delete')} description={locale === 'zh' ? '已发布的包和 Agent 引用会保留。' : 'Published packages and Agent references are retained.'}
          action={t('common.delete')} onConfirm={() => remove.mutate(skill.id)}><Button size="sm" variant="ghost">{t('common.delete')}</Button></Confirm>
      </>}
    </div>
    {(remove.isError || download.isError) && <ErrorState error={remove.error ?? download.error} />}
    {history && (versions.isPending ? <Loading /> : versions.isError ? <ErrorState error={versions.error} />
      : <ul className="divide-y">{versions.data.map(version => <li key={version.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
        <span>v{version.version} · {version.size_bytes.toLocaleString(locale)} B</span>
        <Button variant="ghost" size="sm" onClick={() => download.mutate(version)}>{locale === 'zh' ? '下载 ZIP' : 'Download ZIP'}</Button>
      </li>)}</ul>)}
  </div>;
}

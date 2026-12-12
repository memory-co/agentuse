import { useState } from 'react';
import { LockKeyhole, Users, X } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { ErrorState, Loading } from '@/components/Shared';
import { useT } from '@/lib/i18n';
import { canUseInNamespace, useResourceAccess, type AccessInfo, type Grant, type ResourceKind } from '@/services/permissions';

type Role = Grant['role'];
type Props = {
  kind: ResourceKind;
  names: Map<string, string>;
  owner: string;
} & ({ resource: AccessInfo & { id: string }; value?: never; onChange?: never }
  | { resource?: never; value: Grant[]; onChange: (value: Grant[]) => void });

export function AccessLabel({ resource }: { resource: AccessInfo }) {
  const t = useT();
  return t(canUseInNamespace(resource) ? 'access.namespaceUse' : resource.shared ? 'access.shared' : 'access.private');
}

export function RoleLabel({ resource }: { resource: AccessInfo }) {
  const t = useT();
  return resource.access_role ? t(`access.${resource.access_role}`) : <AccessLabel resource={resource} />;
}

export function ResourceAccess(props: Props) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const shared = props.resource ? props.resource.shared : !!props.value.length;
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger render={<Button type="button" variant="outline" size="sm" />}>
      {shared ? <Users /> : <LockKeyhole />}
      {props.resource ? <AccessLabel resource={props.resource} />
        : props.value.some(g => g.subject.kind === 'NamespaceMembers' && g.role !== 'viewer')
          ? t('access.namespaceUse') : t(shared ? 'access.shared' : 'access.private')}
    </DialogTrigger>
    {open && <AccessDialog {...props} close={() => setOpen(false)} />}
  </Dialog>;
}

const selectStyle = 'min-w-0 rounded-md border bg-background px-2 py-1.5 text-sm focus-visible:ring-2 focus-visible:ring-ring/50';

function AccessDialog({ kind, owner, names, resource, value, onChange, close }: Props & { close: () => void }) {
  const t = useT();
  const { query, save } = useResourceAccess(kind, resource?.id);
  const [draft, setDraft] = useState<Grant[]>();
  const grants = draft ?? value ?? query.data?.access;
  const members = grants?.filter(g => g.subject.kind === 'User') ?? [];
  const everyone = grants?.find(g => g.subject.kind === 'NamespaceMembers');
  const available = [...names].filter(([id]) => id !== owner && !members.some(g => g.subject.name === id));
  const person = (id: string) => {
    const name = names.get(id);
    if (!name || name === id) return id;
    return id.length > 24 && ![...names].some(([key, value]) => key !== id && value === name) ? name : `${name} (@${id})`;
  };
  function update(subject: Grant['subject'], role?: Role) {
    const next = (grants ?? []).filter(g => g.subject.kind !== subject.kind || g.subject.name !== subject.name);
    if (role) next.push({ subject, role });
    setDraft(next);
  }
  const roles = (['viewer', 'user', 'editor'] as const).map(role => <option key={role} value={role}>{t(`access.${role}`)}</option>);
  return <DialogContent className="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-lg">
    <DialogHeader>
      <DialogTitle>{t(kind === 'devices' ? 'devices.infoAccess' : 'access.title')}</DialogTitle>
      <DialogDescription>{t(`access.${kind}`)}</DialogDescription>
    </DialogHeader>
    {resource && query.isPending && <Loading />}
    {query.isError && <ErrorState error={query.error} />}
    {grants && <fieldset disabled={save.isPending} className="flex min-w-0 flex-col gap-3 text-sm">
      <div className="flex items-center justify-between gap-3">
        <span className="truncate font-medium" title={owner}>{person(owner)}</span>
        <span className="shrink-0 text-muted-foreground">{t('access.owner')}</span>
      </div>
      <label className="flex items-center justify-between gap-2 border-y py-3">
        <span className="flex items-center gap-2"><Users className="size-4 shrink-0" />{t('access.namespace')}</span>
        <select className={selectStyle} value={everyone?.role ?? ''} onChange={e => update({ kind: 'NamespaceMembers' }, (e.target.value || undefined) as Role | undefined)}>
          <option value="">{t('access.none')}</option>{roles}
        </select>
      </label>
      {available.length > 0 && <select className={selectStyle} value="" aria-label={t('access.add')}
        onChange={e => update({ kind: 'User', name: e.target.value }, 'viewer')}>
        <option value="" disabled>{t('access.add')}</option>
        {available.map(([id]) => <option key={id} value={id}>{person(id)}</option>)}
      </select>}
      {members.map(({ subject, role }) => {
        const label = person(subject.name!);
        return <div key={subject.name} className="flex items-center gap-2">
          <span className="min-w-0 flex-1 truncate" title={subject.name}>{label}</span>
          <select className={selectStyle} aria-label={label} value={role}
            onChange={e => setDraft(grants.map(g => g.subject === subject ? { subject, role: e.target.value as Role } : g))}>
            {roles}
          </select>
          <Button variant="ghost" size="icon-sm" type="button" aria-label={t('access.remove', { name: label })} onClick={() => update(subject)}><X /></Button>
        </div>;
      })}
      {everyone && members.length > 0 && <p className="text-xs text-muted-foreground">{t('access.highest')}</p>}
    </fieldset>}
    {save.isError && <ErrorState error={save.error} />}
    <DialogFooter>
      <Button type="button" variant="outline" disabled={save.isPending} onClick={close}>{t('common.cancel')}</Button>
      <Button type="button" disabled={!draft || save.isPending} onClick={() => {
        if (!draft) return;
        if (onChange) {
          onChange(draft);
          close();
        } else save.mutate(draft, { onSuccess: close });
      }}>{t(resource ? 'common.save' : 'common.ok')}</Button>
    </DialogFooter>
  </DialogContent>;
}

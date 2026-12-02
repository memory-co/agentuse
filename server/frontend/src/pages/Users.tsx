import { useWorkspaceID } from '@/lib/workspace';
import { useRenameWorkspace, useWorkspaces } from '@/services/workspaces';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { CopyBlock, ErrorState, Loading } from '@/components/Shared';
import { useChangeWorkspaceMember, useCreateUser, useUsers } from '@/services/users';
import type { Role, User } from '@/lib/types';
import { fmtTime } from '@/lib/utils';
import { useT } from '@/lib/i18n';

export function Users({ me }: { me: User }) {
  const t = useT();
  const users = useUsers();
  const [form, setForm] = useState({ id: '', name: '', role: 'user' as Role });
  const add = useCreateUser();
  const workspace = useWorkspaceID();
  const current = useWorkspaces().data?.find(item => item.workspace_id === workspace);
  const change = useChangeWorkspaceMember(workspace);
  const rename = useRenameWorkspace(workspace);
  const [name, setName] = useState('');
  const [existingID, setExistingID] = useState('');
  const [removeID, setRemoveID] = useState('');
  const roleNames = { user: t('common.normalUser'), admin: t('common.admin') };
  return <div className="grid grid-cols-1 gap-4">
    <Card>
      <CardHeader><CardTitle className="text-base">{current?.name ?? t('workspace.name')}</CardTitle></CardHeader>
      <CardContent className="grid gap-3">
        <form className="flex flex-wrap gap-2" onSubmit={event => {
          event.preventDefault();
          rename.mutate(name.trim(), { onSuccess: () => setName('') });
        }}>
          <Input className="w-auto flex-1" value={name} onChange={event => setName(event.target.value)} aria-label={t('workspace.name')} placeholder={current?.name} maxLength={191} />
          <Button type="submit" variant="outline" disabled={rename.isPending || !name.trim()}>{t('workspace.rename')}</Button>
        </form>
        {rename.isError && <ErrorState error={rename.error} />}
      </CardContent>
    </Card>
    <Card>
      <CardHeader><CardTitle className="text-base">{t('users.newTitle')}</CardTitle></CardHeader>
      <CardContent className="grid gap-3">
        <form className="flex flex-wrap gap-2" onSubmit={e => { e.preventDefault(); add.mutate(form, { onSuccess: () => setForm(current => ({ ...current, id: '', name: '' })) }); }}>
          <Input className="min-w-64 flex-1" placeholder={t('users.idPlaceholder')} value={form.id} onChange={e => setForm({ ...form, id: e.target.value })} />
          <Input className="w-40" placeholder={t('users.namePlaceholder')} value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} />
          <Select value={form.role} items={{ user: t('common.normalUser'), admin: t('common.admin') }} onValueChange={role => { if (role) setForm({ ...form, role }); }}>
            <SelectTrigger className="w-32"><SelectValue /></SelectTrigger>
            <SelectContent alignItemWithTrigger={false}><SelectItem value="user">{t('common.normalUser')}</SelectItem><SelectItem value="admin">{t('common.admin')}</SelectItem></SelectContent>
          </Select>
          <Button type="submit" disabled={add.isPending}>{t('common.create')}</Button>
        </form>
        {add.data && <div className="grid gap-2">
          <p className="text-sm">{t('users.created1')}<b>{add.data.user.name}</b>{t('users.created2')}</p>
          <CopyBlock text={add.data.login_url} />
        </div>}
      </CardContent>
    </Card>
    <Card>
      <CardHeader><CardTitle className="text-base">{t('workspace.members')}</CardTitle></CardHeader>
      <CardContent className="grid gap-3">
        <form className="flex flex-wrap gap-2" onSubmit={event => {
          event.preventDefault();
          change.mutate({ id: existingID.trim(), role: 'user' }, { onSuccess: () => setExistingID('') });
        }}>
          <Input className="w-auto flex-1" value={existingID} onChange={event => setExistingID(event.target.value)} aria-label={t('workspace.accountID')} placeholder={t('workspace.accountID')} />
          <Button type="submit" variant="outline" disabled={change.isPending || !existingID.trim()}>{t('workspace.addMember')}</Button>
        </form>
        {change.isError && <ErrorState error={change.error} />}
        {users.isPending ? <Loading /> : users.isError ? <ErrorState error={users.error} /> : <Table>
          <TableHeader><TableRow><TableHead>{t('users.name')}</TableHead><TableHead>{t('users.role')}</TableHead><TableHead>id</TableHead><TableHead>{t('users.createdAt')}</TableHead><TableHead /></TableRow></TableHeader>
          <TableBody>{users.data.map(u => <TableRow key={u.id}>
            <TableCell>{u.name}</TableCell>
            <TableCell>{u.id === me.id ? roleNames[u.role] :
              <Select value={u.role} items={roleNames} disabled={change.isPending}
                onValueChange={role => { if (role && role !== u.role) change.mutate({ id: u.id, role }); }}>
                <SelectTrigger size="sm" aria-label={t('users.role')}><SelectValue /></SelectTrigger>
                <SelectContent><SelectItem value="user">{roleNames.user}</SelectItem><SelectItem value="admin">{roleNames.admin}</SelectItem></SelectContent>
              </Select>}
            </TableCell>
            <TableCell className="font-mono text-xs text-muted-foreground">{u.id}</TableCell>
            <TableCell className="text-xs text-muted-foreground">{fmtTime(u.created_at)}</TableCell>
            <TableCell>{u.id !== me.id && (removeID === u.id
              ? <div className="flex gap-1">
                <Button size="sm" variant="destructive" disabled={change.isPending}
                  onClick={() => change.mutate({ id: u.id }, { onSuccess: () => setRemoveID('') })}>{t('workspace.removeMember')}</Button>
                <Button size="sm" variant="ghost" onClick={() => setRemoveID('')}>{t('common.cancel')}</Button>
              </div>
              : <Button size="sm" variant="ghost" onClick={() => setRemoveID(u.id)}>{t('workspace.removeMember')}</Button>)}</TableCell>
          </TableRow>)}</TableBody>
        </Table>}
      </CardContent>
    </Card>
  </div>;
}

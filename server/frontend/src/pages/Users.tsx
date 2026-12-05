import { useState } from 'react';
import { Plus, Search, Shield, UserRound, UserRoundMinus } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Confirm, CopyBlock, ErrorState, Loading } from '@/components/Shared';
import { useChangeWorkspaceMember, useCreateUser, useUsers } from '@/services/users';
import type { Role, User } from '@/lib/types';
import { useWorkspaceID } from '@/lib/workspace';
import { useLocale, useT } from '@/lib/i18n';

export function Users({ me }: { me: User }) {
  const t = useT();
  const locale = useLocale();
  const users = useUsers();
  const change = useChangeWorkspaceMember(useWorkspaceID());
  const [search, setSearch] = useState('');
  const query = search.trim().toLowerCase();
  const members = users.data ?? [];
  const filtered = members.filter(member => member.name.toLowerCase().includes(query) || member.id.toLowerCase().includes(query));
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' });
  return <section className="grid gap-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h1 className="text-lg font-semibold tracking-tight">{t('workspace.members')}</h1>
      <AddMember />
    </div>
    <div className="flex flex-wrap items-center justify-between gap-2">
      <span className="text-xs font-medium tabular-nums text-muted-foreground">{t('users.memberCount', { count: filtered.length })}</span>
      <div className="relative w-full sm:w-64">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input type="search" className="pl-8" value={search} onChange={event => setSearch(event.target.value)}
          aria-label={t('users.searchMembers')} placeholder={t('users.searchMembers')} />
      </div>
    </div>
    {change.isError && <ErrorState error={change.error} />}
    {users.isPending ? <Loading /> : users.isError ? <ErrorState error={users.error} /> : <div className="overflow-hidden rounded-xl border">
      <Table className="workspace-table">
        <TableHeader><TableRow>
          <TableHead>{t('users.name')}</TableHead>
          <TableHead className="hidden sm:table-cell">{t('users.createdAt')}</TableHead>
          <TableHead>{t('users.role')}</TableHead>
          <TableHead><span className="sr-only">{t('workspace.removeMember')}</span></TableHead>
        </TableRow></TableHeader>
        <TableBody>{filtered.length === 0 ? <TableRow><TableCell colSpan={4} className="h-20 text-center text-muted-foreground">{t('users.noMembers')}</TableCell></TableRow>
          : filtered.map(member => {
            const self = member.id === me.id;
            const RoleIcon = member.role === 'admin' ? Shield : UserRound;
            const joined = new Date(member.created_at * 1000);
            return <TableRow key={member.id}>
              <TableCell className="min-w-0 whitespace-normal">
                <div className="flex items-center gap-2.5">
                  <span aria-hidden="true" className="grid size-8 shrink-0 place-items-center rounded-full bg-muted text-xs font-semibold text-muted-foreground">{Array.from(member.name || member.id)[0]?.toUpperCase()}</span>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-x-1.5"><span className="break-all font-medium">{member.name || member.id}</span>{self && <span className="text-xs text-muted-foreground">{t('users.you')}</span>}</div>
                    {member.id !== member.name && <div className="text-xs break-all text-muted-foreground">{member.id}</div>}
                  </div>
                </div>
              </TableCell>
              <TableCell className="hidden text-xs text-muted-foreground sm:table-cell"><time dateTime={joined.toISOString()}>{date.format(joined)}</time></TableCell>
              <TableCell className="w-28">{self
                ? <span className="inline-flex items-center gap-1.5 text-xs"><RoleIcon className="size-3.5 text-muted-foreground" />{t(member.role === 'admin' ? 'common.admin' : 'common.normalUser')}</span>
                : <MemberRole value={member.role} disabled={change.isPending}
                  onChange={role => { if (role !== member.role) change.mutate({ id: member.id, role }); }} />}</TableCell>
              <TableCell className="w-10 text-right">{!self && <Confirm title={t('workspace.removeMember')} description={member.name || member.id} action={t('workspace.removeMember')}
                onConfirm={() => change.mutate({ id: member.id })}>
                <Button size="icon-xs" variant="ghost" disabled={change.isPending} aria-label={t('workspace.removeMember')} title={t('workspace.removeMember')}><UserRoundMinus /></Button>
              </Confirm>}</TableCell>
            </TableRow>;
          })}</TableBody>
      </Table>
    </div>}
  </section>;
}

function MemberRole({ value, onChange, disabled }: { value: Role; onChange: (value: Role) => void; disabled?: boolean }) {
  const t = useT();
  const roles = { user: t('common.normalUser'), admin: t('common.admin') };
  return <Select value={value} items={roles} disabled={disabled} onValueChange={role => { if (role) onChange(role); }}>
    <SelectTrigger size="sm" aria-label={t('users.role')}><SelectValue /></SelectTrigger>
    <SelectContent><SelectItem value="user">{roles.user}</SelectItem><SelectItem value="admin">{roles.admin}</SelectItem></SelectContent>
  </Select>;
}

function AddMember() {
  const t = useT();
  const add = useCreateUser();
  const change = useChangeWorkspaceMember(useWorkspaceID());
  const [open, setOpen] = useState(false);
  const [existingID, setExistingID] = useState('');
  const [form, setForm] = useState({ id: '', name: '', role: 'user' as Role });
  return <Dialog open={open} onOpenChange={next => {
    setOpen(next);
    if (!next) { add.reset(); change.reset(); }
  }}>
    <DialogTrigger render={<Button size="sm" />}><Plus />{t('workspace.addMember')}</DialogTrigger>
    <DialogContent className="sm:max-w-md">
      <DialogHeader><DialogTitle>{t('workspace.addMember')}</DialogTitle></DialogHeader>
      <Tabs defaultValue="existing">
        <TabsList>
          <TabsTrigger value="existing">{t('users.existingAccount')}</TabsTrigger>
          <TabsTrigger value="new">{t('users.newTitle')}</TabsTrigger>
        </TabsList>
        <TabsContent value="existing">
          <form className="grid gap-3 pt-2" onSubmit={event => {
            event.preventDefault();
            change.mutate({ id: existingID.trim(), role: 'user' }, { onSuccess: () => { setExistingID(''); setOpen(false); } });
          }}>
            <label className="grid gap-1.5">{t('workspace.accountID')}<Input value={existingID} required onChange={event => setExistingID(event.target.value)} /></label>
            {change.isError && <ErrorState error={change.error} />}
            <Button type="submit" className="justify-self-end" disabled={change.isPending || !existingID.trim()}>{t('workspace.addMember')}</Button>
          </form>
        </TabsContent>
        <TabsContent value="new">
          {add.data ? <div className="grid gap-2 pt-2">
            <p>{t('users.created1')}<strong>{add.data.user.name}</strong>{t('users.created2')}</p>
            <CopyBlock text={add.data.login_url} />
          </div> : <form className="grid gap-3 pt-2" onSubmit={event => {
            event.preventDefault();
            add.mutate(form, { onSuccess: () => setForm({ id: '', name: '', role: 'user' }) });
          }}>
            <Input aria-label={t('users.namePlaceholder')} placeholder={t('users.namePlaceholder')} value={form.name} required onChange={event => setForm({ ...form, name: event.target.value })} />
            <Input aria-label={t('users.idPlaceholder')} placeholder={t('users.idPlaceholder')} value={form.id} onChange={event => setForm({ ...form, id: event.target.value })} />
            <div className="flex justify-between gap-2">
              <MemberRole value={form.role} onChange={role => setForm({ ...form, role })} />
              <Button type="submit" disabled={add.isPending || !form.name.trim()}>{t('common.create')}</Button>
            </div>
            {add.isError && <ErrorState error={add.error} />}
          </form>}
        </TabsContent>
      </Tabs>
    </DialogContent>
  </Dialog>;
}

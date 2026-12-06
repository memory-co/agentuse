import { useState } from 'react';
import { Languages, LoaderCircle } from 'lucide-react';
import { ApiError } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { ErrorState } from '@/components/Shared';
import { getLocale, setLocale, useT } from '@/lib/i18n';
import { navigate } from '@/lib/workspace';
import { useEmailLogin, useLogin } from '@/services/session';

export function Login() {
  const t = useT();
  const [legacy, setLegacy] = useState(false);
  const [changing, setChanging] = useState(false);
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const invalidLink = new URLSearchParams(location.search).get('login') === 'invalid';
  const onLogin = () => { if (invalidLink) navigate(location.pathname, { replace: true }); };
  const emailLogin = useEmailLogin(onLogin, () => setChanging(true));
  const tokenLogin = useLogin(onLogin);
  const login = legacy ? tokenLogin : emailLogin;
  const mismatch = changing && !!confirmPassword && confirmPassword !== newPassword;
  const ready = !!password && (legacy || !!email.trim()) && !login.isPending
    && (!changing || (!!newPassword && newPassword === confirmPassword));
  const error = login.error;
  const localizedError = error instanceof ApiError && !legacy
    ? error.status === 401 ? t('login.incorrect') : error.status === 429 ? t('login.tryAgain')
      : error.status === 400 && changing ? t('login.passwordRules') : undefined
    : undefined;

  function reset(nextLegacy: boolean) {
    setLegacy(nextLegacy);
    setChanging(false);
    setPassword('');
    setNewPassword('');
    setConfirmPassword('');
    emailLogin.reset();
    tokenLogin.reset();
  }

  return <div className="relative flex min-h-dvh items-center justify-center bg-muted/40 p-4">
    <Button variant="ghost" size="sm" className="absolute right-4 top-4" onClick={() => setLocale(getLocale() === 'zh' ? 'en' : 'zh')}><Languages />{t('nav.language')}</Button>
    <Card className="w-full max-w-sm">
      <CardHeader>
        <img src="/agentuse-mark.png" alt="" width={40} height={40} className="mb-2 size-10 rounded-lg grayscale" />
        <CardTitle role="heading" aria-level={1} className="text-xl">{t(changing ? 'login.choosePassword' : 'login.title')}</CardTitle>
        <CardDescription>{t(changing ? 'login.firstSignIn' : legacy ? 'login.legacyText' : 'login.text')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form className="grid gap-4" onSubmit={e => {
          e.preventDefault();
          if (!ready) return;
          if (legacy) tokenLogin.mutate(password);
          else emailLogin.mutate({ email: email.trim(), password, new_password: changing ? newPassword : undefined });
        }}>
          {!legacy && <div className="grid gap-2">
            <Label htmlFor="login-email">{t('login.email')}</Label>
            <Input id="login-email" name="email" type="email" value={email} onChange={e => setEmail(e.target.value)}
              autoComplete="username" autoFocus={!changing} required maxLength={254} readOnly={changing || login.isPending} />
          </div>}
          {changing ? <>
            <div className="grid gap-2">
              <Label htmlFor="new-password">{t('login.newPassword')}</Label>
              <Input id="new-password" name="new-password" type="password" value={newPassword} onChange={e => setNewPassword(e.target.value)}
                autoComplete="new-password" minLength={8} aria-describedby="password-rules" required autoFocus />
              <p id="password-rules" className="text-xs text-muted-foreground">{t('login.passwordRules')}</p>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="confirm-password">{t('login.confirm')}</Label>
              <Input id="confirm-password" type="password" value={confirmPassword} onChange={e => setConfirmPassword(e.target.value)}
                autoComplete="new-password" aria-invalid={mismatch} required />
              {mismatch && <p className="text-sm text-destructive">{t('login.mismatch')}</p>}
            </div>
          </> : <div className="grid gap-2">
            <Label htmlFor="login-password">{t(legacy ? 'login.token' : 'login.password')}</Label>
            <Input id="login-password" name="password" type="password" value={password} onChange={e => setPassword(e.target.value)}
              autoComplete="current-password" autoFocus={legacy} required readOnly={login.isPending} />
          </div>}
          {localizedError ? <p role="alert" className="text-sm text-destructive">{localizedError}</p>
            : error ? <ErrorState error={error} />
              : invalidLink && !changing && <p className="text-sm text-destructive">{t('login.invalidLink')}</p>}
          <Button type="submit" className="w-full" disabled={!ready}>{login.isPending && <LoaderCircle className="animate-spin" />}{t(changing ? 'login.saveAndSignIn' : 'login.submit')}</Button>
          <Button type="button" variant="link" disabled={login.isPending} onClick={() => reset(!legacy && !changing)}>
            {t(legacy || changing ? 'login.backToEmail' : 'login.legacy')}
          </Button>
        </form>
      </CardContent>
    </Card>
  </div>;
}

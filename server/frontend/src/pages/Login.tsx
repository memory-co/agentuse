import { LoadingBars } from '@/components/PaneLoading';
import { useEffect, useRef, useState } from 'react';
import { Languages } from 'lucide-react';
import { ApiError } from '@/api/client';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { ErrorState } from '@/components/Shared';
import { getLocale, setLocale, useT } from '@/lib/i18n';
import { useEmailLogin, type LoginActivation } from '@/services/session';

export function Login({ activation, onSignedIn, onBack }: {
  activation?: LoginActivation; onSignedIn?: () => void; onBack?: () => void;
}) {
  const t = useT();
  const [changing, setChanging] = useState(false);
  const [email, setEmail] = useState(activation?.email ?? '');
  const [password, setPassword] = useState(activation?.password ?? '');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const login = useEmailLogin(() => setChanging(true), onSignedIn);
  const checkedLink = useRef<LoginActivation>();
  const verify = login.mutate;
  useEffect(() => {
    if (!activation || checkedLink.current === activation) return;
    checkedLink.current = activation;
    setChanging(false);
    setEmail(activation.email);
    setPassword(activation.password);
    setNewPassword('');
    setConfirmPassword('');
    verify(activation, { onError: () => setPassword('') });
  }, [activation, verify]);
  const setup = activation?.setup === true;
  const mismatch = changing && !!confirmPassword && confirmPassword !== newPassword;
  const ready = !!password && !!email.trim() && !login.isPending
    && (!changing || (!!newPassword && newPassword === confirmPassword));
  const error = login.error;
  const localizedError = error instanceof ApiError
    ? error.status === 401 ? t('login.incorrect') : error.status === 429 ? t('login.tryAgain')
      : error.status === 400 && changing && !setup ? t('login.passwordRules') : undefined
    : undefined;

  function reset() {
    setChanging(false);
    setPassword('');
    setNewPassword('');
    setConfirmPassword('');
    login.reset();
    onBack?.();
  }

  return <div className="relative flex min-h-dvh items-center justify-center bg-muted/40 p-4">
    <Button variant="ghost" size="sm" className="absolute right-4 top-4" onClick={() => setLocale(getLocale() === 'zh' ? 'en' : 'zh')}><Languages />{t('nav.language')}</Button>
    <Card className="w-full max-w-sm">
      <CardHeader>
        <img src="/agentuse-mark.png" alt="" width={40} height={40} className="mb-2 size-10 rounded-lg grayscale" />
        <CardTitle role="heading" aria-level={1} className="text-xl">{t(changing ? 'login.choosePassword' : 'login.title')}</CardTitle>
        <CardDescription>{t(changing ? setup ? 'login.initialAdminSetup' : 'login.firstSignIn' : 'login.text')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form className="grid gap-4" onSubmit={e => {
          e.preventDefault();
          if (!ready) return;
          login.mutate({ email: email.trim(), password, new_password: changing ? newPassword : undefined, setup: setup || undefined });
        }}>
          <div className="grid gap-2">
            <Label htmlFor="login-email">{t('login.email')}</Label>
            <Input id="login-email" name="email" type="email" value={email} onChange={e => setEmail(e.target.value)}
              autoComplete="username" autoFocus={!changing || setup} required maxLength={254} readOnly={(changing && !setup) || login.isPending} />
          </div>
          {changing ? <>
            <div className="grid gap-2">
              <Label htmlFor="new-password">{t('login.newPassword')}</Label>
              <Input id="new-password" name="new-password" type="password" value={newPassword} onChange={e => setNewPassword(e.target.value)}
                autoComplete="new-password" minLength={8} aria-describedby="password-rules" required autoFocus={!setup} />
              <p id="password-rules" className="text-xs text-muted-foreground">{t('login.passwordRules')}</p>
            </div>
            <div className="grid gap-2">
              <Label htmlFor="confirm-password">{t('login.confirm')}</Label>
              <Input id="confirm-password" type="password" value={confirmPassword} onChange={e => setConfirmPassword(e.target.value)}
                autoComplete="new-password" aria-invalid={mismatch} required />
              {mismatch && <p className="text-sm text-destructive">{t('login.mismatch')}</p>}
            </div>
          </> : <div className="grid gap-2">
            <Label htmlFor="login-password">{t('login.password')}</Label>
            <Input id="login-password" name="password" type="password" value={password} onChange={e => setPassword(e.target.value)}
              autoComplete="current-password" required readOnly={login.isPending} />
          </div>}
          {localizedError ? <p role="alert" className="text-sm text-destructive">{localizedError}</p>
            : error && <ErrorState error={error} />}
          <Button type="submit" className="w-full" disabled={!ready}>{login.isPending && <LoadingBars />}{t(changing ? 'login.saveAndSignIn' : 'login.submit')}</Button>
          {changing && <Button type="button" variant="link" disabled={login.isPending} onClick={reset}>
            {t('login.backToEmail')}
          </Button>}
        </form>
      </CardContent>
    </Card>
  </div>;
}

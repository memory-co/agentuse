import { Menu } from '@base-ui/react/menu';
import { Check, ChevronRight, Globe } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { locales, setLocale, useLocale, useT, type Locale } from '@/lib/i18n';

export function ProfileLanguageMenu() {
  const t = useT();
  const locale = useLocale();
  const current = locales.find(language => language.value === locale);
  return <Menu.Root modal={false}>
    <Menu.Trigger openOnHover delay={150} closeDelay={120} aria-label={t('profile.language')}
      render={<Button size="sm" variant="ghost" className="h-8 w-full justify-start gap-2 rounded-md px-2.5 data-[popup-open]:bg-accent" />}>
      <Globe className="text-muted-foreground" />
      <span>{t('profile.language')}</span>
      <span className="ml-auto text-xs text-muted-foreground">{current?.label}</span>
      <ChevronRight className="text-muted-foreground" />
    </Menu.Trigger>
    <Menu.Portal>
      <Menu.Positioner side="right" align="start" sideOffset={9} collisionPadding={8}
        collisionAvoidance={{ side: 'flip', align: 'shift', fallbackAxisSide: 'start' }} className="isolate z-[60]">
        <Menu.Popup aria-label={t('profile.language')}
          className="min-w-36 origin-(--transform-origin) rounded-lg border bg-popover p-1 text-sm text-popover-foreground shadow-(--floating-shadow) outline-none">
          <Menu.RadioGroup value={locale} onValueChange={(value: Locale) => setLocale(value)}>
            {locales.map(language => <Menu.RadioItem key={language.value} value={language.value} closeOnClick
              lang={language.value === 'zh' ? 'zh-CN' : language.value}
              className="flex min-h-8 cursor-default items-center justify-between gap-5 rounded-md px-2.5 py-1.5 outline-none select-none data-[highlighted]:bg-accent">
              <span>{language.label}</span>
              <Menu.RadioItemIndicator className="flex items-center text-muted-foreground"><Check className="size-3.5" /></Menu.RadioItemIndicator>
            </Menu.RadioItem>)}
          </Menu.RadioGroup>
        </Menu.Popup>
      </Menu.Positioner>
    </Menu.Portal>
  </Menu.Root>;
}

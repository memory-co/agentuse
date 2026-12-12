import Picker from '@emoji-mart/react';
import data from '@emoji-mart/data';
import zh from '@emoji-mart/data/i18n/zh.json';
import { useLocale } from '@/lib/i18n';

// Keep the picker and its offline data out of the initial application bundle.
export default function AvatarEmojis({ onSelect }: { onSelect: (value: string) => void }) {
  const locale = useLocale();
  return <Picker data={data} locale={locale} i18n={locale === 'zh' ? zh : undefined}
    theme={document.documentElement.classList.contains('dark') ? 'dark' : 'light'}
    dynamicWidth emojiButtonSize={35} emojiSize={22} previewPosition="none"
    onEmojiSelect={({ native }: { native: string }) => onSelect(native)} />;
}

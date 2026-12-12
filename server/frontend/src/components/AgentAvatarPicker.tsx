import { lazy, Suspense, useRef, useState } from 'react';
import { Camera, ImagePlus } from 'lucide-react';
import { AgentAvatar, avatarPrefix } from '@/components/AgentAvatar';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useT } from '@/lib/i18n';

const AvatarEmojis = lazy(() => import('./AvatarEmojis'));
const photoTypes = ['image/jpeg', 'image/png', 'image/webp'];

// Only send a small, square thumbnail. Re-encoding also drops photo metadata.
async function thumbnail(file: File) {
  if (!photoTypes.includes(file.type) || file.size > 10 * 1024 * 1024) throw new Error('Invalid photo');
  const image = await createImageBitmap(file);
  try {
    const canvas = document.createElement('canvas');
    const side = Math.min(image.width, image.height);
    const size = canvas.width = canvas.height = Math.min(128, side);
    const ctx = canvas.getContext('2d');
    if (!ctx || !size) throw new Error('Cannot resize photo');
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, size, size);
    ctx.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, size, size);
    for (const quality of [0.86, 0.72, 0.55]) {
      const url = canvas.toDataURL('image/jpeg', quality);
      if (url.startsWith(avatarPrefix) && url.length <= avatarPrefix.length + 16384) return url;
    }
    throw new Error('Thumbnail too large');
  } finally {
    image.close();
  }
}

export function AgentAvatarPicker({ value, onChange, onBusy }: {
  value: string; onChange: (avatar: string) => void; onBusy: (busy: boolean) => void;
}) {
  const t = useT();
  const fileInput = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState(false);

  function select(avatar: string) {
    setError(false);
    setOpen(false);
    onChange(avatar);
  }

  async function upload(file: File) {
    setOpen(false);
    onBusy(true);
    try {
      select(await thumbnail(file));
    } catch {
      setError(true);
    } finally {
      onBusy(false);
    }
  }

  return <div className="flex items-center justify-between gap-3">
    <span>{t('agents.avatar')}</span>
    {error && <span role="alert" className="text-destructive">{t('agents.invalidPhoto')}</span>}
    <input hidden type="file" accept={photoTypes.join(',')} ref={fileInput} onChange={event => {
      const file = event.currentTarget.files?.[0];
      event.currentTarget.value = '';
      if (file) void upload(file);
    }} />
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger type="button" aria-label={t('agents.changeAvatar')}
        className="relative flex rounded-full ring-1 ring-border hover:ring-ring focus-visible:ring-2 focus-visible:ring-ring">
        <AgentAvatar avatar={value} size={48} />
        <span className="absolute -right-0.5 -bottom-0.5 rounded-full border bg-background p-1"><Camera className="size-3.5" /></span>
      </PopoverTrigger>
      <PopoverContent align="end" className="max-h-[var(--available-height)] w-[min(22rem,calc(100vw-2rem))] gap-0 overflow-auto p-0">
        <div className="flex items-center justify-between gap-2 border-b p-2">
          <Button type="button" variant="ghost" size="sm" onClick={() => fileInput.current?.click()}><ImagePlus />{t('agents.uploadPhoto')}</Button>
          {value && <Button type="button" variant="ghost" size="sm" onClick={() => select('')}>{t('agents.removeAvatar')}</Button>}
        </div>
        <Suspense fallback={<p className="p-4 text-muted-foreground">{t('common.loading')}</p>}>
          <AvatarEmojis onSelect={select} />
        </Suspense>
      </PopoverContent>
    </Popover>
  </div>;
}

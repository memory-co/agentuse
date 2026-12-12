import { Bot } from 'lucide-react';

export const avatarPrefix = 'data:image/jpeg;base64,';

export function AgentAvatar({ avatar, size = 24 }: { avatar?: string; size?: number }) {
  return <span aria-hidden="true" className="inline-grid shrink-0 place-items-center overflow-hidden rounded-full bg-muted leading-none text-foreground"
    style={{ width: size, height: size, fontSize: Math.round(size * 0.63) }}>
    {!avatar ? <Bot size={Math.round(size * 0.6)} />
      : avatar.startsWith(avatarPrefix) ? <img alt="" className="size-full object-cover" src={avatar} /> : avatar}
  </span>;
}

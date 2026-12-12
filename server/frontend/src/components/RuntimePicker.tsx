import { useState } from 'react';
import { Check, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useT } from '@/lib/i18n';
import type { Device } from '@/lib/types';
import { cn } from '@/lib/utils';

type Harness = Device['harnesses'][number];
type Runtime = { device_id: string; harness: string };
export type RuntimeOptions = { devices?: Device[]; names: Map<string, string>; userID: string };

const selectable = (cli: Harness) => cli.available && cli.enabled;
// Match adapterarchive.Name: the Client reports the claudecode adapter as "claude".
const adapterID = (id: string) => id === 'claude' ? 'claudecode' : id;
const displayNames = new Map([
  ['agy', 'Antigravity'], ['claudecode', 'Claude Code'], ['codex', 'Codex'], ['pi', 'Pi'],
]);
const cliName = (id: string) => displayNames.get(adapterID(id)) ?? id;
const icons = import.meta.glob<string>('../../../../harnessctl/harness/*/icon.svg', {
  eager: true, query: '?url', import: 'default',
});

function CliIcon({ id }: { id: string }) {
  const src = icons[`../../../../harnessctl/harness/${adapterID(id)}/icon.svg`];
  return <span aria-hidden="true" title={cliName(id)} className="inline-grid size-[1.15em] shrink-0 place-items-center">
    {src ? <img src={src} alt="" className="size-full object-contain" />
      : <span className="grid size-full place-items-center rounded-[3px] bg-secondary font-mono text-[0.8em] leading-none font-semibold uppercase">{Array.from(id)[0]}</span>}
  </span>;
}

// Keep the distinguishing suffix of generated hostnames visible, even on phones.
function DeviceName({ name }: { name: string }) {
  const characters = Array.from(name);
  return <span title={name} className="flex min-w-0">
    <span className="truncate">{characters.slice(0, -6).join('')}</span><span className="shrink-0">{characters.slice(-6).join('')}</span>
  </span>;
}

function OnlineCount({ device }: { device: Device }) {
  const t = useT();
  const online = device.status === 'online' ? device.harnesses.filter(selectable).length : 0;
  return <span className="shrink-0 text-xs font-normal text-muted-foreground tabular-nums">
    {online}/{device.harnesses.length} {t('devices.status.online')}
  </span>;
}

function StatusDot({ online, label }: { online: boolean; label: string }) {
  return <span role="img" aria-label={label} title={label} className={cn('size-1.5 shrink-0 rounded-full', online ? 'bg-green-600' : 'bg-muted-foreground/45')} />;
}

const rowStyle = 'flex w-full items-center gap-2 rounded-md px-2 py-2 text-left hover:bg-muted focus-visible:bg-muted focus-visible:outline-none disabled:cursor-not-allowed disabled:text-muted-foreground';

export function RuntimePicker({ options, value, label, onChange }: {
  options: RuntimeOptions; value: Runtime; label: string; onChange: (runtime: Runtime) => void;
}) {
  const t = useT();
  const { devices, names, userID } = options;
  const [side, setSide] = useState<'top' | 'bottom' | null>(null);
  const [scope, setScope] = useState('all');
  const [deviceID, setDeviceID] = useState('');
  const selected = devices?.find(d => d.id === value.device_id);
  const device = devices?.find(d => d.id === deviceID);
  const stale = !!value.device_id && !!devices && !selected?.harnesses.some(h => h.harness === value.harness && selectable(h));
  const online = !stale && selected?.status === 'online';
  const status = stale ? t('agents.unavailableHint') : t(online ? 'devices.status.online' : 'devices.status.offline');
  const title = value.device_id ? `${cliName(value.harness)} · ${selected?.name || value.device_id} · ${status}` : t('agents.pickRuntime');

  const visible = devices?.filter(d => scope === 'all' || d.user_id === userID);

  return <Popover open={!!side} onOpenChange={(next, { trigger }) => {
    if (!next) return setSide(null);
    setDeviceID('');
    setScope('all');
    // Prefer the roomier side so drilling into a taller list doesn't flip the menu.
    const rect = trigger?.getBoundingClientRect();
    setSide(rect && rect.top > window.innerHeight - rect.bottom ? 'top' : 'bottom');
  }}>
    <PopoverTrigger render={<Button type="button" variant="outline" aria-label={label} aria-description={title} title={title}
      className={cn('@container h-auto min-h-8 w-full min-w-0 justify-start py-1 font-normal', stale && 'text-destructive')} />}>
      {value.device_id ? <>
        <CliIcon id={value.harness} />
        <span className="flex min-w-0 flex-1 flex-col text-left @min-[16rem]:flex-row @min-[16rem]:items-center @min-[16rem]:gap-1">
          <span className="truncate @min-[16rem]:max-w-1/2 @min-[16rem]:shrink-0">{cliName(value.harness)}</span>
          <span className="flex min-w-0 gap-1 text-xs text-muted-foreground @min-[16rem]:text-sm">
            <span className="hidden @min-[16rem]:inline">·</span>
            <DeviceName name={selected?.name || value.device_id} />
          </span>
        </span>
        {stale ? <span className="shrink-0 text-xs">{t('agents.unavailable')}</span> : <StatusDot online={online} label={status} />}
      </> : <span className="flex-1 truncate text-left text-muted-foreground">{t('agents.pickRuntime')}</span>}
      <ChevronDown className={cn('text-muted-foreground', side && 'rotate-180')} />
    </PopoverTrigger>
    <PopoverContent side={side ?? undefined} align="start" collisionPadding={8} aria-label={label}
      className="max-h-[min(24rem,var(--available-height))] w-[min(max(19rem,var(--anchor-width)),var(--available-width))] gap-0 overflow-y-auto p-0">
      {device ? <>
        <div className="border-b p-1">
          <button type="button" autoFocus className={rowStyle} aria-label={t('agents.backToDevices')} onClick={() => setDeviceID('')}>
            <ChevronLeft className="size-4 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1 font-medium [overflow-wrap:anywhere]">{device.name || device.id}</span>
            <OnlineCount device={device} />
          </button>
        </div>
        <div className="p-1">
          {device.harnesses.map(cli => {
            const active = value.device_id === device.id && value.harness === cli.harness;
            const live = device.status === 'online' && selectable(cli);
            const state = t(!cli.available ? 'agents.notDetected' : !cli.enabled ? 'devices.disabled' : live ? 'devices.status.online' : 'devices.status.offline');
            return <button type="button" key={cli.harness} className={rowStyle} disabled={!selectable(cli)} aria-pressed={active}
              onClick={() => {
                if (!active) onChange({ device_id: device.id, harness: cli.harness });
                setSide(null);
              }}>
              <CliIcon id={cli.harness} />
              <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{cliName(cli.harness)}</span>
              {!live && <span className="text-xs text-muted-foreground">{state}</span>}
              <StatusDot online={live} label={state} />
              <Check aria-hidden className={cn('size-4 shrink-0 text-muted-foreground', !active && 'invisible')} />
            </button>;
          })}
        </div>
      </> : <>
        <Tabs value={scope} onValueChange={setScope} className="border-b p-2">
          <TabsList className="w-full" aria-label={t('agents.deviceScope')}>
            <TabsTrigger value="mine">{t('agents.mine')}</TabsTrigger>
            <TabsTrigger value="all">{t('agents.all')}</TabsTrigger>
          </TabsList>
        </Tabs>
        <div className="p-1">
          {visible?.map(d => {
            const owner = names.get(d.user_id) ?? d.user_id;
            return <button key={d.id} type="button" className={rowStyle} disabled={!d.harnesses.length}
              aria-current={d.id === value.device_id || undefined} onClick={() => setDeviceID(d.id)}>
              <span className="block min-w-0 flex-1 space-y-0.5">
                <span className="block font-medium"><DeviceName name={d.name || d.id} /></span>
                <span className="flex items-center gap-1 text-xs text-muted-foreground">
                  <span aria-hidden className="grid size-4 shrink-0 place-items-center rounded-full bg-secondary text-[10px]">{Array.from(owner)[0]}</span>
                  <span className="truncate" title={owner}>{owner}</span>
                  {d.harnesses.length > 0 && <span aria-hidden>·</span>}
                  {d.harnesses.slice(0, 4).map(h => <CliIcon key={h.harness} id={h.harness} />)}
                  {d.harnesses.length > 4 && <span>+{d.harnesses.length - 4}</span>}
                </span>
              </span>
              {d.harnesses.length ? <OnlineCount device={d} /> : <span className="text-xs">{t(`devices.status.${d.status}`)}</span>}
              {d.id === value.device_id && <Check className="size-4 shrink-0 text-muted-foreground" />}
              <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
            </button>;
          })}
          {!visible?.some(d => d.harnesses.some(selectable)) &&
            <p className="p-2 text-sm text-muted-foreground">{t(scope === 'mine' ? 'agents.noMine' : 'agents.noRuntimes')}</p>}
        </div>
      </>}
    </PopoverContent>
  </Popover>;
}

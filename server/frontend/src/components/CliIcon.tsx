// Match adapterarchive.Name: the Client reports the claudecode adapter as "claude".
const adapterID = (id: string) => id === 'claude' ? 'claudecode' : id;
const displayNames = new Map([
  ['agy', 'Antigravity'], ['claudecode', 'Claude Code'], ['codex', 'Codex'], ['pi', 'Pi'],
]);
export const cliName = (id: string) => displayNames.get(adapterID(id)) ?? id;
const icons = import.meta.glob<string>('../../../../harnessctl/harness/*/icon.svg', {
  eager: true, query: '?url', import: 'default',
});

export function CliIcon({ id }: { id: string }) {
  const src = icons[`../../../../harnessctl/harness/${adapterID(id)}/icon.svg`];
  return <span aria-hidden="true" title={cliName(id)} className="inline-grid size-[1.15em] shrink-0 place-items-center">
    {src ? <img src={src} alt="" className="size-full object-contain" />
      : <span className="grid size-full place-items-center rounded-[3px] bg-secondary font-mono text-[0.8em] leading-none font-semibold uppercase">{Array.from(id)[0]}</span>}
  </span>;
}

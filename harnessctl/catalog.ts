type Manifest = { name: string; version: string; protocol: string };

const displayNames: Record<string, string> = { agy: 'Google Antigravity CLI', claudecode: 'Claude Code', codex: 'Codex', pi: 'Pi' };
const repository = 'https://github.com/memory-co/agentuse/tree/main/harnessctl/harness';

export const builtInHarnesses = Object.values(import.meta.glob<Manifest>('./harness/*/manifest.json', { eager: true, import: 'default' }))
  .sort((a, b) => a.name.localeCompare(b.name))
  .map(manifest => ({
    ...manifest,
    displayName: displayNames[manifest.name] ?? manifest.name,
    documentation: `${repository}/${manifest.name}`,
  }));

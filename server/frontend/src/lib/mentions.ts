export type Recipient = { kind: 'agent' | 'user'; id: string; name: string; avatar?: string };
type Mention = { kind: Recipient['kind']; id: string; start: number; end: number };
export type MentionDraft = { text: string; mentions: Mention[] };

export function replyDraft(ids: string[]): MentionDraft {
  let text = '';
  const mentions = ids.map(id => {
    const start = text.length;
    text += `@${id} `;
    return { kind: 'agent' as const, id, start, end: text.length - 1 };
  });
  return { text, mentions };
}

// A name can be shared by several users and agents. Keep the identity of each
// selection through edits instead of resolving display names again at send time.
export function editDraft(draft: MentionDraft, text: string, caret: number): MentionDraft {
  const delta = text.length - draft.text.length;
  let start = 0;
  while (start < caret && draft.text[start] === text[start]) start++;
  let end = draft.text.length;
  while (end + delta > caret && end > start && draft.text[end - 1] === text[end + delta - 1]) end--;
  const mentions: Mention[] = [];
  for (const m of draft.mentions) {
    if (m.end <= start) mentions.push(m);
    else if (m.start >= end) mentions.push({ ...m, start: m.start + delta, end: m.end + delta });
  }
  return { text, mentions };
}

export function mentionQuery(text: string, caret: number) {
  const match = /(?:^|[^a-z0-9_@.+-])@([\p{L}\p{M}\p{N}_.:-]*)$/iu.exec(text.slice(0, caret));
  return match && { start: caret - match[1].length - 1, end: caret, query: match[1].toLowerCase() };
}

export function insertMention(draft: MentionDraft, range: { start: number; end: number }, person: Recipient) {
  const { kind, id } = person;
  const token = '@' + (kind === 'agent' ? id : person.name || id);
  const text = draft.text.slice(0, range.start) + token + ' ' + draft.text.slice(range.end);
  const end = range.start + token.length;
  // Selecting a different person can produce exactly the same visible text.
  const mentions = draft.mentions.filter(m => m.end <= range.start || m.start >= range.end);
  const next = editDraft({ ...draft, mentions }, text, end + 1);
  next.mentions.push({ kind, id, start: range.start, end });
  next.mentions.sort((a, b) => a.start - b.start);
  return next;
}

export function recipients(draft: MentionDraft) {
  const agents = new Set<string>(), users = new Set<string>();
  for (const { kind, id, start, end } of draft.mentions) {
    if (/[a-z0-9_@.+-]/i.test(draft.text.charAt(start - 1)) || /[a-z0-9_@-]/i.test(draft.text.charAt(end))) continue;
    (kind === 'agent' ? agents : users).add(id);
  }
  return { agents: [...agents], users: [...users] };
}

export function hasMention(text: string, name: string) {
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`(?:^|[^a-z0-9_@.+-])@${escaped}(?![a-z0-9_@-])`, 'i').test(text);
}

// Comments resolve mentions from text, so a pick after prose needs a boundary.
export function commentMention(text: string, start: number, id: string) {
  const prefix = start && !/\s/.test(text[start - 1]) ? ' ' : '';
  return prefix + '@' + id + ' ';
}

// Match selected and pasted @IDs. Recheck against the available agents on every send.
export function commentAgentIds(text: string, agents: { id: string }[]) {
  const available = new Set(agents.map(a => a.id));
  const ids = new Set<string>();
  for (const match of text.matchAll(/(?:^|[\s([{，。；：、！？])@([a-z0-9][a-z0-9_-]{0,63})(?![a-z0-9_@-])/gi)) {
    const id = match[1].toLowerCase();
    if (available.has(id)) ids.add(id);
  }
  return [...ids];
}

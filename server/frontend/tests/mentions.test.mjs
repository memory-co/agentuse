import assert from 'node:assert/strict';
import test from 'node:test';
import { commentAgentIds, commentMention, editDraft, hasMention, insertMention, mentionQuery, recipients, replyDraft } from '../src/lib/mentions.ts';

const agent = { kind: 'agent', id: 'echo', name: '小助手' };
const user = { kind: 'user', id: 'member-1', name: 'echo' };

function append(draft, value) {
  const text = draft.text + value;
  return editDraft(draft, text, text.length);
}

function pick(draft, person) {
  return insertMention(draft, mentionQuery(draft.text, draft.text.length), person);
}

test('Chinese queries after text, but no email addresses or pasted recipients', () => {
  assert.deepEqual(mentionQuery('请@小助', 4), { start: 1, end: 4, query: '小助' });
  assert.equal(mentionQuery('a+b@example.com', 15), null);
  assert.deepEqual(recipients(append(replyDraft([]), '@echo ')), { agents: [], users: [] });
});

test('different kinds with the same visible name stay distinct and repeated picks deduplicate', () => {
  const mixed = pick(append(replyDraft(['echo']), '@'), user);
  assert.deepEqual(recipients(pick(append(mixed, '@'), agent)), { agents: ['echo'], users: ['member-1'] });
  assert.deepEqual(recipients(editDraft(mixed, '@echo ', 0)), { agents: [], users: ['member-1'] });
  assert.deepEqual(recipients(editDraft(mixed, '@echo ', 6)), { agents: ['echo'], users: [] });
});

test('reselecting after deleting a space replaces the original identity', () => {
  const reselect = editDraft(replyDraft(['echo']), '@echo', 5);
  assert.deepEqual(recipients(pick(reselect, user)), { agents: [], users: ['member-1'] });
});

test('editing before, inside and after a mention keeps only intact recipients', () => {
  const draft = replyDraft(['echo', 'test']);
  const before = editDraft(draft, '先说 ' + draft.text, 3);
  const changed = editDraft(before, '先说 @eco @test ', 6);
  assert.deepEqual(recipients(append(changed, '继续')), { agents: ['test'], users: [] });
  assert.deepEqual(recipients(editDraft(draft, 'x@echo @test2 ', 13)), { agents: [], users: [] });
});

test('mid-message insertion preserves following selections and literal names', () => {
  const draft = editDraft(replyDraft(['echo']), '给@张 和 @echo ', 3);
  const next = insertMention(draft, mentionQuery(draft.text, 3), { ...user, name: '张三 (QA)' });
  assert.deepEqual(recipients(next), { agents: ['echo'], users: ['member-1'] });
  assert.equal(hasMention(next.text, '张三 (QA)'), true);
  assert.equal(hasMention('me@echo.com @echo-test', 'echo'), false);
});

test('comment picks after Chinese text resolve before and after the editor loads', () => {
  for (const prefix of ['', '请', '请 ']) {
    const text = prefix + commentMention(prefix + '@小', prefix.length, agent.id);
    assert.equal(text, prefix ? '请 @echo ' : '@echo ');
    assert.deepEqual(commentAgentIds(text, [agent]), [agent.id]);
  }
});

test('comments resolve available agent IDs from visible text once, excluding partial IDs and email addresses', () => {
  const agents = [agent, { id: 'echo_bot' }, { id: 'bot-2' }];
  assert.deepEqual(commentAgentIds('请 @echo_bot 帮忙，@BOT-2！\n@echo_bot @missing', agents), ['echo_bot', 'bot-2']);
  assert.deepEqual(commentAgentIds('qa@echo @echo-bot @echo_ @echo@other', agents), []);
});

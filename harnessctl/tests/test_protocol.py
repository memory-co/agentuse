"""Only each independent adapter directory is made available to the CLI."""
import concurrent.futures
import importlib.util
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import tarfile
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]
ADAPTERS = ('codex', 'claudecode')
from test_events import load_contract
CONTRACTS = {adapter:load_contract(adapter) for adapter in ADAPTERS}


class ProtocolTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix='harnessctl-test-')
        self.root = Path(self.temp.name)
        self.dist = self.root/'distribution'
        for name in ADAPTERS:
            shutil.copytree(ROOT/'harness'/name, self.dist/name,
                            ignore=shutil.ignore_patterns('__pycache__'))
        binary = self.root/'bin'
        binary.mkdir()
        for name in ('codex', 'claude'):
            target = binary/name
            shutil.copy(ROOT/'tests/fake_backend.py', target)
            target.chmod(0o700)
        self.log = self.root/'native.jsonl'
        self.env = dict(os.environ, PATH=str(binary)+':'+os.environ['PATH'],
                        HARNESSCTL_TEST_LOG=str(self.log))
        self.env.pop('HARNESSCTL_DEFER_QUESTIONS', None)  # Only deferred tests opt in.
        self.sessions = {}

    def call(self, adapter, verb, event=None, *args, stdin=None):
        argv = [str(self.dist/adapter/'harnessctl'), verb]
        if event is not None:
            argv.append(str(event))
        return subprocess.run(argv+list(args), cwd=self.root, env=self.env,
                              input=stdin, capture_output=True, text=True, timeout=10)

    def events(self, event):
        items = [json.loads(line) for line in event.read_text().splitlines()] if event.exists() else []
        for item in items:
            for contract in CONTRACTS.values():
                contract.validate_event(item)
        return items

    def wait(self, event, event_type, **fields):
        deadline = time.monotonic()+8
        while time.monotonic()<deadline:
            for item in self.events(event):
                if item['type']==event_type and all(item.get(k)==v for k,v in fields.items()):
                    return item
            time.sleep(.02)
        self.fail(f'missing {event_type} {fields}: {self.events(event)}')

    def wait_log(self,event,topic,**fields):
        deadline=time.monotonic()+8
        while time.monotonic()<deadline:
            for item in self.events(event):
                if item['type']=='log' and item['topic']==topic and all((item['data'] or {}).get(k)==v for k,v in fields.items()):return item
            time.sleep(.02)
        self.fail(f'missing log {topic} {fields}: {self.events(event)}')

    def send(self, adapter, prompt='hold', *args, event=None, stdin=None):
        event = event or self.root/(adapter+'.jsonl')
        self.sessions[event] = adapter
        argv = list(args)
        if not Path(str(event)+'.d/config.json').exists():
            result = self.call(adapter, 'init', event, *argv)
            self.assertEqual(result.returncode, 0, result.stderr)
            argv = []
        if prompt is not None:
            argv.append(prompt)
        result = self.call(adapter, 'send', event, *argv, stdin=stdin)
        self.assertEqual((result.returncode,result.stdout,result.stderr),(0,'',''))
        return event

    def status(self, adapter, event):
        result = self.call(adapter,'status',event)
        self.assertEqual(result.returncode,0,result.stderr)
        return json.loads(result.stdout)

    def stop(self, event, abrupt=False):
        process = Path(str(event)+'.d/process.json')
        if not process.exists():
            return
        data = json.loads(process.read_text())
        # Private test cleanup simulates adapter-owned shutdown; no public close.
        try:
            os.kill(data['pid'],signal.SIGKILL if abrupt else signal.SIGTERM)
        except ProcessLookupError:
            return
        if abrupt:
            try: os.killpg(data['backend_pid'],signal.SIGTERM)
            except ProcessLookupError: pass
        lockpath = Path(str(event)+'.d/runtime.lock')
        import fcntl
        deadline = time.monotonic()+4
        while time.monotonic()<deadline:
            with lockpath.open('a') as lock:
                try:
                    fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
                    return
                except BlockingIOError:
                    pass
            time.sleep(.02)
        self.fail('runtime did not stop')

    def tearDown(self):
        for event in self.sessions:
            self.stop(event)
        self.temp.cleanup()

    def voice_start(self, event, mode='ok'):
        proc = subprocess.Popen([self.dist/'codex/harnessctl', 'voice', 'start', event],
                                cwd=self.root, env=self.env, stdin=subprocess.PIPE,
                                stdout=subprocess.PIPE, bufsize=0)
        self.addCleanup(proc.stdout.close)
        self.addCleanup(proc.wait, 5)
        self.addCleanup(proc.kill)
        proc.stdin.write(f'v=0\r\nm=audio 9 RTP/AVP 0\r\ns={mode}\r\n'.encode())
        proc.stdin.close()
        return proc

    def voice_read(self, proc, kind):
        import select
        self.assertTrue(select.select([proc.stdout], [], [], 5)[0], kind)
        item = json.loads(proc.stdout.readline())
        self.assertEqual(item['type'], 'voice.' + kind)
        return item

    def test_voice_discovery_and_input(self):
        for name in ADAPTERS:
            manifest = json.loads((self.dist/name/'manifest.json').read_text())
            self.assertEqual('voice' in manifest['commands'], name == 'codex')
        result = self.call('codex', 'voice', 'list')
        self.assertEqual(json.loads(result.stdout), dict(voices=['maple'], transport='webrtc'))
        self.assertEqual(self.call('codex', 'voice', 'start', 'missing', stdin='bad').returncode, 2)
        self.assertEqual(self.call('codex', 'voice', 'start', 'missing',
                                   stdin='v=0\nm=audio 9 RTP/AVP 0').returncode, 4)

    def test_voice_signaling_and_reopen(self):
        event = self.root/'voice.jsonl'
        self.sessions[event] = 'codex'
        self.assertEqual(self.call('codex', 'init', event).returncode, 0)
        first_id = 'missing'
        for _ in range(2):
            proc = self.voice_start(event)
            key = self.voice_read(proc, 'connecting')['call_id']
            answer = self.voice_read(proc, 'answer')
            self.assertEqual((answer['call_id'], answer['sdp']), (key, 'private-answer'))
            self.assertEqual(self.voice_read(proc, 'transcript')['role'], 'user')
            self.assertEqual(self.voice_read(proc, 'transcript')['text'], 'Twelve')
            self.assertEqual(self.call('codex', 'voice', 'stop', str(event), first_id).returncode, 4)
            self.assertEqual(self.call('codex', 'voice', 'start', str(event),
                                       stdin='v=0\nm=audio 9 RTP/AVP 0').returncode, 2)
            self.assertEqual(self.call('codex', 'voice', 'stop', str(event), key).returncode, 0)
            self.assertEqual(self.voice_read(proc, 'closed')['call_id'], key)
            self.assertEqual(proc.wait(5), 0)
            self.wait_log(event, 'voice.drained', call_id=key)
            records = [e for e in self.events(event) if (e.get('data') or {}).get('call_id') == key
                       and e.get('topic') in ('voice.transcript', 'voice.drained')]
            self.assertEqual([e['topic'] for e in records],
                             ['voice.transcript', 'voice.transcript', 'voice.drained'])
            self.assertEqual([(e['data']['role'], e['data']['text']) for e in records[:2]],
                             [('user', 'Seven plus five?'), ('assistant', 'Twelve')])
            first_id = key
        frames = [json.loads(line).get('frame', {}) for line in self.log.read_text().splitlines()]
        starts = [f['params'] for f in frames if f.get('method') == 'thread/realtime/start']
        self.assertEqual(len(starts), 2)
        self.assertEqual(starts[1]['initialItems'], [dict(role='user', text='Seven plus five?'),
                                                     dict(role='assistant', text='Twelve')])
        self.assertNotIn('private-answer', event.read_text())
        self.assertNotIn('m=audio', event.read_text())
        self.assertTrue(all(e['type']=='log' for e in self.events(event)))
        self.send('codex', 'next', event=event)
        self.wait(event, 'result', status='completed')

    def test_voice_native_task_is_tracked_once(self):
        event = self.root/'voice.jsonl'
        self.sessions[event] = 'codex'
        self.assertEqual(self.call('codex', 'init', event).returncode, 0)
        proc = self.voice_start(event, 'task')
        key = self.voice_read(proc, 'connecting')['call_id']
        self.voice_read(proc, 'answer')
        task = self.voice_read(proc, 'task')
        result = self.wait(event, 'result', run_id=task['run_id'])
        self.assertEqual(result['input_ids'], [task['input_id']])
        self.assertEqual(result['output'], 'Checked')
        self.assertEqual([e['text'] for e in self.events(event) if e['type']=='accepted'], ['Check directory'])
        self.assertNotIn('turn/start', self.log.read_text())
        self.assertEqual(self.call('codex', 'voice', 'stop', str(event), key).returncode, 0)
        self.voice_read(proc, 'closed')
        self.assertEqual(proc.wait(5), 0)

    def check_voice_hangup(self, mode):
        event = self.root/'voice.jsonl'
        self.sessions[event] = 'codex'
        self.assertEqual(self.call('codex', 'init', event).returncode, 0)
        proc = self.voice_start(event, 'task-' + mode)
        key = self.voice_read(proc, 'connecting')['call_id']
        self.voice_read(proc, 'answer')
        task = self.voice_read(proc, 'task')
        self.assertEqual(self.call('codex', 'voice', 'stop', str(event), key).returncode, 0)
        self.voice_read(proc, 'closed')
        self.assertEqual(proc.wait(5), 0)
        state = self.status('codex', event)
        self.assertEqual((state['state'], state['run_id']), ('running', task['run_id']))
        self.send('codex', 'next', event=event)
        b = self.wait(event, 'accepted', text='next')
        self.assertNotEqual(task['run_id'], b['run_id'])
        self.assertEqual(self.status('codex', event)['queued'], 1)
        Path(str(self.log) + '.release').touch()
        a = self.wait(event, 'result', run_id=task['run_id'])
        self.assertEqual(a['input_ids'], [task['input_id']])
        if mode == 'missing':
            self.assertEqual(a['status'], 'failed')
            self.assertIn('unknown', a['error'])
        else:
            self.assertEqual((a['status'], a['output']), ('completed', 'Checked'))
        result = self.wait(event, 'result', run_id=b['run_id'])
        self.assertEqual((result['status'], result['input_ids']), ('completed', [b['input_id']]))
        events = self.events(event)
        self.assertEqual([e['text'] for e in events if e['type']=='accepted'], ['Check directory', 'next'])
        self.assertEqual(len([e for e in events if e['type']=='result']), 2)
        frames = [json.loads(line).get('frame', {}) for line in self.log.read_text().splitlines()]
        starts = [f['params']['input'][0]['text'] for f in frames if f.get('method') in ('turn/start', 'turn/steer')]
        self.assertEqual(starts, ['next'])
        if mode in ('missing', 'saved'):
            self.assertEqual([f['params']['threadId'] for f in frames if f.get('method') == 'thread/resume'],
                             ['native-session'])

    def test_voice_handoff_after_disconnect_is_durable(self):
        event = self.root/'voice.jsonl'
        self.sessions[event] = 'codex'
        self.assertEqual(self.call('codex', 'init', event).returncode, 0)
        proc = self.voice_start(event, 'task-disconnect')
        key = self.voice_read(proc, 'connecting')['call_id']
        self.voice_read(proc, 'answer')
        proc.kill()
        proc.wait(5)
        accepted = self.wait(event, 'accepted', voice_call_id=key)
        self.wait(event, 'result', run_id=accepted['run_id'], status='completed')
        self.wait_log(event, 'voice.drained', call_id=key)
        events = self.events(event)
        self.assertLess(events.index(accepted), next(i for i,e in enumerate(events)
                                                     if e.get('topic') == 'voice.drained'))

    def check_multiple_handoffs(self, mode):
        event = self.root/'voice.jsonl'
        self.sessions[event] = 'codex'
        self.assertEqual(self.call('codex', 'init', event).returncode, 0)
        proc = self.voice_start(event, 'task-' + mode)
        key = self.voice_read(proc, 'connecting')['call_id']
        self.voice_read(proc, 'answer')
        first, second = self.voice_read(proc, 'task'), self.voice_read(proc, 'task')
        self.assertEqual(self.call('codex', 'voice', 'stop', str(event), key).returncode, 0)
        self.voice_read(proc, 'closed')
        self.wait(event, 'result', run_id=first['run_id'], status='failed')
        result = self.wait(event, 'result', run_id=second['run_id'])
        self.assertEqual(result['input_ids'], [second['input_id']])
        if mode == 'multiple':
            self.assertEqual((result['status'], result['output']), ('completed', 'Checked'))
        else:
            self.assertEqual(result['status'], 'failed')
        self.assertNotIn('turn/start', self.log.read_text())

    def test_voice_missing_first_handoff_does_not_hide_second(self):
        self.check_multiple_handoffs('multiple')

    def test_voice_ambiguous_handoffs_are_not_guessed(self):
        self.check_multiple_handoffs('ambiguous')

    def test_voice_late_start(self):
        self.check_voice_hangup('late')

    def test_voice_active_native_waits_past_probe(self):
        self.check_voice_hangup('active')
        self.assertNotIn('thread/resume', self.log.read_text())

    def test_voice_duplicate_start(self):
        self.check_voice_hangup('duplicate')

    def test_voice_delegation_without_start_notification(self):
        self.check_voice_hangup('no-start')

    def test_voice_missing_start(self):
        self.check_voice_hangup('missing')

    def test_voice_completion_recovered_from_history(self):
        self.check_voice_hangup('saved')

    def test_voice_failure_and_disconnect_leave_text_available(self):
        event = self.send('codex', 'first')
        self.wait(event, 'result', status='completed')
        for mode in ('reject', 'auth', 'disconnect'):
            proc = self.voice_start(event, mode)
            key = self.voice_read(proc, 'connecting')['call_id']
            if mode == 'disconnect':
                self.voice_read(proc, 'answer')
                proc.kill()
                proc.wait(5)
                self.wait_log(event, 'voice.transcript', call_id=key)
            else:
                self.assertEqual(self.voice_read(proc, 'error')['message'], 'denied')
                self.assertEqual(proc.wait(5), 1)
            self.send('codex', mode, event=event)
            receipt = self.wait(event, 'accepted', text=mode)
            self.wait(event, 'result', run_id=receipt['run_id'], status='completed')
        self.assertEqual(self.log.read_text().count('thread/realtime/stop'), 2)

    def test_public_commands(self):
        for adapter in ADAPTERS:
            result=self.call(adapter,'--help')
            self.assertEqual(result.returncode,0)
            extra = ',voice' if adapter == 'codex' else ''
            self.assertIn('{init,send,cancel,status,reply,models,usage' + extra + '}', result.stdout)
            for verb in ('start','doctor','close'):
                self.assertEqual(self.call(adapter,verb,self.root/'absent').returncode,2)
            for flag in ('--delivery','--if-idle','--resume','--id','--backend-arg','--run-id'):
                self.assertEqual(self.call(adapter,'send',self.root/'absent',flag,'x','prompt').returncode,2)

    def test_result_model_uses_native_metadata_and_resets_each_run(self):
        for adapter in ADAPTERS:
            self.env['HARNESSCTL_TEST_MODEL'] = 'resolved-default'
            event = self.send(adapter, 'model:resolved-turn', '--model', 'requested-alias')
            first = self.wait(event, 'result', status='completed')
            self.assertEqual(first['model'], 'resolved-turn')
            self.send(adapter, 'next', event=event)
            accepted = self.wait(event, 'accepted', text='next')
            second = self.wait(event, 'result', run_id=accepted['run_id'])
            self.assertEqual(second['model'], 'resolved-default')
            # status.model remains the immutable init selection.
            self.assertEqual(self.status(adapter, event)['model'], 'requested-alias')
            self.stop(event)
            self.env['HARNESSCTL_TEST_MODEL'] = 'resumed-default'
            self.send(adapter, 'resumed', event=event)
            accepted = self.wait(event, 'accepted', text='resumed')
            resumed = self.wait(event, 'result', run_id=accepted['run_id'])
            self.assertEqual(resumed['model'], 'resumed-default')

    def test_visible_process_preserves_order_and_avoids_duplicate_snapshots(self):
        for adapter in ADAPTERS:
            with self.subTest(adapter=adapter):
                event = self.send(adapter, 'process-trace')
                result = self.wait(event, 'result', status='completed')
                rows = [row for row in self.events(event) if row['type'] in ('thinking.process', 'pretty.trace', 'message')]
                expected = (['thinking.process', 'thinking.process', 'pretty.trace', 'pretty.trace', 'thinking.process', 'message']
                            if adapter == 'codex' else ['thinking.process', 'pretty.trace', 'message'])
                self.assertEqual([row['type'] for row in rows], expected)
                self.assertEqual({row['run_id'] for row in rows}, {result['run_id']})
                self.assertEqual(rows[0]['data']['text'].strip(), 'Read the release notes.')
                self.assertNotIn('PRIVATE_REASONING', json.dumps(rows))
                self.assertEqual(rows[-1]['text'], 'Reviewed.')

    def test_unknown_native_model_is_not_guessed_from_init(self):
        self.env.pop('HARNESSCTL_TEST_MODEL', None)
        for adapter in ADAPTERS:
            event = self.send(adapter, 'done', '--model', 'requested-alias')
            result = self.wait(event, 'result', status='completed')
            self.assertIn('model', result)
            self.assertIsNone(result['model'])

    def test_cancelled_and_lost_runs_do_not_attribute_models_to_queued_inputs(self):
        self.env['HARNESSCTL_TEST_MODEL'] = 'resolved-default'
        for adapter in ADAPTERS:
            for abrupt in (False, True):
                with self.subTest(adapter=adapter, abrupt=abrupt):
                    event = self.send(adapter, 'ask', event=self.root / f'{adapter}-{abrupt}.jsonl')
                    request = self.wait(event, 'request', state='pending')
                    self.send(adapter, 'queued', event=event)
                    queued = self.wait(event, 'accepted', text='queued')
                    self.status(adapter, event)
                    if abrupt:
                        self.stop(event, abrupt=True)
                        self.status(adapter, event)
                    else:
                        result = self.call(adapter, 'cancel', event)
                        self.assertEqual(result.returncode, 0, result.stderr)
                    active_result = self.wait(event, 'result', run_id=request['run_id'])
                    queued_result = self.wait(event, 'result', run_id=queued['run_id'])
                    self.assertEqual(active_result['model'], 'resolved-default')
                    self.assertIsNone(queued_result['model'])

    def test_first_send_stdin_continuation_and_binding(self):
        for adapter in ADAPTERS:
            text='literal $HOME `whoami` \\ "quote"\n中文\n'
            event=self.root/(adapter+'.jsonl')
            initialized=self.call(adapter,'init',event,'--cwd',str(self.root),'--model','test-model')
            self.assertEqual(initialized.returncode,0,initialized.stderr)
            event=self.send(adapter,None,event=event,stdin=text)
            self.wait(event,'message',text=text)
            self.wait(event,'result',status='completed')
            state=self.status(adapter,event)
            self.assertEqual(state['state'],'idle')
            self.assertEqual(state['cwd'],str(self.root))
            self.assertEqual(state['model'],'test-model')
            self.assertNotIn('native_session',state)
            self.assertNotIn('pid',state)
            self.send(adapter,'second',event=event)
            self.wait(event,'message',text='second')
            other=self.root/'other';other.mkdir(exist_ok=True)
            for args in (('--cwd',str(other)),('--model','different')):
                self.assertEqual(self.call(adapter,'send',event,*args,'no').returncode,2)
            self.assertEqual(event.stat().st_mode&0o777,0o600)

    def test_automatic_busy_delivery_and_race(self):
        event=self.send('codex')
        self.wait_log(event,'input.delivered',outcome='started_turn')
        self.send('codex','supplement',event=event)
        self.wait_log(event,'input.delivered',outcome='injected')
        self.send('codex','race',event=event)
        self.wait(event,'message',text='race')
        self.release_claude_gate=self.root/'claude-gate'
        self.env['HARNESSCTL_TEST_RELEASE']=str(self.release_claude_gate)
        other=self.send('claudecode','gated')
        self.wait_log(other,'input.observed')
        self.send('claudecode','more',event=other)
        self.assertEqual(self.status('claudecode',other)['queued'],0)
        self.wait_log(other,'input.delivered',outcome='injected')
        self.release_claude_gate.touch()
        self.wait(other,'message',text='gated done more')
        result=self.wait(other,'result')
        accepted=[x for x in self.events(other) if x['type']=='accepted']
        self.assertEqual(len(accepted),2)
        self.assertEqual({x['run_id'] for x in accepted},{result['run_id']})
        self.assertEqual(set(result['input_ids']),{x['input_id'] for x in accepted})

    def test_cancel_drops_waiting_input_and_can_send_again(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'question')
            self.wait(event,'request',state='pending')
            self.send(adapter,'must-not-run',event=event)
            result=self.call(adapter,'cancel',event)
            self.assertEqual((result.returncode,result.stdout),(0,''))
            self.wait(event,'result',status='cancelled')
            self.wait(event,'result',status='cancelled')
            self.assertFalse(any(x['type']=='message' and x.get('text')=='must-not-run' for x in self.events(event)))
            self.send(adapter,'after-cancel',event=event)
            self.wait(event,'message',text='after-cancel')

    def test_codex_async_questions_defer_once_and_resume(self):
        self.env['HARNESSCTL_DEFER_QUESTIONS'] = '1'
        event = self.send('codex', 'async-ask')
        result = self.wait(event, 'result', status='completed')
        request, = result['deferred_questions']
        self.assertEqual(request['run_id'], result['run_id'])
        self.assertEqual(request['kind'], 'question')
        plan, exclusions = request['questions']
        self.assertEqual((plan['id'], plan['text'], plan['multiple']), ('q1', 'Which plan?', False))
        self.assertEqual([o['label'] for o in plan['options']], list('ABCD'))
        self.assertEqual((exclusions['id'], exclusions['text'], exclusions['options']),
                         ('q2', 'Any exclusions?', []))
        self.wait_log(event, 'runtime.stopped')
        self.assertFalse(any(e['type'] in ('request', 'message') for e in self.events(event)))
        self.send('codex', 'Plan C', event=event)
        self.wait(event, 'message', text='Plan C')

    def test_codex_async_replay_preserves_distinct_batches(self):
        self.env['HARNESSCTL_DEFER_QUESTIONS'] = '1'
        event = self.send('codex', 'async-replay')
        result = self.wait(event, 'result', status='completed')
        batches = result['deferred_questions']
        self.assertEqual(len(batches), 2)
        self.assertNotEqual(batches[0]['request_id'], batches[1]['request_id'])
        self.assertEqual(batches[0]['questions'], batches[1]['questions'])

    def test_codex_async_stream_keeps_only_unrelated_messages(self):
        self.env['HARNESSCTL_DEFER_QUESTIONS'] = '1'
        event = self.send('codex', 'async-stream')
        result = self.wait(event, 'result', status='completed')
        self.assertEqual(len(result['deferred_questions']), 1)
        self.assertEqual([e['text'] for e in self.events(event) if e['type'] == 'message'], ['Disk report'])

    def test_codex_async_message_fallback(self):
        for prompt, defer in [('async-ask', '0'), ('async-notice', '1'), ('async-invalid', '1')]:
            with self.subTest(prompt=prompt):
                self.env['HARNESSCTL_DEFER_QUESTIONS'] = defer
                event = self.send('codex', prompt, event=self.root/(prompt+'.jsonl'))
                self.wait(event, 'message', text='Rendered text')
                result = self.wait(event, 'result', status='completed')
                self.assertNotIn('deferred_questions', result)
                self.assertFalse(any(e['type'] == 'request' for e in self.events(event)))

    def test_deferred_question_stops_worker_and_resumes_without_tool_approval(self):
        self.env['HARNESSCTL_DEFER_QUESTIONS'] = '1'
        for adapter in ADAPTERS:
            with self.subTest(adapter=adapter):
                event = self.send(adapter, 'ask')
                result = self.wait(event, 'result', status='completed')
                question, = result['deferred_questions']
                self.assertEqual(question['questions'][0]['text'], 'Which language?')
                self.assertEqual(question['run_id'], result['run_id'])
                self.assertFalse(any(item['type'] == 'request' for item in self.events(event)))
                self.wait_log(event, 'runtime.stopped')
                self.assertEqual(self.call(adapter, 'reply', event, question['request_id'],
                                           stdin='{"q1":"Go"}').returncode, 4)
                self.send(adapter, 'question', event=event)
                approval = self.wait(event, 'request', state='pending', kind='permission')
                self.assertNotEqual(approval['run_id'], result['run_id'])
                self.assertEqual(self.call(adapter, 'reply', event, approval['request_id'],
                                           stdin='deny').returncode, 0)
                self.wait(event, 'request', state='replied', answer='deny')

    def test_replies_normalize_permissions_and_questions(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'question')
            request=self.wait(event,'request',state='pending',kind='permission')
            key=request['request_id']
            self.assertEqual(self.status(adapter,event)['requests'][0]['request_id'],key)
            self.assertEqual(self.call(adapter,'reply',event,key,'bad').returncode,2)
            result=self.call(adapter,'reply',event,key,stdin='deny\n')
            self.assertEqual(result.returncode,0,result.stderr)
            self.wait(event,'request',state='replied',request_id=key)
            self.wait(event,'result',status='completed')
            self.assertEqual(self.call(adapter,'reply',event,key,'allow').returncode,4)
            self.send(adapter,'ask',event=event)
            question=self.wait(event,'request',state='pending',kind='question')
            self.assertEqual(question['questions'][0]['id'],'q1')
            self.assertEqual(question['questions'][0]['text'],'Which language?')
            key=question['request_id']
            self.assertEqual(self.call(adapter,'reply',event,key,'{"wrong":"Go"}').returncode,2)
            result=self.call(adapter,'reply',event,key,stdin='{"q1":"Go"}\n')
            self.assertEqual(result.returncode,0,result.stderr)
            self.wait(event,'request',state='replied',request_id=key)
            # Fixture asserts the exact, different native answer formats.
            self.wait(event,'message',text='answered') if adapter=='claudecode' else self.wait(event,'request',state='replied',request_id=key)

    def test_cancel_expires_reply(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'ask')
            key=self.wait(event,'request',state='pending')['request_id']
            self.assertEqual(self.call(adapter,'cancel',event).returncode,0)
            self.wait(event,'request',state='expired',request_id=key)
            self.assertEqual(self.call(adapter,'reply',event,key,'{"q1":"Go"}').returncode,4)

    def test_concurrent_first_sends_have_one_runtime(self):
        event=self.root/'concurrent.jsonl'
        self.sessions[event]='codex'
        self.assertEqual(self.call('codex','init',event).returncode,0)
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            results=list(pool.map(lambda _:self.call('codex','send',event,'hold'),range(8)))
        self.assertTrue(all(x.returncode==0 for x in results),[x.stderr for x in results])
        deadline=time.monotonic()+5
        while time.monotonic()<deadline:
            if len([x for x in self.events(event) if x['type']=='accepted'])==8:break
            time.sleep(.02)
        self.assertEqual(len([x for x in self.events(event) if x['type']=='accepted']),8)
        self.wait_log(event, 'session.ready')
        self.assertEqual(len([x for x in self.events(event) if x['type']=='log' and x['topic']=='session.ready']),1)

    def test_restart_resumes_without_public_native_ids(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'first')
            self.wait(event,'result',status='completed')
            self.stop(event)
            self.assertEqual(self.status(adapter,event)['state'],'idle')
            self.send(adapter,'resumed',event=event)
            self.wait(event,'message',text='resumed')
        frames=[json.loads(x) for x in self.log.read_text().splitlines()]
        self.assertTrue(any(x.get('frame',{}).get('method')=='thread/resume' for x in frames))
        self.assertTrue(any('--resume' in x.get('argv',[]) for x in frames))

    def test_automatic_permissions_apply_on_creation_and_resume(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'events')
            self.wait(event,'result',status='completed')
            self.assertFalse(any(e['type']=='request' for e in self.events(event)))
            self.stop(event)
            self.send(adapter,'events',event=event)
            deadline=time.monotonic()+5
            while time.monotonic()<deadline:
                if len([e for e in self.events(event) if e['type']=='result'])==2:break
                time.sleep(.02)
            self.assertEqual(len([e for e in self.events(event) if e['type']=='result']),2)
            self.assertFalse(any(e['type']=='request' for e in self.events(event)))
        frames=[json.loads(x) for x in self.log.read_text().splitlines()]
        requests=[x['frame'] for x in frames if x.get('frame',{}).get('method') in ('thread/start','thread/resume')]
        self.assertEqual({x['method'] for x in requests},{'thread/start','thread/resume'})
        for request in requests:
            self.assertEqual(request['params']['approvalPolicy'],'never')
            self.assertEqual(request['params']['sandbox'],'danger-full-access')
        codex_commands=[x['argv'] for x in frames if 'argv' in x and Path(x['argv'][0]).name=='codex']
        self.assertEqual(len(codex_commands),2)
        for command in codex_commands:
            self.assertIn('allow_login_shell=false',command)
            self.assertIn('shell_environment_policy.inherit="all"',command)
        commands=[x['argv'] for x in frames if 'argv' in x and Path(x['argv'][0]).name=='claude']
        self.assertEqual(len(commands),2)
        for command in commands:
            self.assertEqual(command[command.index('--permission-mode')+1],'bypassPermissions')
            self.assertEqual(command[command.index('--permission-prompt-tool')+1],'stdio')

    def test_loss_is_reported_once_and_next_send_resumes(self):
        event=self.send('codex')
        self.wait_log(event,'session.ready')
        self.stop(event,abrupt=True)
        for _ in range(2):self.assertEqual(self.status('codex',event)['state'],'failed')
        self.assertEqual(len([x for x in self.events(event) if x['type']=='log' and x['topic']=='runtime.stopped' and x['data']['reason']=='lost']),1)
        self.send('codex','recovered',event=event)
        self.wait(event,'message',text='recovered')

    def test_orphan_backend_is_not_resumed_concurrently(self):
        self.env['HARNESSCTL_TEST_KEEP_ORPHAN']='1'
        event=self.send('codex')
        self.wait_log(event,'session.ready')
        process=json.loads(Path(str(event)+'.d/process.json').read_text())
        os.kill(process['pid'],signal.SIGKILL)
        try:
            self.assertEqual(self.status('codex',event)['state'],'failed')
            result=self.call('codex','send',event,'do-not-duplicate')
            self.assertEqual(result.returncode,1,result.stderr)
            self.assertIn('still running',result.stderr)
            self.assertEqual(self.call('codex','cancel',event).returncode,1)
        finally:
            try:os.killpg(process['backend_pid'],signal.SIGTERM)
            except ProcessLookupError:pass

    def test_missing_recovery_data_never_silently_starts_new_context(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'original')
            self.wait(event,'result',status='completed')
            self.stop(event)
            Path(str(event)+'.d/native.json').unlink()
            before=len(self.events(event))
            result=self.call(adapter,'send',event,'must-not-start')
            self.assertEqual(result.returncode,1,result.stderr)
            self.assertIn('unavailable',result.stderr)
            self.assertEqual(len(self.events(event)),before)

    def test_invalid_utf8_stdin_rejected(self):
        for adapter in ADAPTERS:
            result=subprocess.run([str(self.dist/adapter/'harnessctl'),'send',str(self.root/'bad-utf8')],
                                  input=b'\xff',capture_output=True,env=self.env,cwd=self.root,timeout=5)
            self.assertEqual(result.returncode,2,result.stderr)
            self.assertIn(b'UTF-8',result.stderr)

    def test_stdin_limits_wrong_adapter_and_existing_files(self):
        for adapter in ADAPTERS:
            for content in ('','   ','x'*(256*1024+1)):
                self.assertEqual(self.call(adapter,'send',self.root/'invalid',stdin=content).returncode,2)
        event=self.send('codex')
        self.assertEqual(self.call('claudecode','status',event).returncode,2)
        existing=self.root/'foreign.jsonl';existing.write_text('preserve\n')
        self.assertEqual(self.call('codex','init',existing).returncode,2)
        self.assertEqual(self.call('codex','send',existing,'no').returncode,4)
        self.assertEqual(existing.read_text(),'preserve\n')
        self.assertEqual(self.call('codex','status',self.root/'absent').returncode,4)

    def test_cancel_while_native_start_pending(self):
        gate=self.root/'native-start-gate'
        self.env['HARNESSCTL_TEST_STARTING_GATE']=str(gate)
        event=self.send('codex','starting_hold')
        deadline=time.monotonic()+3
        while not Path(str(gate)+'.started').exists() and time.monotonic()<deadline:time.sleep(.01)
        self.assertTrue(Path(str(gate)+'.started').exists())
        self.assertEqual(self.call('codex','cancel',event).returncode,0)
        gate.touch()
        self.wait(event,'result',status='cancelled')

    def test_idle_runtime_is_reclaimed_and_resumed(self):
        # Speed up the private policy in the isolated test copy, not a user knob.
        for adapter in ADAPTERS:
            source=self.dist/adapter/'lib/runtime.py'
            source.write_text(source.read_text().replace('IDLE_SECONDS = 60','IDLE_SECONDS = 0.3'))
            event=self.send(adapter,'idle-test')
            self.wait_log(event,'runtime.stopped',reason='idle')
            self.assertEqual(self.status(adapter,event)['state'],'idle')
            self.send(adapter,'again',event=event)
            self.wait(event,'message',text='again')

    def test_normalized_native_events_follow_the_contract(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'events')
            self.wait(event,'result',status='completed')
            self.wait_log(event,'tool.started',status='running')
            self.wait_log(event,'tool.finished',status='completed')
            self.wait_log(event,'text.delta',data_text='delta')
            self.wait_log(event,'usage')
            if adapter=='codex':
                self.wait_log(event,'plan',steps=[{'text':'Check','status':'in_progress'}])

    def test_bad_native_event_becomes_valid_error_not_invalid_jsonl(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'invalid-event')
            self.wait_log(event,'runtime.stopped',reason='error')
            self.wait(event,'result',status='failed')
            self.assertFalse(any(x['type']=='message' for x in self.events(event)))

    def test_run_ids_are_adapter_owned_and_race_safe(self):
        event=self.send('codex')
        self.wait_log(event,'input.delivered',outcome='started_turn')
        self.send('codex','supplement',event=event)
        self.send('codex','race',event=event)
        self.wait(event,'message',text='race')
        deadline=time.monotonic()+3
        while time.monotonic()<deadline and len([e for e in self.events(event) if e['type']=='result'])<2:time.sleep(.02)
        items=self.events(event);accepted=[e for e in items if e['type']=='accepted']
        self.assertEqual(len(accepted),3)
        self.assertEqual(accepted[0]['run_id'],accepted[1]['run_id'])
        self.assertNotEqual(accepted[0]['run_id'],accepted[2]['run_id'])
        outcomes=[e for e in items if e['type']=='result']
        self.assertEqual(len(outcomes),2)
        self.assertEqual(outcomes[0]['input_ids'],[accepted[0]['input_id'],accepted[1]['input_id']])
        self.assertEqual(outcomes[1]['input_ids'],[accepted[2]['input_id']])
        self.assertEqual(outcomes[0]['run_id'],accepted[0]['run_id'])
        self.assertEqual(outcomes[1]['run_id'],accepted[2]['run_id'])

    def test_no_logs_needed_for_conversation_requests_and_usage(self):
        for adapter in ADAPTERS:
            source=self.dist/adapter/'lib/runtime.py';text=source.read_text()
            a=text.index('def append_log(');b=text.index('def replay_critical(',a)
            source.write_text(text[:a]+'def append_log(*args, **kwargs):\n    pass\n\n\n'+text[b:])
            event=self.send(adapter,'events')
            result=self.wait(event,'result',status='completed')
            self.assertEqual(result['output'],'delta')
            self.assertEqual(result['usage'],dict(input_tokens=2,output_tokens=0,cache_read_tokens=0,cache_write_tokens=0))
            self.wait(event,'message',text='delta')
            self.assertFalse(any(e['type']=='log' for e in self.events(event)))
            self.send(adapter,'ask',event=event)
            request=self.wait(event,'request',state='pending')
            p=self.call(adapter,'reply',event,request['request_id'],stdin='{"q1":"Go"}')
            self.assertEqual(p.returncode,0,p.stderr)
            self.wait(event,'request',state='replied',request_id=request['request_id'])
            self.assertTrue(any(e['type']=='accepted' and e['text']=='ask' for e in self.events(event)))

    def test_environment_refresh_keeps_context_and_rejects_busy_change(self):
        for adapter in ADAPTERS:
            self.env['AGENTUSE_RUN']='first'
            event=self.send(adapter,'environment')
            first=self.wait(event,'result',status='completed')
            self.assertEqual(first['output'],'first')
            self.env['AGENTUSE_RUN']='second'
            self.send(adapter,'environment',event=event)
            deadline=time.monotonic()+5
            while time.monotonic()<deadline:
                results=[e for e in self.events(event) if e['type']=='result']
                if len(results)==2:break
                time.sleep(.02)
            self.assertEqual(results[-1]['output'],'second')
            self.send(adapter,'hold',event=event)
            self.env['AGENTUSE_RUN']='third'
            rejected=self.call(adapter,'send',event,stdin='must not enter')
            self.assertNotEqual(rejected.returncode,0)
            self.assertFalse(any(e['type']=='accepted' and e['text']=='must not enter' for e in self.events(event)))
            self.call(adapter,'cancel',event)

    def test_stream_only_output_has_durable_full_message(self):
        for adapter in ADAPTERS:
            event=self.send(adapter,'stream-only')
            result=self.wait(event,'result',status='completed')
            self.assertEqual(result['output'],'stream complete')
            self.wait(event,'message',text='stream complete')

    def test_critical_recovery_without_logs_or_status_snapshot(self):
        event=self.send('codex','question')
        request=self.wait(event,'request',state='pending')
        self.send('codex','queued',event=event)
        self.stop(event,abrupt=True)
        # Keep only business events; corrupt the disposable private status cache.
        critical=[e for e in self.events(event) if e['type']!='log']
        event.write_text(''.join(json.dumps(e)+'\n' for e in critical)+'{"type":"log"')
        Path(str(event)+'.d/status.json').write_text('not-json')
        self.assertEqual(self.status('codex',event)['state'],'failed')
        recovered=self.events(event)
        expired=[e for e in recovered if e['type']=='request' and e['state']=='expired']
        self.assertEqual(expired[0]['request_id'],request['request_id'])
        accepted=[e for e in recovered if e['type']=='accepted']
        results=[e for e in recovered if e['type']=='result']
        self.assertEqual(len(results),2)
        self.assertEqual({e['run_id'] for e in results},{e['run_id'] for e in accepted})
        self.assertEqual({i for e in results for i in e['input_ids']},{e['input_id'] for e in accepted})
        self.status('codex',event)
        self.assertEqual(len([e for e in self.events(event) if e['type']=='result']),2)

    def test_claude_preserves_all_text_blocks_without_final_output(self):
        event=self.send('claudecode','multi-text')
        result=self.wait(event,'result',status='completed')
        self.assertEqual(result['output'],'first second')
        messages=[e for e in self.events(event) if e['type']=='message']
        self.assertEqual([e['text'] for e in messages],['first second'])

    def test_independent_reproducible_archives(self):
        spec=importlib.util.spec_from_file_location('package_tool',ROOT/'package.py')
        package=importlib.util.module_from_spec(spec);spec.loader.exec_module(package)
        unpacked=self.root/'unpacked';unpacked.mkdir()
        for adapter in ADAPTERS:
            archive=package.build(self.root/'build1',adapter)
            self.assertEqual(archive.read_bytes(),package.build(self.root/'build2',adapter).read_bytes())
            with tarfile.open(archive) as source:
                self.assertTrue(all(x.name.startswith(adapter+'/') for x in source.getmembers()))
                self.assertTrue({adapter+'/EVENT.md',adapter+'/event.schema.json',adapter+'/lib/events.py',adapter+'/lib/resources.py'}.issubset(source.getnames()))
                source.extractall(unpacked)
        shutil.rmtree(self.dist);self.dist=unpacked
        for adapter in ADAPTERS:
            sibling=self.dist/('claudecode' if adapter=='codex' else 'codex');hidden=self.root/'hidden'
            sibling.rename(hidden)
            try:
                event=self.send(adapter,'packaged')
                self.wait(event,'message',text='packaged')
                self.stop(event)
            finally:hidden.rename(sibling)


if __name__=='__main__':
    unittest.main()

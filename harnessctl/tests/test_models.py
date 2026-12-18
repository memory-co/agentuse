"""Model and account queries through independent harnessctl packages."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import unittest

import test_real_resources

ROOT = Path(__file__).resolve().parents[1]

FAKE_NATIVE = '''#!/usr/bin/env python3
import json
import os
from pathlib import Path
import sys
import time

kind = Path(sys.argv[0]).name
mode = os.environ.get('TEST_MODE', '')
assert Path.cwd() == Path(os.environ['TEST_CWD'])
current = 'main'

def emit(**fields):
    print(json.dumps(fields), flush=True)

def result(**fields):
    if kind == 'agy':
        emit(jsonrpc='2.0', id=key, result=fields)
    else:
        emit(id=key, result=fields)

def options():
    return [dict(id='model-choice', type='select', category='model', currentValue=current,
                 options=[dict(group='default', name='Default', options=[
                     dict(value='main', name='Model'), dict(value='alternate', name='Model')])])]

if kind == 'agy' and sys.argv[1:] == ['usage', '--json']:
    assert not sys.stdin.read()
    if mode == 'error':
        sys.exit(1)
    emit(command=dict(name='usage', data=dict(groups=[
        dict(name='Gemini', buckets=[dict(window='45m', remaining_fraction=0.921,
                                          reset_time='2030-01-01T00:00:00Z'),
                                     dict(id='count', remaining_count=11)]),
        dict(name='Other', buckets=[dict(name='rolling', remaining_fraction=0)])])))
    sys.exit(0)

if kind == 'pi':
    assert '--no-session' in sys.argv

for line in sys.stdin:
    frame = json.loads(line)
    key = frame.get('id')
    method = frame.get('method')
    with open(os.environ['TEST_LOG'], 'a') as log:
        print(json.dumps(dict(pid=os.getpid(), frame=frame)), file=log)
    if mode == 'timeout':
        time.sleep(60)
    if kind == 'codex':
        if method == 'initialize':
            result()
        elif method == 'account/rateLimits/read':
            bucket = dict(limitId='fast', limitName='Fast', credits=dict(balance='42'),
                          primary=dict(windowDurationMins=90, usedPercent=12, resetsAt=1893456000),
                          secondary=dict(windowDurationMins=2880, usedPercent=100))
            if mode == 'error':
                emit(id=key, error={'message': 'unavailable'})
            elif mode == 'legacy':
                result(rateLimits=bucket)
            else:
                result(rateLimits=bucket, rateLimitsByLimitId=dict(fast=bucket,
                       slow=dict(extra=dict(usedPercent=0), individualLimit=dict(remainingPercent=85))))
        elif method == 'model/list':
            if mode == 'empty':
                result(data=[])
            elif frame['params']['cursor'] is None:
                result(data=[dict(id='catalog-id', model='main', displayName='Model', isDefault=True),
                             dict(model='internal', hidden=True)], nextCursor='page2')
            elif mode == 'error':
                emit(id=key, error={'message': 'catalog unavailable'})
            elif mode == 'loop':
                result(data=[], nextCursor='page2')
            else:
                result(data=[dict(model='main', displayName='Duplicate'),
                             dict(model='alternate', displayName='Model')])
        elif method == 'config/read':
            assert frame['params']['cwd'] == os.environ['TEST_CWD']
            result(config=dict(model='alternate'))
        else:
            assert method == 'initialized'
    elif kind == 'claude':
        if frame['request']['subtype'] == 'get_usage':
            assert frame['request']['skip_behaviors'] is True
            data = dict(rate_limits_available=mode != 'empty', tokens=88, rate_limits=dict(
                custom_window=dict(utilization=5, utilization_precise=4.85),
                model_scoped=[dict(display_name='Tasks', utilization=22, resets_at='2030-01-01T00:00:00Z')],
                blocked=dict(utilization=100, utilization_precise=99.8),
                disabled=dict(is_enabled=False, utilization=12), unknown=None))
            emit(type='control_response', response=dict(request_id=frame['request_id'],
                 subtype='success', response={} if mode == 'error' else data))
            continue
        assert frame['request']['subtype'] == 'initialize'
        catalog = {} if mode == 'error' else dict(models=[dict(value='main', displayName='模型'),
                                                         dict(value='alternate')])
        emit(type='control_response', response=dict(request_id=frame['request_id'],
                                                    subtype='success', response=catalog))
    elif kind == 'agy':
        assert frame['jsonrpc'] == '2.0'
        if method == 'initialize':
            result(protocolVersion=1, agentCapabilities=dict(sessionCapabilities=dict(close={})))
        elif method == 'session/new':
            assert frame['params']['cwd'] == os.environ['TEST_CWD']
            if mode == 'legacy':
                result(sessionId='test', models=dict(currentModelId='main', availableModels=[
                    dict(modelId='main', name='Model'), dict(modelId='alternate', name='Model')]))
            else:
                result(sessionId='test', configOptions=options())
        elif method == 'session/set_config_option':
            assert frame['params'] == dict(sessionId='test', configId='model-choice', value='alternate')
            current = 'alternate'
            result(configOptions=options())
        elif method == 'session/prompt':
            assert current == 'alternate'
            assert sys.argv[1:] == ['acp', '--dangerously-skip-permissions']
            emit(jsonrpc='2.0', method='session/update', params=dict(sessionId='test',
                 update=dict(sessionUpdate='tool_call', toolCallId='ls', kind='execute',
                             title='ls', status='completed')))
            result(stopReason='end_turn')
        else:
            assert method == 'session/close'
            assert sys.argv[1:] == ['acp']
            result()
    else:
        command = frame['type']
        if command == 'get_available_models':
            data = dict(models=[dict(provider='one', id='main', name='Model'),
                                dict(provider='two', id='main', name='Model')])
        else:
            assert command == 'get_state'
            data = dict(model=dict(provider='two', id='main'))
        emit(type='response', id=key, command=command, success=True, data=data)
'''


class ModelTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix='harnessctl-models-')
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.project = self.root / 'project'
        self.project.mkdir()
        self.log = self.root / 'native.jsonl'

    def install(self, adapter):
        package = self.root / adapter
        shutil.copytree(ROOT / 'harness' / adapter, package, ignore=shutil.ignore_patterns('__pycache__'))
        binary = package / ('claude' if adapter == 'claudecode' else adapter)
        binary.write_text(FAKE_NATIVE)
        binary.chmod(0o700)
        self.env = dict(os.environ, PATH=str(package) + os.pathsep + os.environ['PATH'],
                        TEST_CWD=str(self.project), TEST_LOG=str(self.log), PYTHONIOENCODING='ascii')
        manifest = json.loads((package / 'manifest.json').read_text())
        self.assertIn('models', manifest['commands'])
        return package

    def call(self, package, *args, mode='', cwd=None):
        return subprocess.run([package / 'harnessctl', *args], cwd=cwd or self.root,
                              env=dict(self.env, TEST_MODE=mode), timeout=8, capture_output=True,
                              text=True, encoding='utf-8')

    def query(self, package, *args, **kwargs):
        response = self.call(package, 'models', *args, **kwargs)
        self.assertEqual(response.returncode, 0, response.stderr)
        self.assertEqual(response.stderr, '')
        self.assertEqual(len(response.stdout.splitlines()), 1)
        return json.loads(response.stdout)

    def test_account_quotas_without_runs(self):
        reset = '2030-01-01T00:00:00Z'
        expected = {
            'codex': [dict(group='Fast', name='90m', remaining_percent=88, resets_at=reset),
                      dict(group='Fast', name='2d', remaining_percent=0),
                      dict(group='slow', name='extra', remaining_percent=100),
                      dict(group='slow', name='individualLimit', remaining_percent=85)],
            'claudecode': [dict(name='custom window', remaining_percent=95.15),
                           dict(name='Tasks', remaining_percent=78, resets_at=reset),
                           dict(name='blocked', remaining_percent=0)],
            'agy': [dict(group='Gemini', name='45m', remaining_percent=92.1, resets_at=reset),
                    dict(group='Other', name='rolling', remaining_percent=0)],
        }
        for adapter, limits in expected.items():
            with self.subTest(adapter=adapter):
                package = self.install(adapter)
                self.assertIn('usage', json.loads((package / 'manifest.json').read_text())['commands'])
                response = self.call(package, 'usage', '--cwd', self.project)
                self.assertEqual(response.returncode, 0, response.stderr)
                self.assertEqual(json.loads(response.stdout), dict(limits=limits))
                self.assertEqual(list(self.project.iterdir()), [])
                failed = self.call(package, 'usage', mode='error', cwd=self.project)
                self.assertEqual((failed.returncode, failed.stdout), (1, ''))
                if adapter == 'codex':
                    legacy = self.call(package, 'usage', mode='legacy', cwd=self.project)
                    self.assertEqual(json.loads(legacy.stdout), dict(limits=limits[:2]))
                if adapter == 'claudecode':
                    empty = self.call(package, 'usage', mode='empty', cwd=self.project)
                    self.assertEqual(json.loads(empty.stdout), dict(limits=[]))

    def test_discovery_and_init_before_sending(self):
        expected = {
            'codex': (['main', 'alternate'], 'alternate'),
            'claudecode': (['main', 'alternate'], None),
            'agy': (['main', 'alternate'], 'main'),
            'pi': (['one/main', 'two/main'], 'two/main'),
        }
        for adapter, (ids, default) in expected.items():
            with self.subTest(adapter=adapter):
                package = self.install(adapter)
                catalog = self.query(package, '--cwd', self.project)
                self.assertEqual(list(self.project.iterdir()), [])
                self.assertEqual([item['id'] for item in catalog['models']], ids)
                self.assertEqual(catalog['default_model'], default)
                self.assertEqual(catalog['models'][0]['name'], '模型' if adapter == 'claudecode' else 'Model')
                event = self.root / (adapter + '.jsonl')
                response = self.call(package, 'init', event, '--cwd', self.project, '--model', ids[-1])
                self.assertEqual(response.returncode, 0, response.stderr)
                self.assertEqual(event.read_bytes(), b'')
                status = self.call(package, 'status', event)
                self.assertEqual(status.returncode, 0, status.stderr)
                self.assertEqual(json.loads(status.stdout)['model'], ids[-1])
                if adapter == 'agy':
                    self.addCleanup(test_real_resources.RealResourceTests.stop, event)
                    response = self.call(package, 'send', event, 'test')
                    self.assertEqual(response.returncode, 0, response.stderr)
                    deadline = time.monotonic() + 5
                    while time.monotonic() < deadline:
                        rows = (json.loads(line) for line in event.read_text().splitlines(keepends=True)
                                if line.endswith('\n'))
                        results = [row for row in rows if row['type'] == 'result']
                        if results:
                            self.assertFalse(any(json.loads(line)['type'] == 'request'
                                                 for line in event.read_text().splitlines()))
                            self.assertEqual((results[0]['status'], results[0]['model']),
                                             ('completed', 'alternate'))
                            break
                        time.sleep(.025)
                    else:
                        self.fail('agy did not complete execution with a discovered model')

    def test_legacy_agy_uses_native_model_ids_and_closes_query_session(self):
        package = self.install('agy')
        catalog = self.query(package, cwd=self.project, mode='legacy')
        messages = [json.loads(line)['frame'] for line in self.log.read_text().splitlines()]
        self.assertEqual([frame['method'] for frame in messages], ['initialize', 'session/new', 'session/close'])
        self.assertEqual([item['id'] for item in catalog['models']], ['main', 'alternate'])
        self.assertEqual(catalog['default_model'], 'main')

    def test_empty_catalog_and_failed_page(self):
        package = self.install('codex')
        self.assertEqual(self.query(package, cwd=self.project, mode='empty'),
                         dict(models=[], default_model=None))
        for mode, reason in [('error', 'catalog unavailable'), ('loop', 'pagination cursor')]:
            response = self.call(package, 'models', cwd=self.project, mode=mode)
            self.assertEqual((response.returncode, response.stdout), (1, ''))
            self.assertIn(reason, response.stderr)

    def test_missing_directory_and_missing_catalog(self):
        package = self.install('claudecode')
        response = self.call(package, 'models', '--cwd', self.root / 'missing')
        self.assertEqual((response.returncode, response.stdout), (2, ''))
        self.assertFalse(self.log.exists())
        response = self.call(package, 'models', cwd=self.project, mode='error')
        self.assertEqual((response.returncode, response.stdout), (1, ''))
        self.assertIn('models list', response.stderr)

    def test_timeout_reaps_native_process(self):
        package = self.install('codex')
        helper = package / 'lib/model_query.py'
        helper.write_text(helper.read_text().replace('QUERY_SECONDS = 15', 'QUERY_SECONDS = .5'))
        response = self.call(package, 'models', cwd=self.project, mode='timeout')
        self.assertEqual((response.returncode, response.stdout), (1, ''))
        self.assertIn('timed out', response.stderr)
        pid = json.loads(self.log.read_text())['pid']
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)

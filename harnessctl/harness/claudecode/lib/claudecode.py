"""Claude Code stream-json control adapter.

Busy input is sent to the native queue and bound only on consumption receipts.
User replay alone is receipt, never proof of consumption.
"""
import json
import time
import uuid

from model_query import model_catalog, model_entry, model_rows, open_query

NAME = 'claudecode'
BINARY = 'claude'
# Claude Code 2.1.316 exposes command_lifecycle and user_message_uuids.
# These identify consumed inputs, including those folded between tool rounds.
STEER_WHILE_BUSY = True


def stream_argv():
    return [BINARY, '-p', '--input-format', 'stream-json', '--output-format', 'stream-json', '--verbose']


def argv(config):
    args = stream_argv() + ['--replay-user-messages', '--permission-mode', 'bypassPermissions',
                            '--permission-prompt-tool', 'stdio', '--include-partial-messages']
    from pathlib import Path
    resources = Path(config['resources_dir'])
    if config['resources']['agents'] is not None:
        args += ['--append-system-prompt-file', str(resources/'agents.md')]
    if config['resources']['skills']:
        args += ['--plugin-dir', str(resources/'native')]
    if config['resume']:
        args += ['--resume', config['resume']]
    if config['model']:
        args += ['--model', config['model']]
    return args


def initialize_request(key):
    return dict(type='control_request', request_id=key, request=dict(subtype='initialize'))


def initialize(r):
    r.claude_writes = {}
    r.claude_interrupt = False
    key = 'ctl:init'
    r.pending[key] = ('initialize', None, time.monotonic())
    r.write(initialize_request(key))
    # Claude starts the native session only after its first user message.
    r.thread = r.config.get('resume') or 'pending'


def query_control(query, request):
    query.write(request)
    frame = query.receive(lambda item: item.get('type') == 'control_response'
                          and isinstance(item.get('response'), dict)
                          and item['response'].get('request_id') == request['request_id'])
    response = frame['response']
    if response.get('subtype') != 'success' or not isinstance(response.get('response'), dict):
        raise ValueError('Claude control query failed: ' + request['request']['subtype'])
    return response['response']


def usage(cwd):
    with open_query(stream_argv(), cwd) as query:
        query_control(query, initialize_request('ctl:init'))
        # Skip local transcript scanning. Only subscription limits are relevant.
        data = query_control(query, dict(type='control_request', request_id='ctl:usage',
                                         request=dict(subtype='get_usage', skip_behaviors=True)))
    if data.get('rate_limits_available') is False:
        return dict(limits=[])
    windows = data.get('rate_limits')
    if not isinstance(windows, dict):
        raise ValueError('Claude returned invalid rate limits')
    limits = []
    for key, value in windows.items():
        for window in value if isinstance(value, list) else [value]:
            if not isinstance(window, dict) or window.get('is_enabled') is False:
                continue
            # The CLI may report a blocked window as 100 with a precise value just below 100.
            used = window.get('utilization')
            precise = window.get('utilization_precise')
            if used != 100 and precise is not None:
                used = precise
            if used is None:
                continue
            if type(used) not in (float, int) or not 0 <= used <= 100:
                raise ValueError('Invalid Claude quota percentage')
            name = window.get('display_name') or key.replace('_', ' ')
            limit = dict(name=name, remaining_percent=round(100 - used, 6))
            if window.get('resets_at'):
                limit['resets_at'] = window['resets_at']
            limits.append(limit)
    return dict(limits=limits)


def models(cwd):
    with open_query(stream_argv(), cwd) as query:
        response = query_control(query, initialize_request('ctl:models'))
    rows = model_rows(response, 'models')
    return model_catalog(model_entry(row.get('value'), row.get('displayName'), row.get('description'))
                         for row in rows)


def write_user(r, item, priority):
    # CLI UUID fields must remain UUIDs even when the caller uses a named ID.
    native_id = str(uuid.uuid4())
    r.claude_writes[native_id] = item
    r.write(dict(type='user', uuid=native_id, message=dict(role='user', content=item['text']),
                 parent_tool_use_id=None, session_id='' if r.thread == 'pending' else r.thread,
                 priority=priority))


def start_turn(r, item):
    r.turn = 'turn_' + str(uuid.uuid4())
    r.starting = False
    r.log('execution.started', evidence='adapter_submission')
    write_user(r, item, 'next')
    item['started_turn'] = r.turn


def steer(r, item):
    write_user(r, item, 'next')
    # No input.delivered yet: writing stdin is not proof of native delivery.


def cancel(r, drop_queued=False):
    if drop_queued:
        for native_id, item in r.claude_writes.items():
            if not item.get('delivered'):
                key = 'ctl:withdraw:' + native_id
                r.pending[key] = ('cancel_async_message', item, time.monotonic())
                r.write(dict(type='control_request', request_id=key,
                             request=dict(subtype='cancel_async_message', message_uuid=native_id)))
    if not r.turn:
        return
    r.claude_interrupt = True
    key = 'ctl:interrupt:' + str(uuid.uuid4())
    r.write(dict(type='control_request', request_id=key,
                 request=dict(subtype='interrupt', cancel_queued=drop_queued)))
    r.pending[key] = ('interrupt', None, time.monotonic())


def reply(r, request, answer):
    from runtime import question_answers
    native = request['native']
    body = native['request']
    if request['kind'] == 'permission':
        answer = answer.strip()
        if answer == 'allow':
            result = dict(behavior='allow', updatedInput=body.get('input', {}))
        elif answer == 'deny':
            result = dict(behavior='deny', message='Denied by caller')
        else:
            from runtime import Rejected
            raise Rejected('approval answer must be allow or deny', 2)
    else:
        answers = question_answers(request, answer)
        updated = dict(body.get('input', {}))
        updated['answers'] = {q['question']: ', '.join(answers[public['id']])
                              for q, public in zip(body['input']['questions'], request['public']['questions'])}
        result = dict(behavior='allow', updatedInput=updated)
    r.write(dict(type='control_response', response=dict(subtype='success',
                 request_id=native['request_id'], response=result)))


def decline(r, native):
    r.write(dict(type='control_response', response=dict(subtype='error',
                 request_id=native['request_id'], error='Execution cancelled')))


def consumed(r, item, native):
    if item.get('resolved') or item.get('cancelled') or item.get('delivered'):
        return
    item['native_queued'] = False
    if not r.turn:
        # The previous result won the race: native now starts a new interaction.
        from runtime import identity
        r.turn = 'turn_' + identity()
        r.active_run_id = identity()
        r.work_model = None
        r.work_inputs = []
        r.messages = {}
        r.message_order = []
        r.work_usage = None
        r.work_cost = None
        r.last_error = None
        r.log('execution.started', evidence='native_consumption', native=native)
    outcome = 'started_turn' if item.get('started_turn') or not r.work_inputs else 'injected'
    r.delivered(item, outcome, native, turn=r.turn, evidence='native_consumption')


def before_finished(r, native):
    # Initial inputs are already bound when submitted. Supplemental inputs must
    # have a consumption receipt; neither stdin writes nor replay prove it.
    for item in r.claude_writes.values():
        if native is not None and item.get('started_turn') == r.turn and not item.get('delivered'):
            consumed(r, item, native)


def frame(r, f):
    typ = f.get('type')
    # Results list all inputs consumed in this native interaction; assistant /
    # stream frames may carry the same correlation before the final result.
    ids = f.get('user_message_uuids')
    if not isinstance(ids, list):
        ids = [f.get('user_message_uuid')]
    for key in ids:
        item = r.claude_writes.get(key) if isinstance(key, str) else None
        if item:
            consumed(r, item, f)
    if typ == 'command_lifecycle':
        item = r.claude_writes.get(f.get('command_uuid'))
        if item:
            item['native_queued'] = f.get('state') == 'queued' and not item.get('resolved')
            r.log('input.lifecycle', state=f.get('state'), input_id=item['id'], native=f)
            if f.get('state') == 'started':
                consumed(r, item, f)
            elif f.get('state') in ('cancelled', 'discarded', 'refused') and not item.get('delivered'):
                r.dropped(item, 'cancelled' if f['state'] == 'cancelled' else f['state'])
        return
    if typ == 'control_response':
        response = f.get('response', {})
        pending = r.pending.pop(response.get('request_id'), None)
        if pending and pending[0] == 'interrupt':
            r.log('control.response', operation='interrupt', native=f)
        if pending and pending[0] == 'initialize' and response.get('subtype') == 'error':
            raise RuntimeError('Claude control initialization failed: ' + str(response.get('error')))
        if pending and pending[0] == 'interrupt' and response.get('subtype') == 'error':
            r.claude_interrupt = False
            r.cancelling = False
            r.log('native.error', level='error', message=str(response.get('error')), native=f)
        return
    if typ == 'system' and f.get('subtype') == 'init':
        r.thread = f['session_id']
        r.model(f.get('model'), session=True)
        r.native_ready(f)
    elif typ == 'user':
        item = r.claude_writes.get(f.get('uuid'))
        if item:
            item['observed'] = True
            r.log('input.observed', input_id=item['id'], evidence='user_replay', native=f)
            if item.get('started_turn'):
                r.delivered(item, 'started_turn', f, turn=item['started_turn'], evidence='user_replay')
        content = f.get('message', {}).get('content', [])
        if isinstance(content, list):
            for block in content:
                if block.get('type') == 'tool_result':
                    r.log('tool.finished', turn=r.turn, tool=block.get('tool_use_id'),
                           status='failed' if block.get('is_error') else 'completed', native=f)
                    r.trace.finish_tool(block.get('tool_use_id'), failed=block.get('is_error') is True)
    elif typ == 'assistant':
        # A next-priority input can create a further native turn after a result.
        if not r.turn:
            r.turn = 'turn_' + str(uuid.uuid4())
            r.log('execution.started', evidence='assistant_output', native=f)
        if not f.get('parent_tool_use_id'):
            r.model(f.get('message', {}).get('model'))
        blocks = f.get('message', {}).get('content', [])
        message_id = f.get('message', {}).get('id') or f.get('uuid')
        for index, block in enumerate(blocks):
            if block.get('type') == 'thinking' and not f.get('parent_tool_use_id'):
                r.trace.thinking(block.get('thinking'), (message_id, index), complete=True)
        texts = [block.get('text', '') for block in blocks if block.get('type') == 'text']
        if not all(isinstance(text, str) for text in texts):
            raise ValueError('native complete message must contain string text blocks')
        if texts:
            r.message(''.join(texts), message_id)
        for block in blocks:
            if block.get('type') == 'tool_use':
                r.log('tool.started', turn=r.turn, tool=block.get('id'), title=block.get('name'), status='running', native=f)
                r.trace.remember_tool(block.get('id'), block.get('name'), block.get('input'))
    elif typ == 'stream_event':
        event = f.get('event', {})
        if event.get('type') == 'message_start':
            r.claude_stream_key = event.get('message', {}).get('id')
            if not f.get('parent_tool_use_id'):
                r.model(event.get('message', {}).get('model'))
        if event.get('type') == 'content_block_delta':
            delta = event.get('delta', {})
            stream_key = getattr(r, 'claude_stream_key', None)
            if delta.get('type') == 'text_delta':
                r.chunk(delta['text'], stream_key)
            elif delta.get('type') == 'thinking_delta' and not f.get('parent_tool_use_id'):
                r.trace.thinking(delta.get('thinking'), (stream_key, event.get('index')))
    elif typ == 'result':
        if not r.turn:
            r.turn = 'turn_' + str(uuid.uuid4())
            r.log('execution.started', evidence='result', native=f)
        models = f.get('modelUsage')
        if r.work_model is None and isinstance(models, dict) and len(models) == 1:
            r.model(next(iter(models)))
        raw = f.get('usage')
        counts = None if raw is None else dict(input_tokens=raw.get('input_tokens',0)+raw.get('cache_read_input_tokens',0)+raw.get('cache_creation_input_tokens',0),output_tokens=raw.get('output_tokens',0),cache_read_tokens=raw.get('cache_read_input_tokens',0),cache_write_tokens=raw.get('cache_creation_input_tokens',0))
        r.usage(counts, f.get('total_cost_usd'))
        status = 'interrupted' if r.claude_interrupt else 'failed' if f.get('is_error') else 'completed'
        r.claude_interrupt = False
        r.finished(status, f, output=f.get('result'), error='; '.join(f.get('errors', [])) or None)
    elif typ == 'control_request':
        body = f.get('request', {})
        if body.get('subtype') == 'can_use_tool':
            if body.get('tool_name') == 'AskUserQuestion':
                from runtime import question_specs
                r.open_request(f, 'question', 'Please answer the questions',
                               question_specs(body.get('input', {}).get('questions', [])))
            else:
                command = body.get('input', {}).get('command')
                r.open_request(f, 'permission', command or body.get('tool_name', 'Tool execution'))
        else:
            r.write(dict(type='control_response', response=dict(subtype='error',
                         request_id=f['request_id'], error='Unsupported native request')))
            r.log('native.error', level='error', message='Unsupported native request', native=f)
    elif typ == 'user_message_rejected':
        item = r.claude_writes.get(f.get('uuid'))
        if item:
            r.dropped(item, f.get('reason', 'native_rejected'))

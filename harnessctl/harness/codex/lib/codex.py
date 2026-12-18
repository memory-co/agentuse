"""Codex app-server JSON-RPC adapter."""
from datetime import datetime, timezone

from model_query import NativeRPCError, model_catalog, model_entry, model_rows, open_query
from process_events import first_text

NAME = 'codex'
BINARY = 'codex'
STEER_WHILE_BUSY = True


def argv(config):
    # Tool shells must preserve the caller's session-scoped executable path.
    # Login startup files may replace PATH before the command is resolved.
    args = [BINARY, 'app-server', '--listen', 'stdio://',
            '-c', 'allow_login_shell=false',
            '-c', 'shell_environment_policy.inherit="all"']
    if config['model']:
        import json
        args += ['-c', 'model=' + json.dumps(config['model'])]
    return args


def open_thread(r):
    params = dict(cwd=r.config['cwd'], approvalPolicy='never', sandbox='danger-full-access')
    if r.config['resources']['agents'] is not None:
        from pathlib import Path
        params['developerInstructions'] = (Path(r.config['resources_dir'])/'agents.md').read_text(encoding='utf8')
    resume = r.config.get('resume')
    if resume:
        params['threadId'] = resume
    r.request('thread/resume' if resume else 'thread/start', params)


def initialize_params():
    return dict(clientInfo=dict(name='harnessctl', version='0.5.5'),
                capabilities=dict(experimentalApi=True))


def initialize(r):
    r.request('initialize', initialize_params())


def voices(cwd):
    with open_query(argv(dict(model=None)), cwd) as query:
        query.rpc('initialize', initialize_params())
        query.write(dict(method='initialized', params={}))
        catalog = query.rpc('thread/realtime/listVoices', {}).get('voices')
        voices = catalog.get('v3') if isinstance(catalog, dict) else None
        if not isinstance(voices, list) or not all(isinstance(v, str) and v for v in voices):
            raise ValueError('Codex did not return a v3 voice catalog')
        return dict(voices=voices, transport='webrtc')


def usage(cwd):
    with open_query(argv(dict(model=None)), cwd) as query:
        query.rpc('initialize', initialize_params())
        query.write(dict(method='initialized', params={}))
        data = query.rpc('account/rateLimits/read', {})
    # The legacy single bucket mirrors one entry in the multi-bucket view.
    buckets = data.get('rateLimitsByLimitId') or {'': data.get('rateLimits')}
    if not isinstance(buckets, dict) or not all(isinstance(b, dict) for b in buckets.values()):
        raise ValueError('Codex returned invalid rate limits')
    limits = []
    for key, bucket in buckets.items():
        for field, window in bucket.items():
            if not isinstance(window, dict):
                continue
            percent = window.get('remainingPercent')
            if percent is None:
                percent = window.get('usedPercent')
                if percent is None:
                    continue
                if type(percent) in (int, float):
                    percent = 100 - percent
            if type(percent) not in (int, float) or not 0 <= percent <= 100:
                raise ValueError('Invalid Codex quota percentage')
            minutes = window.get('windowDurationMins')
            name = field
            if type(minutes) is int and minutes > 0:
                for size, suffix in ((1440, 'd'), (60, 'h'), (1, 'm')):
                    if minutes % size == 0:
                        name = str(minutes // size) + suffix
                        break
            limit = dict(name=name, remaining_percent=round(percent, 6))
            group = bucket.get('limitName') or bucket.get('limitId') or key
            if group:
                limit['group'] = group
            reset = window.get('resetsAt')
            if type(reset) is int and 0 < reset < 253402300800:
                limit['resets_at'] = datetime.fromtimestamp(reset, timezone.utc).isoformat().replace('+00:00', 'Z')
            limits.append(limit)
    return dict(limits=limits)


def models(cwd):
    entries, catalog_defaults, cursors = [], set(), set()
    with open_query(argv(dict(model=None)), cwd) as query:
        query.rpc('initialize', initialize_params())
        query.write(dict(method='initialized', params={}))
        cursor = None
        while True:
            page = query.rpc('model/list', dict(includeHidden=False, cursor=cursor))
            for row in model_rows(page, 'data'):
                if row.get('hidden') is True:
                    continue
                entry = model_entry(row.get('model'), row.get('displayName'), row.get('description'))
                entries.append(entry)
                if row.get('isDefault') is True:
                    catalog_defaults.add(entry['id'])
            cursor = page.get('nextCursor')
            if cursor is None:
                break
            if not isinstance(cursor, str) or not cursor or cursor in cursors:
                raise ValueError('Codex model/list returned an invalid pagination cursor')
            cursors.add(cursor)
        default = None
        if entries:
            try:
                config = query.rpc('config/read', dict(cwd=str(cwd), includeLayers=False)).get('config')
            except NativeRPCError:
                config = None
            if isinstance(config, dict):
                default = config.get('model')
                if default is None and len(catalog_defaults) == 1:
                    default = next(iter(catalog_defaults))
        return model_catalog(entries, default)


def text(value):
    return [dict(type='text', text=value, text_elements=[])]


def start_turn(r, item):
    r.request('turn/start', dict(threadId=r.thread, input=text(item['text'])), item)


def steer(r, item):
    item['expected_turn'] = r.turn
    r.request('turn/steer', dict(threadId=r.thread, expectedTurnId=r.turn, input=text(item['text'])), item)


def cancel(r, drop_queued=False):
    if r.turn:
        r.request('turn/interrupt', dict(threadId=r.thread, turnId=r.turn))
    elif r.starting:
        r.cancel_starting = True


def reply(r, request, answer):
    from runtime import question_answers
    native = request['native']
    if request['kind'] == 'permission':
        answer = answer.strip()
        if answer not in ('allow', 'deny'):
            from runtime import Rejected
            raise Rejected('approval answer must be allow or deny', 2)
        result = dict(decision='accept' if answer == 'allow' else 'decline')
    else:
        answers = question_answers(request, answer)
        result = dict(answers={key: dict(answers=value) for key, value in answers.items()})
    r.write(dict(id=native['id'], result=result))


def decline(r, native):
    r.write(dict(id=native['id'], error=dict(code=-32800, message='Execution cancelled')))


def before_finished(r, native):
    pass


def trace_tool(r, item):
    key = item.get('id')
    kind = item.get('type')
    if kind == 'commandExecution':
        r.trace.remember_tool(key, kind, action='command', title=item.get('command'))
    elif kind == 'fileChange':
        paths = [change['path'] for change in item.get('changes', [])
                 if isinstance(change, dict) and isinstance(change.get('path'), str)]
        r.trace.remember_tool(key, kind, action='edit', title=', '.join(paths))
    elif kind == 'webSearch':
        action = item.get('action') or {}
        url = action.get('url') if isinstance(action, dict) else None
        r.trace.remember_tool(key, kind, action='browse', title=first_text(url, item.get('query')), links=(url,))
    else:
        r.trace.remember_tool(key, item.get('tool'), item.get('arguments'))
    code = item.get('exitCode')
    r.trace.finish_tool(key, failed=item.get('status') in ('failed', 'declined', 'interrupted')
                        or (type(code) is int and code != 0))


def async_questions(item):
    # request_user_input_async emits a notification, with no RPC id to reply to.
    questions = item.get('questions')
    if item.get('delivery') != 'async' or not isinstance(questions, list):
        return []
    specs = []
    for i, q in enumerate(questions, 1):
        if not isinstance(q, dict) or not isinstance(q.get('title'), str) or not q['title'].strip():
            return []
        options = q.get('options') or []
        if not isinstance(options, list) or not all(isinstance(o, str) and o.strip() for o in options):
            return []
        specs.append(dict(id=f'q{i}', text=q['title'], header='', multiple=False,
                          options=[dict(label=o, description='') for o in options]))
    return specs


def frame(r, f):
    method = f.get('method')
    if method and 'id' in f:
        params = f.get('params', {})
        approval = method in ('item/commandExecution/requestApproval', 'item/fileChange/requestApproval')
        if approval:
            r.open_request(f, 'permission', params.get('command') or params.get('reason') or method)
        elif method == 'item/tool/requestUserInput':
            from runtime import question_specs
            r.open_request(f, 'question', 'Please answer the questions', question_specs(params.get('questions', []), True))
        else:
            r.write(dict(id=f['id'], error=dict(code=-32601, message='Unsupported native request')))
            r.log('native.error', level='error', message='Unsupported native request: ' + method, native=f)
        return
    if 'id' in f:
        pending = r.pending.pop(f['id'], None)
        if pending is None:
            return
        method, item, _ = pending
        if method == 'thread/read':
            r.voice_probe = None
            r.voice_check = None
            if r.voice_handoffs and not r.turn:
                thread = (f.get('result') or {}).get('thread', {})
                if (thread.get('status') or {}).get('type') == 'active':
                    import time
                    r.voice_check = time.monotonic() + 3
                else:
                    r.recovering = True
            return
        if method.startswith('thread/realtime/'):
            if f.get('error') and r.voice is item:
                item.finish(error=f['error'].get('message') or 'voice request failed')
            return
        if item is not None and item.get('cancelled') and method == 'turn/steer':
            return
        if f.get('error'):
            reason = f['error'].get('message', 'native request failed')
            if method == 'turn/steer':
                r.log('input.rejected', input_id=item['id'], reason=reason, native=f)
                # Retry as a new turn only for the documented idle race, never
                # for auth errors or arbitrary backend failures.
                if 'no active turn' in reason.lower() or 'expected active turn' in reason.lower():
                    r.requeue(item)
                else:
                    r.dropped(item, reason)
            elif method == 'turn/start':
                r.finished('failed', f, error=reason)
            elif method == 'turn/interrupt':
                r.cancelling = False
                r.log('native.error', level='error', message=reason, native=f)
            else:
                raise RuntimeError(method + ': ' + reason)
            return
        result = f.get('result', {})
        if method == 'initialize':
            r.write(dict(method='initialized', params={}))
            if r.config['resources']['skills']:
                from pathlib import Path
                r.request('skills/extraRoots/set', dict(extraRoots=[str(Path(r.config['resources_dir'])/'skills')]))
            else:
                open_thread(r)
        elif method == 'skills/extraRoots/set':
            r.request('skills/list', dict(cwds=[r.config['cwd']], forceReload=True))
        elif method == 'skills/list':
            from pathlib import Path
            root = Path(r.config['resources_dir'])/'skills'
            found = {skill['name'] for group in result.get('data', []) for skill in group.get('skills', [])
                     if skill.get('enabled', True) and root in Path(skill.get('path', '')).parents}
            expected = {skill['name'] for skill in r.config['resources']['skills']}
            if not expected <= found:
                raise RuntimeError('native Codex did not discover configured skills: '+','.join(sorted(expected-found)))
            open_thread(r)
        elif method in ('thread/start', 'thread/resume'):
            if method == 'thread/resume' and r.config.get('resume') != result['thread']['id']:
                raise RuntimeError('Codex resumed a different native thread')
            r.thread = result['thread']['id']
            r.model(result.get('model'), session=True)
            r.native_ready(f)
            if method == 'thread/resume':
                from voice import resumed
                resumed(r, result['thread'].get('turns', []))
            r.drain()
        elif method == 'turn/start':
            r.turn = result['turn']['id']
            r.seen_turns.add(r.turn)
            r.starting = False
            r.log('execution.started', evidence='rpc_response', native=f)
            r.delivered(item, 'started_turn', f, turn=r.turn, evidence='rpc_response')
            if getattr(r, 'cancel_starting', False):
                r.cancel_starting = False
                cancel(r)
        elif method == 'turn/interrupt':
            r.log('control.response', operation='interrupt', native=f)
        elif method == 'turn/steer':
            turn = result.get('turnId')
            if not turn or turn != item.get('expected_turn'):
                r.dropped(item, 'missing or mismatched turnId in steer response')
            else:
                r.delivered(item, 'injected', f, turn=turn, evidence='rpc_response')
        return
    p = f.get('params', {})
    if method == 'error':
        r.log('native.error', level='error', message=p.get('error', {}).get('message', 'backend error'), native=f)
        return
    if p.get('threadId') and p['threadId'] != r.thread:
        return
    if method and method.startswith('thread/realtime/'):
        if r.voice and r.voice.sent and p.get('threadId') == r.thread:
            r.voice.notify(method, p)
        return
    if r.voice_handoffs and p.get('threadId') == r.thread:
        from voice import bind_delegation
        if method in ('item/started', 'item/completed'):
            bind_delegation(r, p.get('turnId'), p.get('item', {}))
        elif method in ('turn/started', 'turn/completed'):
            turn = p['turn']
            for msg in turn.get('items', []):
                if bind_delegation(r, turn.get('id'), msg):
                    break
    # A repeated completion or a late item cannot finish or write into
    # the next run, even while its turn/start RPC is still in flight.
    if p.get('turnId') and p['turnId'] != r.turn and (r.turn or p['turnId'] in r.seen_turns):
        return
    if r.voice_handoffs and not r.turn and method and method.startswith('item/'):
        return
    if method == 'thread/settings/updated':
        r.model(p.get('threadSettings', {}).get('model'), session=True)
    elif method == 'model/rerouted':
        if r.turn and p.get('turnId') == r.turn:
            r.model(p.get('toModel'))
    elif method == 'turn/completed':
        turn = p.get('turn', {})
        if not r.turn or turn.get('id') != r.turn:
            return
        status = turn.get('status', 'failed')
        if status not in ('completed', 'interrupted', 'failed'):
            status = 'failed'
        r.finished(status, f, error=(turn.get('error') or {}).get('message'))
    elif method == 'item/agentMessage/delta':
        if (r.turn, p.get('itemId')) not in r.deferred_items:
            r.chunk(p.get('delta', ''), p.get('itemId'))
    elif method == 'item/reasoning/summaryTextDelta' and r.turn and p.get('turnId') == r.turn:
        r.trace.thinking(p.get('delta'), (p.get('itemId'), p.get('summaryIndex')))
    elif method in ('item/started', 'item/completed'):
        item = p.get('item', {})
        if item.get('type') == 'agentMessage' and method == 'item/completed':
            key = item.get('id')
            if (r.turn, key) in r.deferred_items:
                return
            questions = async_questions(item)
            if questions and key and r.turn and p.get('turnId') == r.turn and r.can_defer_question():
                r.mark_deferred_item(key)
                r.open_request(f, 'question', 'Please answer the questions', questions)
            else:
                r.message(item.get('text', ''), item.get('id'))
        elif item.get('type') in ('commandExecution','fileChange','mcpToolCall','webSearch'):
            from events import tool_status
            r.log('tool.started' if method == 'item/started' else 'tool.finished',
                   turn=p.get('turnId'), tool=item.get('id'), title=item.get('command',item.get('type')),
                   status=tool_status(item.get('status'), 'running' if method == 'item/started' else 'unknown'), native=f)
            if method == 'item/completed' and r.turn and p.get('turnId') == r.turn:
                trace_tool(r, item)
        elif (item.get('type') == 'reasoning' and method == 'item/completed'
              and r.turn and p.get('turnId') == r.turn):
            for index, summary in enumerate(item.get('summary') or []):
                r.trace.thinking(summary, (item.get('id'), index), complete=True)
        elif item.get('type') == 'userMessage':
            r.log('input.observed', native=f)
    elif method == 'turn/plan/updated':
        from events import plan_steps
        r.log('plan', steps=plan_steps(p.get('plan', [])), native=f)
    elif method == 'thread/tokenUsage/updated':
        raw = p.get('tokenUsage')
        # total is cumulative across the session; never bill it again as this turn.
        counts = raw.get('last') if raw else None
        r.usage(None if counts is None else dict(input_tokens=counts.get('inputTokens',0), output_tokens=counts.get('outputTokens',0),cache_read_tokens=counts.get('cachedInputTokens',0),cache_write_tokens=counts.get('cacheWriteInputTokens',0)))

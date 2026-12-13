#!/usr/bin/env python3
"""Deterministic native protocol fixture, never calls a model."""
import json
import os
from pathlib import Path
import sys
import time
import threading

if '--version' in sys.argv:
    print('fake 1.0.0')
    raise SystemExit
log = os.environ.get('HARNESSCTL_TEST_LOG')
if log:
    with open(log, 'a') as output:
        output.write(json.dumps(dict(argv=sys.argv))+'\n')
claude = os.path.basename(sys.argv[0]) == 'claude'
offer = ''
delegation = dict(type='userMessage', content=[dict(type='text', text=(
    '<realtime_delegation>\n  <input>Check directory</input>\n</realtime_delegation>'))])
turn = None
count = 0
initialized = False
extra_roots = []
last_output = ""
claude_inputs = []
claude_gated = False
claude_extra = []
claude_deferred = None


def emit(value):
    global last_output
    if value.get('type')=='assistant':
        texts=[b.get('text') for b in value.get('message',{}).get('content',[]) if b.get('type')=='text' and isinstance(b.get('text'),str)]
        if texts:last_output=''.join(texts)
    print(json.dumps(value), flush=True)


def finish(status='completed',output=None):
    global turn,last_output,claude_inputs,claude_gated
    if claude:
        emit(dict(type='result', subtype='success', is_error=False, result=output if output is not None else last_output or 'OK', usage={'input_tokens': 2},user_message_uuids=list(claude_inputs)))
    else:
        emit(dict(method='turn/completed', params=dict(threadId='native-session', turn=dict(id=turn, status=status))))
    turn = None
    claude_inputs = []
    claude_gated = False
    last_output = ""


for line in sys.stdin:
    f = json.loads(line)
    if log:
        with open(log, 'a') as output:
            output.write(json.dumps(dict(frame=f))+'\n')
    if claude:
        if f.get('type') == 'control_request':
            emit(dict(type='control_response', response=dict(subtype='success', request_id=f['request_id'], response={})))
            if f['request']['subtype'] == 'interrupt' and turn:
                finish('interrupted')
        elif f.get('type') == 'control_response':
            if claude_deferred:
                claude_inputs.append(claude_deferred['uuid'])
                emit(dict(type='command_lifecycle',command_uuid=claude_deferred['uuid'],state='started'))
                claude_deferred = None
            if f.get('response',{}).get('response',{}).get('updatedInput',{}).get('answers') is not None:
                assert f['response']['response']['updatedInput']['answers'] == {'Which language?': 'Go'}
            emit(dict(type='assistant', message=dict(content=[dict(type='text', text='answered')])))
            finish()
        elif f.get('type') == 'user':
            if not initialized:
                emit(dict(type='system', subtype='init', session_id='native-session', model=os.environ.get('HARNESSCTL_TEST_MODEL')))
                initialized = True
            text = f['message']['content']
            if '\n\n# Current message\n' in text:text=text.split('\n\n# Current message\n',1)[1]
            emit(dict(type='command_lifecycle',command_uuid=f['uuid'],state='queued'))
            emit(f)  # replay alone is not proof of consumption
            if text == 'deferred-question' and turn:
                claude_deferred = f
                emit(dict(type='control_request', request_id='deferred-permission', request=dict(subtype='can_use_tool', tool_name='Bash', input=dict(command='echo continue'))))
                continue
            if text == 'reject-steer':
                emit(dict(type='command_lifecycle',command_uuid=f['uuid'],state='refused'))
                continue
            if text == 'race' and turn:
                finish()
            turn = turn or 'active'
            claude_inputs.append(f['uuid'])
            emit(dict(type='command_lifecycle',command_uuid=f['uuid'],state='started'))
            if claude_gated:
                claude_extra.append(text)
                continue
            if text == 'gated':
                claude_gated = True
                claude_extra.clear()
                def gated():
                    gate=Path(os.environ['HARNESSCTL_TEST_RELEASE'])
                    while not gate.exists():time.sleep(.01)
                    emit(dict(type='assistant',message=dict(id='gated-message',content=[dict(type='text',text='gated done' + ''.join(' '+x for x in claude_extra))])))
                    finish()
                threading.Thread(target=gated,daemon=True).start()
            elif text.startswith('model:'):
                model = text.split(':', 1)[1]
                emit(dict(type='assistant', message=dict(model=model, content=[dict(type='text', text=text)])))
                # A child agent's model must not replace the primary response model.
                emit(dict(type='assistant', parent_tool_use_id='child-tool', message=dict(model='child-model', content=[])))
                finish()
            elif text == 'process-trace':
                emit(dict(type='stream_event', event=dict(type='message_start', message=dict(id='trace-msg'))))
                emit(dict(type='stream_event', event=dict(type='content_block_delta', index=0,
                          delta=dict(type='thinking_delta', thinking='Read the release notes. '))))
                emit(dict(type='assistant', message=dict(id='trace-msg', content=[
                    dict(type='thinking', thinking='Read the release notes. '),
                    dict(type='redacted_thinking', data='PRIVATE_REASONING'),
                    dict(type='tool_use', id='read-tool', name='Read', input=dict(file_path='README.md')),
                ])))
                emit(dict(type='user', message=dict(content=[dict(type='tool_result', tool_use_id='read-tool')])))
                emit(dict(type='assistant', message=dict(id='answer', content=[dict(type='text', text='Reviewed.')])))
                finish()
            elif text == 'environment':
                emit(dict(type='assistant',message=dict(content=[dict(type='text',text=os.environ.get('AGENTUSE_RUN',''))])))
                finish()
            elif text == 'ask':
                emit(dict(type='control_request', request_id='question-1', request=dict(subtype='can_use_tool', tool_name='AskUserQuestion', input=dict(questions=[dict(header='Language',question='Which language?',options=[dict(label='Go',description='Go language')],multiSelect=False)]))))
            elif text == 'invalid-event':
                emit(dict(type='assistant',message=dict(content=[dict(type='text',text=42)])))
            elif text == 'multi-text':
                emit(dict(type='assistant',message=dict(id='multi-1',content=[dict(type='text',text='first '),dict(type='text',text='second')])) )
                emit(dict(type='result',subtype='success',is_error=False,usage={'input_tokens':1}))
                turn=None
            elif text == 'stream-only':
                for part in ('stream',' complete'):
                    emit(dict(type='stream_event',event=dict(type='content_block_delta',delta=dict(type='text_delta',text=part))))
                finish(output='stream complete')
            elif text == 'events':
                emit(dict(type='stream_event',event=dict(type='content_block_delta',delta=dict(type='text_delta',text='delta'))))
                emit(dict(type='assistant',message=dict(content=[dict(type='tool_use',id='tool-1',name='Bash')])))
                emit(dict(type='user',message=dict(content=[dict(type='tool_result',tool_use_id='tool-1',is_error=False)])))
                finish(output='delta')
            elif text == 'question':
                emit(dict(type='control_request', request_id='approval-1', request=dict(subtype='can_use_tool', tool_name='Bash', input=dict(command='echo OK'))))
            elif text not in ('hold', 'starting_hold'):
                emit(dict(type='assistant', message=dict(content=[dict(type='text', text=text)])))
                finish()
    else:
        method = f.get('method')
        if method == 'initialize':
            emit(dict(id=f['id'], result={}))
        elif method == 'skills/extraRoots/set':
            extra_roots = f['params']['extraRoots']
            emit(dict(id=f['id'], result={}))
        elif method == 'skills/list':
            skills = [dict(name=p.parent.name, path=str(p), enabled=True) for root in extra_roots for p in Path(root).glob('*/SKILL.md')]
            emit(dict(id=f['id'], result=dict(data=[dict(cwd=f['params']['cwds'][0], skills=skills, errors=[])])))
        elif method in ('thread/start','thread/resume'):
            turns = []
            if method == 'thread/resume' and log and Path(log + '.saved').exists():
                turns.append(dict(id='native-task', status='completed', items=[
                    delegation, dict(type='agentMessage', id='done', text='Checked')]))
            emit(dict(id=f['id'], result=dict(thread=dict(id='native-session', turns=turns), model=os.environ.get('HARNESSCTL_TEST_MODEL'))))
        elif method == 'thread/realtime/listVoices':
            emit(dict(id=f['id'], result=dict(voices=dict(v3=['maple']))))
        elif method == 'thread/realtime/start':
            params = f['params']
            assert params['threadId'] == 'native-session' and params['version'] == 'v3'
            assert params['outputModality'] == 'audio' and params['transport']['type'] == 'webrtc'
            offer = params['transport']['sdp']
            if 's=reject' in offer:
                emit(dict(id=f['id'], error=dict(message='denied')))
                continue
            emit(dict(id=f['id'], result={}))
            def notify(name, **fields):
                emit(dict(method='thread/realtime/'+name, params=dict(threadId='native-session', **fields)))
            if 's=auth' in offer:
                notify('error', message='denied')
                continue
            notify('sdp', sdp='private-answer')
            notify('started', version='v3')
            if 's=task' in offer:
                if 'task-disconnect' in offer:
                    # Emit the handoff only after the local voice socket is gone.
                    continue
                if 'task-multiple' in offer or 'task-ambiguous' in offer:
                    notify('itemAdded', item=dict(type='handoff_request', handoff_id='zero',
                           input_transcript='First task' if 'multiple' in offer else 'Check directory'))
                for _ in range(2):
                    notify('itemAdded', item=dict(type='handoff_request', handoff_id='one',
                                                  input_transcript='Check directory'))
                def native_task():
                    global turn
                    turn = 'native-task'
                    if 'late' in offer:
                        emit(dict(method='turn/started', params=dict(threadId='native-session', turn=dict(id='other'))))
                        emit(dict(method='turn/completed', params=dict(threadId='native-session',
                                  turn=dict(id='other', status='completed'))))
                    for _ in range(0 if 'no-start' in offer else 2 if 'duplicate' in offer else 1):
                        emit(dict(method='turn/started', params=dict(threadId='native-session', turn=dict(id=turn))))
                        emit(dict(method='item/started', params=dict(threadId='native-session', turnId=turn,
                                                                     item=delegation)))
                    if 'no-start' in offer:
                        emit(dict(method='item/completed', params=dict(threadId='native-session', turnId=turn,
                                                                       item=delegation)))
                    emit(dict(method='item/completed', params=dict(threadId='native-session', turnId=turn,
                              item=dict(type='agentMessage', id='done', text='Checked'))))
                    finish()
                if 's=task-' not in offer or 'multiple' in offer or 'ambiguous' in offer:
                    native_task()
                continue
            notify('transcript/delta', role='user', delta='Seven')
            notify('transcript/done', role='user', text='Seven plus five?')
            notify('transcript/done', role='assistant', text='Twelve')
        elif method == 'thread/realtime/stop':
            if 's=task-disconnect' in offer:
                notify('itemAdded', item=dict(type='handoff_request', handoff_id='late',
                                               input_transcript='Check directory'))
                turn = 'late-task'
                emit(dict(method='item/started', params=dict(threadId='native-session', turnId=turn,
                                                               item=delegation)))
                finish()
            emit(dict(id=f['id'], result={}))
            emit(dict(method='thread/realtime/closed', params=dict(threadId='native-session', reason='requested')))
            if 's=task-saved' in offer:
                Path(log + '.saved').touch()
            if any('s=task-' + name in offer for name in ('late', 'duplicate', 'no-start')):
                deadline = time.monotonic() + 5
                while not Path(log + '.release').exists() and time.monotonic() < deadline:
                    time.sleep(.01)
                native_task()
        elif method == 'thread/read':
            state = 'active' if 's=task-active' in offer else 'idle'
            emit(dict(id=f['id'], result=dict(thread=dict(id='native-session', status=dict(type=state)))))
            if state == 'active':
                native_task()
        elif method == 'turn/start':
            if 's=task-duplicate' in offer:
                emit(dict(method='turn/started', params=dict(threadId='native-session', turn=dict(id='native-task'))))
                emit(dict(method='turn/completed', params=dict(threadId='native-session',
                          turn=dict(id='native-task', status='completed'))))
            if f['params']['input'][0]['text'] == 'starting_hold':
                gate = os.environ.get('HARNESSCTL_TEST_STARTING_GATE')
                if gate:
                    Path(gate + '.started').touch()
                    deadline = time.monotonic() + 5
                    while not Path(gate).exists() and time.monotonic() < deadline:
                        time.sleep(.01)
                else:
                    time.sleep(.4)
            count += 1
            turn = 'turn-' + str(count)
            emit(dict(id=f['id'], result=dict(turn=dict(id=turn))))
            text = f['params']['input'][0]['text']
            if '\n\n# Current message\n' in text:text=text.split('\n\n# Current message\n',1)[1]
            if text.startswith('model:'):
                emit(dict(method='model/rerouted', params=dict(threadId='native-session', turnId=turn, fromModel='default', toModel=text.split(':', 1)[1], reason='rateLimited')))
                finish(output=text)
            elif text == 'process-trace':
                def summary(item, index, delta):
                    emit(dict(method='item/reasoning/summaryTextDelta', params=dict(
                        threadId='native-session', turnId=turn, itemId=item, summaryIndex=index, delta=delta)))

                def completed(item):
                    emit(dict(method='item/completed', params=dict(threadId='native-session', turnId=turn, item=item)))

                summary('reason-1', 0, 'Read the release notes.')
                summary('reason-1', 0, '\nCompare both steps.')
                completed(dict(type='reasoning', id='reason-1',
                               summary=['Read the release notes.\nCompare both steps.'], content=['PRIVATE_REASONING']))
                for index, page in enumerate(('install', 'upgrade')):
                    completed(dict(type='webSearch', id='browse-'+str(index), query=page,
                                   action=dict(type='openPage', url='https://example.com/'+page)))
                completed(dict(type='reasoning', id='reason-2', summary=['Both steps match.'], content=[]))
                completed(dict(type='agentMessage', id='answer', text='Reviewed.'))
                finish()
            elif text == 'environment':
                emit(dict(method='item/completed',params=dict(threadId='native-session',turnId=turn,item=dict(type='agentMessage',id='env',text=os.environ.get('AGENTUSE_RUN','')))))
                finish()
            elif text in ('async-ask', 'async-notice', 'async-invalid', 'async-replay', 'async-stream'):
                questions = [dict(title='Which plan?', options=['A', 'B', 'C', 'D']),
                             dict(title='Any exclusions?')]
                if text == 'async-notice':
                    questions = None
                elif text == 'async-invalid':
                    questions[1]['options'] = [42]
                item = dict(type='agentMessage', id='call_1', delivery='async',
                            text='Rendered text', questions=questions)
                def notify(method, **fields):
                    emit(dict(method=method, params=dict(threadId='native-session', turnId=turn, **fields)))

                notify('item/started', item=item)
                if text == 'async-stream':
                    notify('item/agentMessage/delta', itemId='report', delta='Disk report')
                    notify('item/agentMessage/delta', itemId=item['id'], delta='Rendered text')
                notify('item/completed', item=item)
                if text == 'async-replay':
                    notify('item/completed', item=item)
                    notify('item/completed', item=dict(item, id='call_2'))
                if text == 'async-stream':
                    notify('item/agentMessage/delta', itemId=item['id'], delta='late')
                if text in ('async-notice', 'async-invalid') or os.getenv('HARNESSCTL_DEFER_QUESTIONS') != '1':
                    finish()
            elif text == 'ask':
                emit(dict(id='question-1',method='item/tool/requestUserInput',params=dict(threadId='native-session',turnId=turn,questions=[dict(id='q1',header='Language',question='Which language?',options=[dict(label='Go',description='Go language')])])))
            elif text == 'invalid-event':
                emit(dict(method='item/completed',params=dict(threadId='native-session',turnId=turn,item=dict(type='agentMessage',text=42))))
            elif text == 'stream-only':
                for part in ('stream',' complete'):
                    emit(dict(method='item/agentMessage/delta',params=dict(threadId='native-session',itemId='stream-1',delta=part)))
                finish()
            elif text == 'events':
                emit(dict(method='item/agentMessage/delta',params=dict(threadId='native-session',delta='delta')))
                emit(dict(method='item/started',params=dict(threadId='native-session',item=dict(type='commandExecution',id='tool-1',command='echo OK',status='inProgress'))))
                emit(dict(method='item/completed',params=dict(threadId='native-session',item=dict(type='commandExecution',id='tool-1',command='echo OK',status='completed'))))
                emit(dict(method='turn/plan/updated',params=dict(threadId='native-session',plan=[dict(step='Check',status='inProgress')])))
                emit(dict(method='thread/tokenUsage/updated',params=dict(threadId='native-session',tokenUsage={'last':{'inputTokens':2},'total':{'inputTokens':200}})))
                finish()
            elif text == 'question':
                emit(dict(id='approval-1',method='item/commandExecution/requestApproval',params=dict(threadId='native-session',turnId=turn,command='echo OK')))
            elif text == 'hold':
                emit(dict(method='item/started',params=dict(threadId='native-session',turnId=turn,item=dict(type='commandExecution',id='held',command='hold'))))
            elif text not in ('hold', 'starting_hold'):
                emit(dict(method='item/completed', params=dict(threadId='native-session',turnId=turn,item=dict(type='agentMessage',text=text))))
                finish()
        elif method == 'turn/steer':
            if f['params']['input'][0]['text'] == 'race':
                finish()
                emit(dict(id=f['id'], error=dict(code=-32600,message='no active turn to steer')))
            else:
                emit(dict(id=f['id'], result=dict(turnId=turn)))
                if f['params']['input'][0]['text']=='finish':
                    emit(dict(method='item/completed',params=dict(threadId='native-session',turnId=turn,item=dict(type='agentMessage',id='done',text='steered'))))
                    finish()
        elif method == 'turn/interrupt':
            emit(dict(id=f['id'],result={}))
            if turn:
                finish('interrupted')
        elif 'result' in f:
            if 'answers' in f['result']:
                assert f['result']['answers'] == {'q1': {'answers':['Go']}}
            finish()

# Simulate a backend/tool that survives its owner's stdin closing.
if os.environ.get('HARNESSCTL_TEST_KEEP_ORPHAN'):
    while True:
        time.sleep(1)

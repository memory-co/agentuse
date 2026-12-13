"""WebRTC signaling for one voice stream on the existing Codex thread."""
import html
import json
import os
import select
import socket
import sys
import time

from runtime import Rejected, address, append_voice_record, identity

PREFIX = 'thread/realtime/'


def stream(events, offer):
    # The foreground process owns this connection. Exiting hangs up even if
    # no further native notifications arrive.
    with socket.socket(socket.AF_UNIX) as sock:
        sock.connect(address(events))
        sock.sendall(json.dumps(dict(verb='voice.start', offer=offer)).encode() + b'\n')
        poll = select.poll()
        poll.register(sock, select.POLLIN)
        poll.register(sys.stdout, 0)  # POLLERR/HUP when the consumer goes away
        buffer = b''
        while True:
            for fd, _ in poll.poll():
                if fd != sock.fileno():
                    return 1
                chunk = sock.recv(65536)
                if not chunk:
                    raise Rejected('voice runtime disconnected')
                buffer += chunk
                while b'\n' in buffer:
                    line, buffer = buffer.split(b'\n', 1)
                    event = json.loads(line)
                    if event.get('ok') is False:
                        raise Rejected(event['error'], event['code'])
                    sys.stdout.buffer.write(line + b'\n')
                    sys.stdout.buffer.flush()
                    if event['type'] == 'voice.closed':
                        return 0
                    if event['type'] == 'voice.error':
                        return 1


def recent_items(events):
    # Bound both disk I/O and the v3 initialItems budget. Only replay
    # complete conversation text, never tool traces or partial transcripts.
    with events.open('rb') as source:
        size = source.seek(0, os.SEEK_END)
        source.seek(max(0, size - 1024 * 1024))
        if source.tell():
            source.readline()
        lines = source.readlines()
    items = []
    handoffs = set()
    remaining = 8000
    for line in reversed(lines):
        event = json.loads(line)
        if event['type'] == 'log':
            data = event.get('data') or {}
            if event['topic'] == 'voice.handoff' or data.get('outcome') == 'voice_handoff':
                handoffs.add(data['input_id'])
            if event['topic'] != 'voice.transcript':
                continue
            role, text = data['role'], data['text']
        elif event['type'] in ('message', 'accepted'):
            if event.get('voice_call_id') or event.get('input_id') in handoffs:
                continue
            role = 'user' if event['type'] == 'accepted' else 'assistant'
            text = event['text']
        else:
            continue
        remaining -= len(text.encode('utf8'))
        if remaining < 0 or len(items) == 64:
            break
        items.append(dict(role=role, text=text))
    return items[::-1]


def reserve(call, key, text):
    r = call.runtime
    item = dict(id=identity(), text=text, source='voice', call_id=call.id, handoff_id=key)
    r.failed = False
    r.inputs[item['id']] = item
    r.voice_handoffs[call.id, key] = item
    r.confirm_input(item, identity())
    r.log('voice.handoff', call_id=call.id, handoff_id=key, input_id=item['id'])
    r.save()
    call.publish('task', text=text, run_id=item['run_id'], input_id=item['id'])


def bind_delegation(r, turn_id, message):
    # Codex 0.177.4 supplies no handoff ID on turn/started. Match the
    # native delegation input under exclusive ownership of this thread.
    if not turn_id or turn_id in r.seen_turns or r.turn or r.starting or not r.voice_handoffs:
        return False
    if message.get('type') != 'userMessage':
        return False
    # Native turns can arrive out of order. A missing earlier turn must
    # never hide a later match. Identical pending requests are ambiguous.
    candidates = set()
    for part in message.get('content', []):
        text = part.get('text', '').strip()
        if not text.startswith('<realtime_delegation>'):
            continue
        body = text[len('<realtime_delegation>'):].lstrip()
        decoded = html.unescape(body)
        for key, pending in r.voice_handoffs.items():
            expected = '<input>' + pending['text'].strip() + '</input>'
            if body.startswith(expected) or decoded.startswith(expected):
                candidates.add(key)
    if len(candidates) != 1:
        return False
    key, = candidates
    item = r.voice_handoffs.pop(key)
    r.recovering = False
    if r.voice_probe:
        r.pending.pop(r.voice_probe, None)
        r.voice_probe = None
    r.voice_check = time.monotonic() + 3 if r.voice_handoffs and not r.voice else None
    r.seen_turns.add(turn_id)
    r.begin_work(item)
    r.turn = turn_id
    r.log('execution.started', evidence='voice_handoff', turn=turn_id)
    r.delivered(item, 'voice_handoff', turn=turn_id, call_id=key[0], handoff_id=key[1])
    if item.get('cancelled'):
        r.backend.cancel(r)
    return True


def resumed(r, turns):
    # The old process is gone. Reconcile persisted completions before
    # releasing queued text, even when the live notification was lost.
    for turn in turns:
        tid = turn.get('id')
        items = turn.get('items', [])
        if any(bind_delegation(r, tid, msg) for msg in items):
            for msg in items:
                if msg.get('type') == 'agentMessage':
                    r.message(msg.get('text', ''), msg.get('id'))
            status = turn.get('status')
            r.finished(status if status in ('completed', 'interrupted') else 'failed', None,
                       error='Voice execution outcome unknown after native recovery')
        r.seen_turns.add(tid)
    for item in r.voice_handoffs.values():
        r.dropped(item, 'Voice handoff unconfirmed after native recovery. Execution outcome unknown.')
    r.voice_handoffs.clear()


class Call:
    def __init__(self, runtime, conn, offer, relay_id=None):
        self.runtime = runtime
        self.conn = conn
        self.offer = offer
        self.id = relay_id or identity()
        self.deadline = time.monotonic() + 30
        self.handoffs = set()
        self.sent = False
        self.started = False
        self.answer = None
        self.stopping = False
        self.publish('connecting')

    def publish(self, kind, **fields):
        if self.conn is None:
            return
        event = dict(type='voice.' + kind, call_id=self.id, **fields)
        try:
            self.conn.sendall(json.dumps(event).encode() + b'\n')
        except OSError:
            self.disconnect()

    def disconnect(self):
        if self.conn is not None:
            self.conn.close()
            self.conn = None

    def finish(self, error=None, reason=None):
        if error:
            self.publish('error', message=error)
        else:
            self.publish('closed', reason=reason)
        self.disconnect()
        append_voice_record(self.runtime.events, 'voice.drained', self.id)
        self.runtime.voice = None
        self.runtime.last_activity = time.monotonic()
        if self.runtime.voice_handoffs:
            self.runtime.voice_check = time.monotonic() + 3
        self.runtime.drain()
        for key, (_, owner, _) in list(self.runtime.pending.items()):
            if owner is self:
                del self.runtime.pending[key]

    def stop(self):
        if self.stopping:
            return
        if not self.sent:
            self.finish(reason='cancelled')
            return
        self.stopping = True
        self.deadline = time.monotonic() + 10
        self.runtime.request(PREFIX + 'stop', dict(threadId=self.runtime.thread), self)

    def tick(self):
        if self.deadline and time.monotonic() >= self.deadline:
            if self.stopping:
                self.finish(error='voice stop timed out')
            else:
                self.publish('error', message='voice startup timed out')
                self.disconnect()
                self.stop()
            return
        if self.conn is None or select.select([self.conn], [], [], 0)[0]:
            self.disconnect()
            self.stop()
        elif not self.sent and self.runtime.thread:
            try:
                context = recent_items(self.runtime.events)
            except (OSError, ValueError, KeyError, TypeError):
                self.finish(error='cannot read voice history')
                return
            self.runtime.mark_history()
            self.sent = True
            self.runtime.request(PREFIX + 'start', dict(
                threadId=self.runtime.thread, version='v3', outputModality='audio',
                initialItems=context,
                transport=dict(type='webrtc', sdp=self.offer)), self)
            self.offer = None

    def notify(self, method, params):
        if method == PREFIX + 'closed':
            self.finish(reason=params.get('reason'))
        elif method == PREFIX + 'error':
            self.publish('error', message=params.get('message') or 'voice failed')
            self.disconnect()
            self.stop()
        elif method == PREFIX + 'itemAdded':
            item = params.get('item')
            if not isinstance(item, dict) or item.get('type') != 'handoff_request':
                return
            key = item.get('handoff_id')
            text = item.get('input_transcript')
            if isinstance(key, str) and key and key not in self.handoffs and isinstance(text, str) and text.strip():
                self.handoffs.add(key)
                reserve(self, key, text)
        elif method == PREFIX + 'transcript/done':
            if params.get('role') in ('user', 'assistant') and isinstance(params.get('text'), str):
                append_voice_record(self.runtime.events, 'voice.transcript', self.id,
                                    role=params['role'], text=params['text'])
                self.publish('transcript', role=params['role'], text=params['text'])
        elif not self.stopping and self.deadline:
            if method == PREFIX + 'started':
                self.started = True
            elif method == PREFIX + 'sdp':
                self.answer = params.get('sdp')
            # RPC acceptance alone says nothing about asynchronous auth.
            if self.started and self.answer:
                self.publish('answer', sdp=self.answer)
                self.answer = None
                self.deadline = None

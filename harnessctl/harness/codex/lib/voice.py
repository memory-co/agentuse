"""WebRTC signaling for one voice stream on the existing Codex thread."""
import json
import os
import select
import socket
import sys
import time

from runtime import Rejected, address, identity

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
            if event['topic'] == 'input.delivered' and data.get('outcome') == 'voice_handoff':
                handoffs.add(data['input_id'])
            if event['topic'] != 'voice.transcript':
                continue
            role, text = data['role'], data['text']
        elif event['type'] in ('message', 'accepted'):
            if event.get('input_id') in handoffs:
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


def adopt_handoffs(runtime, turn_id):
    # Codex itself submitted this input. Never send a second turn/start.
    while runtime.voice_handoffs:
        call, text = runtime.voice_handoffs.popleft()
        item = dict(id=identity(), text=text)
        runtime.inputs[item['id']] = item
        if not runtime.turn:
            runtime.confirm_input(item, identity())
            runtime.begin_work(item)
            runtime.turn = turn_id
            runtime.log('execution.started', evidence='voice_handoff', turn=turn_id)
        runtime.delivered(item, 'voice_handoff', turn=turn_id)
        call.publish('task', text=text, run_id=runtime.active_run_id, input_id=item['id'])


class Call:
    def __init__(self, runtime, conn, offer):
        self.runtime = runtime
        self.conn = conn
        self.offer = offer
        self.id = identity()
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
        self.runtime.voice = None
        self.runtime.last_activity = time.monotonic()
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
                self.runtime.voice_handoffs.append((self, text))
                if self.runtime.turn:
                    adopt_handoffs(self.runtime, self.runtime.turn)
        elif method == PREFIX + 'transcript/done':
            if params.get('role') in ('user', 'assistant') and isinstance(params.get('text'), str):
                self.runtime.log('voice.transcript', call_id=self.id, role=params['role'], text=params['text'])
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

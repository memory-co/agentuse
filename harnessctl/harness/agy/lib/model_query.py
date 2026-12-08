"""Bounded native JSONL queries that run outside the execution runtime."""

from contextlib import contextmanager
import json
import os
import select
import signal
import subprocess
import time

QUERY_SECONDS = 15
MAX_FRAME_BYTES = 8 * 1024 * 1024


class NativeRPCError(ValueError):
    pass


class ModelQuery:
    def __init__(self, process):
        self.process = process
        self.deadline = time.monotonic() + QUERY_SECONDS
        self.buffer = bytearray()
        self.sequence = 0
        os.set_blocking(process.stdin.fileno(), False)

    def remaining(self):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0:
            raise ValueError('native model query timed out')
        return remaining

    def write(self, frame):
        wire = memoryview((json.dumps(frame) + '\n').encode('utf-8'))
        fd = self.process.stdin.fileno()
        while wire:
            _, writable, _ = select.select([], [fd], [], self.remaining())
            if not writable:
                raise ValueError('native model query timed out')
            wire = wire[os.write(fd, wire):]

    def receive(self, matches):
        fd = self.process.stdout.fileno()
        while True:
            remaining = self.remaining()
            end = self.buffer.find(b'\n')
            if end >= 0:
                raw = self.buffer[:end]
                del self.buffer[:end + 1]
                if raw.strip():
                    frame = json.loads(raw)
                    if isinstance(frame, dict) and matches(frame):
                        return frame
                continue
            if len(self.buffer) >= MAX_FRAME_BYTES:
                raise ValueError('native model query response is too large')
            readable, _, _ = select.select([fd], [], [], remaining)
            if not readable:
                raise ValueError('native model query timed out')
            chunk = os.read(fd, min(65536, MAX_FRAME_BYTES - len(self.buffer)))
            if not chunk:
                raise ValueError('native CLI exited before completing the model query')
            self.buffer.extend(chunk)

    def rpc(self, method, params, *, acp=False):
        self.sequence += 1
        request_id = self.sequence
        frame = dict(id=request_id, method=method, params=params)
        if acp:
            frame['jsonrpc'] = '2.0'
        self.write(frame)
        response = self.receive(lambda item: item.get('id') == request_id and 'method' not in item)
        if response.get('error') is not None:
            error = response['error']
            message = error.get('message') if isinstance(error, dict) else None
            raise NativeRPCError(method + ': ' + (message if isinstance(message, str) and message
                                                   else 'native request failed'))
        if not isinstance(response.get('result'), dict):
            raise ValueError(method + ': invalid native response')
        return response['result']


@contextmanager
def open_query(argv, cwd):
    with subprocess.Popen(argv, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, bufsize=0, start_new_session=True) as process:
        try:
            yield ModelQuery(process)
        finally:
            process.stdin.close()
            try:
                process.wait(timeout=.2)
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(process.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                process.wait()


def model_rows(data, key):
    rows = data.get(key) if isinstance(data, dict) else None
    if not isinstance(rows, list) or any(not isinstance(row, dict) for row in rows):
        raise ValueError('native model query did not return a valid ' + key + ' list')
    return rows


def model_entry(model_id, name, description=None):
    if not isinstance(model_id, str) or not model_id.strip():
        raise ValueError('native model query returned an invalid model ID')
    entry = dict(id=model_id, name=name if isinstance(name, str) and name.strip() else model_id)
    if isinstance(description, str) and description.strip():
        entry['description'] = description
    return entry


def model_catalog(entries, default=None):
    models = {}
    for entry in entries:
        models.setdefault(entry['id'], entry)
    return dict(models=list(models.values()),
                default_model=default if isinstance(default, str) and default in models else None)

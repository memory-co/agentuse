"""Opt-in device-side PCM smoke test. Requires aiortc, espeak-ng and ffmpeg."""
import base64
import json
import os
from pathlib import Path
import select
import signal
import subprocess
import tempfile
import time
import unittest

CLI = Path(__file__).resolve().parents[1] / 'harness/codex/harnessctl'


@unittest.skipUnless(os.getenv('HARNESSCTL_REAL_VOICE') == '1', 'requires real Codex Realtime access')
class RealVoiceTests(unittest.TestCase):
    def test_device_stream(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            events = root/'events.jsonl'
            question = subprocess.check_output(['espeak-ng', '-s', '145', '--stdout',
                                                'Please say only the answer. What is seven plus five?'])
            pcm = subprocess.check_output(['ffmpeg', '-loglevel', 'error', '-i', '-', '-ar', '24000',
                                           '-f', 's16le', '-'], input=question)
            subprocess.run([CLI, 'init', events], cwd=root, check=True)
            with subprocess.Popen([CLI, 'voice', 'stream', events], cwd=root, stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, bufsize=0) as proc:
                try:
                    deadline = time.monotonic() + 60
                    transcript = {}
                    start = None
                    latency = None
                    offset = 0
                    while time.monotonic() < deadline:
                        if start and offset < len(pcm) and time.monotonic() >= start + offset / 48000:
                            data = pcm[offset:offset+960].ljust(960, b'\0')
                            offset += 960
                            frame = dict(type='voice.audio', audio=base64.b64encode(data).decode())
                            proc.stdin.write(json.dumps(frame).encode() + b'\n')
                        if not select.select([proc.stdout], [], [], .01)[0]:
                            continue
                        event = json.loads(proc.stdout.readline())
                        kind = event['type']
                        if kind == 'voice.ready':
                            start = time.monotonic()
                        elif kind == 'voice.transcript':
                            transcript[event['role']] = event['text']
                        elif kind == 'voice.audio':
                            raw = base64.b64decode(event['audio'])
                            self.assertEqual(len(raw), 960)
                            if start and latency is None and max(memoryview(raw).cast('h')) > 500:
                                latency = round((time.monotonic() - start)*1000)
                        elif kind == 'voice.error':
                            self.fail(event['message'])
                        if latency and 'assistant' in transcript and 'user' in transcript:
                            break
                    self.assertIsNotNone(latency)
                    print('Input start to first audio (ms)', latency)
                    self.assertTrue(transcript['user'].strip())
                    self.assertRegex(transcript['assistant'].lower(), r'\b(12|twelve)\b')
                    proc.stdin.write(b'{"type":"voice.stop"}\n')
                    proc.communicate(timeout=10)
                    self.assertEqual(proc.returncode, 0)
                    self.assertNotIn('voice.audio', events.read_text())
                finally:
                    if proc.poll() is None:
                        proc.kill()
                    state = root/'events.jsonl.d/process.json'
                    if state.exists():
                        try:
                            os.kill(json.loads(state.read_text())['pid'], signal.SIGTERM)
                        except ProcessLookupError:
                            pass

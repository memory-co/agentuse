"""Opt-in WebRTC smoke test with Chromium, Playwright and espeak-ng."""
import base64
import json
import os
from pathlib import Path
import select
import shutil
import signal
import subprocess
import tempfile
import unittest

CLI = Path(__file__).resolve().parents[1] / 'harness/codex/harnessctl'

OFFER = """async wav => {
    const ctx = new AudioContext()
    await ctx.resume()
    const src = ctx.createBufferSource()
    src.buffer = await ctx.decodeAudioData(Uint8Array.from(atob(wav), c => c.charCodeAt(0)).buffer)
    const dest = ctx.createMediaStreamDestination()
    src.connect(dest)
    window.pc = new RTCPeerConnection()
    pc.addTrack(dest.stream.getAudioTracks()[0])
    pc.ontrack = e => {
        window.audio = new Audio()
        audio.srcObject = new MediaStream([e.track])
        audio.play()
    }
    window.dc = pc.createDataChannel('oai-events')
    dc.onopen = () => setTimeout(() => {
        window.inputStart = performance.now()
        src.start()
    }, 700)
    await pc.setLocalDescription(await pc.createOffer())
    return pc.localDescription.sdp
}"""

ANSWER = """async sdp => {
    await pc.setRemoteDescription({type: 'answer', sdp})
    for (let i = 0; i < 400; i++) {
        await new Promise(resolve => setTimeout(resolve, 50))
        const stats = [...(await pc.getStats()).values()].find(s => s.type === 'inbound-rtp')
        if (window.inputStart && stats?.totalAudioEnergy > 0.00001) {
            return Math.round(performance.now() - window.inputStart)
        }
    }
    throw Error('no audible reply')
}"""


@unittest.skipUnless(os.getenv('HARNESSCTL_REAL_VOICE') == '1', 'requires real Codex Realtime access')
class RealVoiceTests(unittest.TestCase):
    def test_webrtc(self):
        from playwright.sync_api import sync_playwright
        with tempfile.TemporaryDirectory() as directory, sync_playwright() as playwright:
            root = Path(directory)
            events = root/'events.jsonl'
            wav = root/'question.wav'
            subprocess.run(['espeak-ng', '-s', '145', '-w', wav,
                            'Please say only the answer. What is seven plus five?'], check=True)
            subprocess.run([CLI, 'init', events], cwd=root, check=True)
            browser = playwright.chromium.launch(executable_path=shutil.which('chromium'),
                                                args=['--autoplay-policy=no-user-gesture-required'])
            page = browser.new_page()
            offer = page.evaluate(OFFER, base64.b64encode(wav.read_bytes()).decode())
            with subprocess.Popen([CLI, 'voice', 'start', events], cwd=root, stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, bufsize=0) as proc:
                try:
                    proc.stdin.write(offer.encode())
                    proc.stdin.close()
                    transcript = {}
                    latency = None
                    while True:
                        self.assertTrue(select.select([proc.stdout], [], [], 40)[0], 'voice timeout')
                        event = json.loads(proc.stdout.readline())
                        kind = event['type']
                        if kind == 'voice.answer':
                            latency = page.evaluate(ANSWER, event['sdp'])
                            print('Input start to first audio (ms)', latency)
                        elif kind == 'voice.transcript':
                            transcript[event['role']] = event['text']
                            if event['role'] == 'assistant':
                                subprocess.run([CLI, 'voice', 'stop', events, event['call_id']],
                                               cwd=root, timeout=10, check=True)
                        elif kind == 'voice.closed':
                            break
                        elif kind == 'voice.error':
                            self.fail(event['message'])
                    self.assertEqual(proc.wait(5), 0)
                    self.assertIsNotNone(latency)
                    self.assertTrue(transcript['user'].strip())
                    self.assertRegex(transcript['assistant'].lower(), r'\b(12|twelve)\b')
                finally:
                    browser.close()
                    if proc.poll() is None:
                        proc.kill()
                    state = root/'events.jsonl.d/process.json'
                    if state.exists():
                        try:
                            os.kill(json.loads(state.read_text())['pid'], signal.SIGTERM)
                        except ProcessLookupError:
                            pass

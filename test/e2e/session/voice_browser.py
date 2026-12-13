"""Browser half of TestRealVoiceRelay. No browser access to the model."""
import base64
import json
import re
import secrets
import subprocess
import sys
import time

from playwright.sync_api import sync_playwright

server, conversation = sys.argv[1:]
sockets = []
rejected = []
messages = []
audible = False


def receive(line):
    global audible
    frame = json.loads(line)
    kind = frame.get('type', '')
    if kind == 'voice.audio':
        pcm = memoryview(base64.b64decode(frame['audio'])).cast('h')
        audible |= max(pcm) > 500
    elif kind.startswith('voice.'):
        print(frame, flush=True)
        messages.append(frame)


def observe(socket):
    sockets.append(socket.url)
    socket.on('framereceived', receive)


def speak(text):
    wav = subprocess.check_output(['espeak-ng', '-s', '145', '--stdout', text])
    page.evaluate("""async wav => {
        const src = testContext.createBufferSource()
        src.buffer = await testContext.decodeAudioData(Uint8Array.from(atob(wav), c=>c.charCodeAt(0)).buffer)
        src.connect(testMic)
        src.start()
    }""", base64.b64encode(wav).decode())


def wait_for(predicate, seconds=20):
    deadline = time.monotonic() + seconds
    while not predicate():
        if time.monotonic() > deadline or any(m['type'] == 'voice.error' for m in messages):
            raise AssertionError(page.locator('body').inner_text()[-500:])
        page.wait_for_timeout(100)


with sync_playwright() as p:
    browser = p.chromium.launch(executable_path='/usr/bin/chromium', args=[
        '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1',
        '--autoplay-policy=no-user-gesture-required'])
    page = browser.new_page()
    page.route('**/*', lambda r: r.continue_() if r.request.url.startswith(server + '/')
               else (rejected.append(r.request.url), r.abort()))
    page.on('websocket', observe)
    page.on('pageerror', lambda error: print(error, flush=True))
    page.add_init_script("""
        window.RTCPeerConnection = class { constructor() { throw Error("Browser WebRTC forbidden") } }
        const connect = AudioWorkletNode.prototype.connect
        AudioWorkletNode.prototype.connect = function (destination) {
            const monitor = this.context.createAnalyser()
            connect.call(this, monitor)
            const samples = new Float32Array(monitor.fftSize)
            setInterval(() => {
                monitor.getFloatTimeDomainData(samples)
                if (samples.some(v => Math.abs(v) > 0.015)) window.played = true
            }, 25)
            return connect.call(this, destination)
        }
        navigator.mediaDevices.getUserMedia = async () => {
            window.testContext = new AudioContext()
            window.testMic = testContext.createMediaStreamDestination()
            return testMic.stream
        }
    """)
    login = page.request.post(server + '/api/login/email', data={
        'email': 'voice-test@example.test', 'password': sys.stdin.read(),
        'new_password': secrets.token_urlsafe(24) + '9aA!'})
    assert login.ok, login.status
    page.goto(server + '/default/conversations/' + conversation)
    wait_for(lambda: any(m['type'] == 'voice.available' for m in messages))
    page.get_by_role('button', name=re.compile('Voice call|语音通话')).click()
    wait_for(lambda: any(m['type'] == 'voice.ready' for m in messages), 45)
    speak('Count slowly from one to thirty, one number per second.')
    wait_for(lambda: audible and page.evaluate('window.played'))
    page.get_by_role('button', name=re.compile('Interrupt|打断')).click()
    wait_for(lambda: any(m['type'] == 'voice.interrupted' for m in messages))
    page.wait_for_timeout(300)
    page.evaluate('window.played = false')
    audible = False
    speak('Stop counting. What is two plus three?')
    wait_for(lambda: page.locator('[data-voice-role=user]').count() > 0)
    wait_for(lambda: page.locator('[data-voice-role=agent]').filter(
        has_text=re.compile(r'\b(five|5)\b', re.I)).count() > 0)
    wait_for(lambda: audible and page.evaluate('window.played'))
    speak("Ask Codex to run the terminal command P W D and report the current working directory.")
    wait_for(lambda: any(m["type"] == "voice.task" for m in messages))

    page.get_by_role('button', name=re.compile('Hang up|挂断')).click()
    wait_for(lambda: any(m['type'] == 'voice.closed' for m in messages))
    assert any(m['type'] == 'voice.interrupted' for m in messages)
    assert page.evaluate("testMic.stream.getAudioTracks()[0].readyState") == 'ended'
    assert len(sockets) == 1 and sockets[0].startswith(server.replace('http:', 'ws:') + '/'), sockets
    assert not any(m['type'] == 'voice.transcript' for m in messages)
    page.reload()
    wait_for(lambda: page.locator('[data-voice-role=user]').count() > 0)
    wait_for(lambda: page.locator('[data-voice-role=agent]').count() > 0)
    assert not rejected, rejected
    browser.close()

"""Device-side WebRTC endpoint. Only PCM and call events cross stdio."""
import asyncio
import base64
import json
import sys
from fractions import Fraction

from runtime import address, append_log

RATE = 24000
SAMPLES = 480


def publish(kind, **fields):
    print(json.dumps(dict(type=kind, **fields)), flush=True)


async def bridge(events, relay_id, submitted):
    from aiortc import AudioStreamTrack, RTCConfiguration, RTCPeerConnection, RTCSessionDescription
    from av import AudioFrame, AudioResampler

    loop = asyncio.get_running_loop()
    incoming = asyncio.Queue(maxsize=10)
    done = asyncio.Event()
    interrupted = False
    audio_ready = asyncio.Event()

    class Microphone(AudioStreamTrack):
        pts = 0
        deadline = None

        async def recv(self):
            if self.deadline is None:
                self.deadline = loop.time()
            await asyncio.sleep(max(0, self.deadline - loop.time()))
            self.deadline = max(self.deadline + SAMPLES / RATE, loop.time())
            data = incoming.get_nowait() if not incoming.empty() else bytes(2 * SAMPLES)
            frame = AudioFrame(format='s16', layout='mono', samples=SAMPLES)
            frame.planes[0].update(data)
            frame.sample_rate = RATE
            frame.time_base = Fraction(1, RATE)
            frame.pts = self.pts
            self.pts += SAMPLES
            return frame

    async def receive(track):
        resampler = AudioResampler(format='s16', layout='mono', rate=RATE, frame_size=SAMPLES)
        while True:
            for frame in resampler.resample(await track.recv()):
                audio_ready.set()
                if ready.is_set() and not interrupted:
                    data = bytes(frame.planes[0])[:2 * frame.samples]
                    publish('voice.audio', audio=base64.b64encode(data).decode())

    async def controls():
        nonlocal interrupted
        reader = asyncio.StreamReader()
        transport, _ = await loop.connect_read_pipe(lambda: asyncio.StreamReaderProtocol(reader), sys.stdin.buffer)
        try:
            while line := await reader.readline():
                item = json.loads(line)
                if item['type'] == 'voice.stop':
                    return
                if item['type'] == 'voice.interrupt':
                    # Barge-in is driven by live speech, flush any in-flight playout.
                    interrupted = True
                    publish('voice.interrupted')
                elif item['type'] == 'voice.audio':
                    data = base64.b64decode(item['audio'], validate=True)
                    if len(data) != 2 * SAMPLES:
                        raise ValueError('invalid PCM frame')
                    if incoming.full():
                        incoming.get_nowait()
                    incoming.put_nowait(data)
        finally:
            transport.close()

    pc = RTCPeerConnection(RTCConfiguration(iceServers=[]))
    pc.addTrack(Microphone())
    dc = pc.createDataChannel('oai-events')
    ready = asyncio.Event()
    tasks = []
    writer = None

    @dc.on('message')
    def on_message(raw):
        nonlocal interrupted
        if not interrupted or not isinstance(raw, str):
            return
        try:
            event = json.loads(raw)
        except ValueError:
            return
        # Suppress the old answer until the next user utterance. A fixed
        # timer can resume playback in the middle of a long interrupted turn.
        if event.get('type') == 'input_transcript.added':
            interrupted = False

    channel_ready = asyncio.Event()
    dc.on('open', channel_ready.set)
    dc.on('close', done.set)

    @pc.on('connectionstatechange')
    def changed():
        if pc.connectionState in ('failed', 'closed'):
            done.set()

    @pc.on('track')
    def track_received(track):
        if track.kind == 'audio':
            task = asyncio.create_task(receive(track))
            tasks.append(task)
            task.add_done_callback(lambda _: done.set())

    async def signal():
        nonlocal writer
        await pc.setLocalDescription(await pc.createOffer())
        reader, writer = await asyncio.open_unix_connection(address(events), limit=2 * 1024 * 1024)
        writer.write(json.dumps(dict(verb='voice.start', offer=pc.localDescription.sdp,
                                relay_id=relay_id)).encode() + b'\n')
        submitted.set()
        await writer.drain()
        while line := await reader.readline():
            event = json.loads(line)
            if event.get('ok') is False:
                submitted.clear()
                publish('voice.error', message=event['error'])
                return 1
            kind = event['type']
            if kind == 'voice.answer':
                await pc.setRemoteDescription(RTCSessionDescription(sdp=event['sdp'], type='answer'))
            elif kind in ('voice.transcript', 'voice.task', 'voice.connecting', 'voice.error', 'voice.closed'):
                print(json.dumps(event), flush=True)
                if kind in ('voice.closed', 'voice.error'):
                    return int(kind == 'voice.error')
        raise ConnectionError('runtime disconnected')

    async def monitor():
        await asyncio.wait_for(asyncio.gather(channel_ready.wait(), audio_ready.wait()), 40)
        publish('voice.ready')
        ready.set()
        await done.wait()
        raise ConnectionError('media disconnected')

    try:
        control = asyncio.create_task(controls())
        tasks.extend((control, asyncio.create_task(signal()), asyncio.create_task(monitor())))
        finished, _ = await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
        result = 0
        for task in finished:
            result = task.result() or result
        if control in finished and not result:
            publish('voice.closed')
        return result
    finally:
        if writer:
            writer.close()
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        await pc.close()


def stream(events, relay_id=None):
    submitted = asyncio.Event()
    try:
        return asyncio.run(bridge(events, relay_id, submitted))
    except ImportError:
        publish('voice.error', message='Install aiortc on the Client device to use voice')
    except Exception as exc:
        publish('voice.error', message='Voice transport failed: ' + type(exc).__name__)
    finally:
        # If the media bridge failed before submitting the offer (e.g.
        # missing aiortc), there is no runtime Call to write this marker.
        if relay_id and not submitted.is_set():
            append_log(events, 'voice.drained', data=dict(call_id=relay_id))
    return 1

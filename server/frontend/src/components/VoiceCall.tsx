import { useEffect, useRef, useState } from 'react';
import { Mic, PhoneOff, VolumeX } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useLocale } from '@/lib/i18n';
import processorURL from '@/services/voice-processor.js?no-inline&url';
import { sendVoice, subscribeVoice } from '@/services/voice';

type Call = {
  id: string; ctx: AudioContext; mic?: MediaStream; node?: AudioWorkletNode;
  ready?: boolean; timeout?: number; started?: boolean; interrupted?: boolean;
};

export function VoiceCall({ conversation, run, device, idle, name }: { conversation: string; run: string; device: string; idle: boolean; name: string }) {
  const zh = useLocale() === 'zh';
  const [available, setAvailable] = useState(false);
  const [status, setStatus] = useState<'idle' | 'connecting' | 'live'>('idle');
  const [error, setError] = useState('');
  const active = useRef<Call | null>(null);
  const stop = (message = '', notify = true) => {
    const call = active.current;
    active.current = null;
    if (call) {
      clearTimeout(call.timeout);
      call.mic?.getTracks().forEach(track => track.stop());
      call.node?.disconnect();
      void call.ctx.close();
      if (notify && call.started) sendVoice({ type: 'voice.stop', call_id: call.id });
    }
    setStatus('idle');
    setError(message);
  };

  useEffect(() => {
    if (!window.isSecureContext || !navigator.mediaDevices) return;
    if (status !== 'idle') return;
    setAvailable(false);
    if (!idle) return;
    let probe = '';
    return subscribeVoice(frame => {
      if (frame.type === 'connected' || (frame.type === 'route-changed' && (!frame.device_id || frame.device_id === device))) {
        probe = crypto.randomUUID();
        sendVoice({ type: 'voice.probe', call_id: probe, conversation_id: conversation, run_id: run });
      } else if (frame.call_id === probe && !active.current) {
        setAvailable(frame.type === 'voice.available');
      }
    });
  }, [conversation, run, device, idle, status]);

  useEffect(() => {
    const unsubscribe = subscribeVoice(frame => {
      if (frame.type === 'disconnected') {
        setAvailable(false);
        stop('', false);
      }
      const call = active.current;
      if (!call || frame.call_id !== call.id) return;
      switch (frame.type) {
        case 'voice.ready':
          clearTimeout(call.timeout);
          call.ready = true;
          setStatus('live');
          break;
        case 'voice.audio':
          if (frame.audio && !call.interrupted) {
            const bytes = Uint8Array.from(atob(frame.audio), c => c.charCodeAt(0));
            call.node?.port.postMessage(new Int16Array(bytes.buffer));
          }
          break;
        case 'voice.interrupted': call.interrupted = false; break;
        case 'voice.closed': stop('', false); break;
        case 'voice.error': stop(frame.message || 'Voice unavailable', false); break;
      }
    });
    const leave = () => stop();
    window.addEventListener('pagehide', leave);
    return () => { unsubscribe(); window.removeEventListener('pagehide', leave); stop(); };
  }, [conversation]);

  async function start() {
    if (active.current) return;
    setError('');
    setStatus('connecting');
    try {
      const ctx = new AudioContext({ sampleRate: 24000 });
      const call: Call = { id: crypto.randomUUID(), ctx };
      active.current = call;
      call.timeout = window.setTimeout(() => stop(zh ? '连接超时' : 'Connection timed out'), 45000);
      await ctx.resume();
      await ctx.audioWorklet.addModule(processorURL);
      if (active.current !== call) return;
      const mic = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } });
      if (active.current !== call) { mic.getTracks().forEach(track => track.stop()); return; }
      call.mic = mic;
      mic.getAudioTracks()[0].onended = () => { if (active.current === call) stop(); };
      const node = new AudioWorkletNode(ctx, 'agentuse-voice', { outputChannelCount: [1] });
      call.node = node;
      node.port.onmessage = ({ data }) => {
        if (!call.ready || active.current !== call) return;
        const audio = btoa(String.fromCharCode(...new Uint8Array(data.buffer)));
        if (!sendVoice({ type: 'voice.audio', call_id: call.id, audio })) stop();
      };
      ctx.createMediaStreamSource(mic).connect(node).connect(ctx.destination);
      call.started = sendVoice({ type: 'voice.start', call_id: call.id, conversation_id: conversation, run_id: run });
      if (!call.started) stop(zh ? '连接已断开' : 'Disconnected');
    } catch {
      stop(zh ? '无法使用麦克风，请检查 HTTPS 和录音权限' : 'Check HTTPS and microphone permissions');
    }
  }
  function interrupt() {
    const call = active.current;
    if (!call) return;
    call.node?.port.postMessage(null);
    call.interrupted = true;
    sendVoice({ type: 'voice.interrupt', call_id: call.id });
  }

  if (!available && !error) return null;
  return <div className="mb-2 flex flex-wrap items-center gap-2 text-sm">
    {status === 'idle' ? available && <Button size="sm" variant="outline" onClick={start}>
      <Mic className="size-4" />{zh ? '语音通话' : 'Voice call'} · {name}
    </Button> : <>
      <span role="status">{status === 'live' ? (zh ? '通话中' : 'Live') : (zh ? '连接中…' : 'Connecting…')}</span>
      {status === 'live' && <Button size="sm" variant="outline" onClick={interrupt}>
        <VolumeX className="size-4" />{zh ? '打断' : 'Interrupt'}
      </Button>}
      <Button size="sm" variant="destructive" onClick={() => stop()}>
        <PhoneOff className="size-4" />{zh ? '挂断' : 'Hang up'}
      </Button>
    </>}
    {status === 'idle' && available && !error && <span className="text-xs text-muted-foreground">
      {zh ? '通话转写将保存到对话，工作区成员可见' : 'Transcripts are saved in this conversation and visible to workspace members.'}
    </span>}
    {error && <span role="alert" className="min-w-0 break-words text-destructive">{error}</span>}
  </div>;
}

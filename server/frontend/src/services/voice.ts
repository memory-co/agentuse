// The authenticated browser notification socket also carries live voice.
// Never queue audio for reconnect or create a second transport.
export type VoiceFrame = {
  type: string; device_id?: string; call_id?: string; conversation_id?: string; run_id?: string;
  audio?: string; text?: string; role?: string; message?: string;
};
const listeners = new Set<(frame: VoiceFrame) => void>();
let transport: WebSocket | undefined;
export function voiceNotice(frame: VoiceFrame) {
  for (const receive of listeners) receive(frame);
}
export function bindVoice(socket: WebSocket) {
  transport = socket;
  voiceNotice({ type: 'connected' });
}
export function unbindVoice(socket?: WebSocket) {
  if (!socket || socket !== transport) return;
  transport = undefined;
  voiceNotice({ type: 'disconnected' });
}
export function subscribeVoice(receive: (frame: VoiceFrame) => void) {
  listeners.add(receive);
  if (transport) receive({ type: 'connected' });
  return () => { listeners.delete(receive); };
}
export function sendVoice(frame: VoiceFrame) {
  if (transport?.readyState !== WebSocket.OPEN) return false;
  if (frame.audio && transport.bufferedAmount > 16 * 1024) return true;
  transport.send(JSON.stringify(frame));
  return true;
}

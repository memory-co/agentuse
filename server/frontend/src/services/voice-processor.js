// AudioContext resamples the input and output hardware to 24 kHz.
class VoiceProcessor extends AudioWorkletProcessor {
  input = new Int16Array(480);
  index = 0;
  output = [];
  offset = 0;
  constructor() {
    super();
    this.port.onmessage = ({ data }) => {
      if (!data || this.output.length >= 10) {
        this.output = [];
        this.offset = 0;
      }
      if (data) this.output.push(data);
    };
  }
  process(inputs, outputs) {
    for (const sample of inputs[0][0] ?? []) {
      this.input[this.index++] = Math.max(-32768, Math.min(32767, sample * 32768));
      if (this.index === this.input.length) {
        this.port.postMessage(this.input);
        this.index = 0;
      }
    }
    const out = outputs[0][0];
    for (let i = 0; i < out.length && this.output.length; i++) {
      out[i] = this.output[0][this.offset++] / 32768;
      if (this.offset === this.output[0].length) {
        this.output.shift();
        this.offset = 0;
      }
    }
    return true;
  }
}
registerProcessor('agentuse-voice', VoiceProcessor);

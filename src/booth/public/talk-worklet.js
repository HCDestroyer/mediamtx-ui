// Takes the microphone in pieces of 100 ms of 16-bit samples, for talk.ts to send.
class Talk extends AudioWorkletProcessor {
  constructor() {
    super();
    this.piece = new Int16Array(4800);
    this.at = 0;
  }
  process(inputs) {
    const ch = inputs[0] && inputs[0][0];
    if (!ch) return true;
    for (let i = 0; i < ch.length; i++) {
      const v = Math.max(-1, Math.min(1, ch[i]));
      this.piece[this.at++] = Math.round(v * 32767);
      if (this.at === this.piece.length) {
        this.port.postMessage(this.piece.buffer, [this.piece.buffer]);
        this.piece = new Int16Array(4800);
        this.at = 0;
      }
    }
    return true;
  }
}
registerProcessor("nodo-talk", Talk);

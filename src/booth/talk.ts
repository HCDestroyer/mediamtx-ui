import { api, BoothError } from "./api";

// This phone's microphone, sent to the booth in small pieces, one request after another so they arrive in order.

const RATE = 48000;
/** Pieces of 100 ms that may wait: past it, the oldest go, to stay close to live. */
const WAITING = 8;
/** How long the network may fail before the voice ends (the booth gives it three seconds). */
const PATIENCE = 2500;

export type TalkEnd = "denied" | "noMic" | "taken" | "lost" | "ended";

/** joinPieces takes what waits, without the oldest when it is too much, as one body. */
export function joinPieces(pieces: ArrayBuffer[], most = WAITING): Uint8Array<ArrayBuffer> {
  const last = pieces.slice(-most);
  const out = new Uint8Array(last.reduce((n, p) => n + p.byteLength, 0));
  let at = 0;
  for (const p of last) {
    out.set(new Uint8Array(p), at);
    at += p.byteLength;
  }
  return out;
}

export class Talk {
  private session = "";
  private stream: MediaStream | null = null;
  private ctx: AudioContext | null = null;
  private waiting: ArrayBuffer[] = [];
  private sending = false;
  private failing = 0;
  private closed = false;

  /** On the air, and not still asking for the microphone. */
  get open(): boolean { return !!this.session; }

  /** onEnd: it ended by itself, and why. */
  constructor(private onEnd: (why: TalkEnd) => void) {}

  /** Opens the microphone, and only then the voice on the air: the music does not go down while the phone asks. */
  async start(): Promise<TalkEnd | null> {
    try {
      this.stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: false, noiseSuppression: true, autoGainControl: true },
      });
    } catch (e) {
      return e instanceof DOMException && e.name === "NotAllowedError" ? "denied" : "noMic";
    }
    try {
      const ctx = new AudioContext({ sampleRate: RATE, latencyHint: "interactive" });
      this.ctx = ctx;
      await ctx.audioWorklet.addModule("./talk-worklet.js");
      const node = new AudioWorkletNode(ctx, "nodo-talk", { numberOfOutputs: 0 });
      node.port.onmessage = (e: MessageEvent<ArrayBuffer>) => { this.waiting.push(e.data); void this.send(); };
      ctx.createMediaStreamSource(this.stream).connect(node);
      await ctx.resume();
    } catch {
      this.release();
      return "noMic";
    }
    // While the phone asks for its microphone the page may be hidden; if it stays so, whoever asked left.
    for (let i = 0; document.hidden && i < 20; i++) await new Promise((r) => setTimeout(r, 100));
    if (this.closed || document.hidden) {
      this.release();
      return "ended";
    }
    try {
      this.session = (await api.talkStart()).session;
    } catch (e) {
      this.release();
      return e instanceof BoothError && e.status === 409 ? "taken" : "lost";
    }
    if (this.closed) void this.stop();
    return null;
  }

  private async send(): Promise<void> {
    if (!this.session || this.sending) {
      if (this.waiting.length > WAITING) this.waiting = this.waiting.slice(-WAITING);
      return;
    }
    this.sending = true;
    while (this.session && this.waiting.length) {
      const body = joinPieces(this.waiting);
      this.waiting = [];
      try {
        await api.talkAudio(this.session, body);
        this.failing = 0;
      } catch (e) {
        if (!this.session) break;
        if (e instanceof BoothError) { this.finish("ended"); break; }
        this.failing ||= Date.now();
        if (Date.now() - this.failing > PATIENCE) { this.finish("lost"); break; }
        await new Promise((r) => setTimeout(r, 100));
      }
    }
    this.sending = false;
  }

  private finish(why: TalkEnd) {
    this.session = "";
    this.release();
    this.onEnd(why);
  }

  private release() {
    this.closed = true;
    this.stream?.getTracks().forEach((t) => t.stop());
    void this.ctx?.close().catch(() => undefined);
    this.stream = this.ctx = null;
    this.waiting = [];
  }

  async stop(): Promise<void> {
    const s = this.session;
    this.session = "";
    this.release();
    if (s) await api.talkStop(s).catch(() => undefined);
  }
}

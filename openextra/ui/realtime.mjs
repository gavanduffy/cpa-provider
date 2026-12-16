export function encodePCM16(samples, inputRate = 24000, outputRate = 24000) {
  const length = Math.floor((samples.length * outputRate) / inputRate);
  const bytes = new Uint8Array(length * 2);
  const view = new DataView(bytes.buffer);
  for (let i = 0; i < length; i++) {
    const pos = (i * inputRate) / outputRate;
    const left = Math.floor(pos);
    const frac = pos - left;
    const s = Math.max(
      -1,
      Math.min(1, (samples[left] || 0) * (1 - frac) + (samples[Math.min(left + 1, samples.length - 1)] || 0) * frac)
    );
    view.setInt16(i * 2, Math.round(s * (s < 0 ? 32768 : 32767)), true);
  }
  return bytes;
}

export function decodePCM16(bytes) {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const samples = new Float32Array(Math.floor(bytes.length / 2));
  for (let i = 0; i < samples.length; i++) {
    samples[i] = view.getInt16(i * 2, true) / 32768;
  }
  return samples;
}

export function pcmWav(chunks, rate = 24000) {
  const size = chunks.reduce((n, c) => n + c.length, 0);
  const out = new Uint8Array(44 + size);
  const view = new DataView(out.buffer);
  const writeStr = (off, s) => {
    for (let i = 0; i < s.length; i++) out[off + i] = s.charCodeAt(i);
  };
  writeStr(0, 'RIFF');
  view.setUint32(4, size + 36, true);
  writeStr(8, 'WAVE');
  writeStr(12, 'fmt ');
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  writeStr(36, 'data');
  view.setUint32(40, size, true);
  let off = 44;
  for (const chunk of chunks) {
    out.set(chunk, off);
    off += chunk.length;
  }
  return out;
}

function toBase64(bytes) {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 8192) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
  }
  return btoa(binary);
}

// MicRecorder captures mono 16 kHz PCM from the browser microphone and outputs
// a clean WAV Blob for one-click STT transcription.
export class MicRecorder {
  constructor() {
    this.chunks = [];
    this.active = false;
  }
  async start() {
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx || !navigator.mediaDevices?.getUserMedia) {
      throw new Error('Microphone recording requires HTTPS or localhost and a modern browser.');
    }
    this.chunks = [];
    this.context = new AudioCtx({ sampleRate: 16000 });
    await this.context.resume();
    this.stream = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: true, noiseSuppression: true },
      video: false,
    });
    this.input = this.context.createMediaStreamSource(this.stream);
    this.processor = this.context.createScriptProcessor(4096, 1, 1);
    this.silent = this.context.createGain();
    this.silent.gain.value = 0;
    this.input.connect(this.processor);
    this.processor.connect(this.silent);
    this.silent.connect(this.context.destination);
    this.active = true;
    this.processor.onaudioprocess = (ev) => {
      if (!this.active) return;
      this.chunks.push(encodePCM16(ev.inputBuffer.getChannelData(0), this.context.sampleRate, 16000));
    };
  }
  async stop() {
    this.active = false;
    if (this.processor) {
      this.processor.onaudioprocess = null;
      this.processor.disconnect();
    }
    this.input?.disconnect();
    this.silent?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    await this.context?.close().catch(() => {});
    const wav = pcmWav(this.chunks, 16000);
    this.chunks = [];
    return new Blob([wav], { type: 'audio/wav' });
  }
}

// RealtimeVoice connects to CLIProxyAPI's native /v1/realtime WebSocket route
// for full-duplex Codex / GPT-Realtime voice conversations.
export class RealtimeVoice {
  constructor(callbacks = {}) {
    this.callbacks = callbacks;
    this.sources = new Set();
    this.chunks = [];
    this.bytes = 0;
    this.ready = false;
    this.closed = false;
    this.muted = false;
  }
  async start({ key, model, instructions, voice, signal }) {
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx || !navigator.mediaDevices?.getUserMedia) {
      throw new Error('Realtime voice requires HTTPS or localhost and Web Audio microphone access.');
    }
    this.context = new AudioCtx({ sampleRate: 24000 });
    await this.context.resume();
    this.stream = await navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: true, noiseSuppression: true },
      video: false,
    });
    if (signal?.aborted || this.closed) {
      await this.stop();
      throw new DOMException('Stopped', 'AbortError');
    }
    this.abort = () => this.stop();
    signal?.addEventListener('abort', this.abort, { once: true });
    this.signal = signal;
    this.input = this.context.createMediaStreamSource(this.stream);
    this.processor = this.context.createScriptProcessor(2048, 1, 1);
    this.silent = this.context.createGain();
    this.silent.gain.value = 0;
    this.input.connect(this.processor);
    this.processor.connect(this.silent);
    this.silent.connect(this.context.destination);
    this.processor.onaudioprocess = (ev) => {
      if (!this.ready || this.muted || this.socket?.readyState !== WebSocket.OPEN) return;
      if (this.socket.bufferedAmount > 512 * 1024) return;
      const bytes = encodePCM16(ev.inputBuffer.getChannelData(0), this.context.sampleRate, 24000);
      this.socket.send(JSON.stringify({ type: 'input_audio_buffer.append', audio: toBase64(bytes) }));
    };
    const endpoint = new URL('/v1/realtime', location.origin);
    endpoint.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    endpoint.searchParams.set('model', model);
    endpoint.searchParams.set('auth_token', key);
    this.socket = new WebSocket(endpoint);
    this.timer = setTimeout(
      () => this.fail(new Error('Voice session did not become ready within 20s. Check your proxy client key and Codex account access.')),
      20000
    );
    this.socket.onmessage = (ev) => {
      if (this.closed) return;
      let data;
      try {
        data = JSON.parse(ev.data);
      } catch {
        return;
      }
      if (data.type === 'error') {
        this.fail(new Error(data.error?.message || 'Realtime voice error.'));
        return;
      }
      if (data.type === 'session.created') {
        this.actualModel = data.session?.model || model;
        this.socket.send(
          JSON.stringify({
            type: 'session.update',
            session: {
              type: 'realtime',
              instructions,
              audio: {
                input: {
                  format: { type: 'audio/pcm', rate: 24000 },
                  turn_detection: { type: 'server_vad', create_response: true, interrupt_response: true },
                },
                output: { format: { type: 'audio/pcm', rate: 24000 }, voice },
              },
            },
          })
        );
      }
      if (data.type === 'session.updated' && !this.ready) {
        clearTimeout(this.timer);
        this.ready = true;
        this.callbacks.onReady?.(this.actualModel);
        this.socket.send(
          JSON.stringify({
            type: 'response.create',
            response: {
              output_modalities: ['audio'],
              instructions: 'Greet the user briefly and ask how you can help.',
            },
          })
        );
      }
      if (data.type === 'input_audio_buffer.speech_started') this.interrupt();
      if (data.type === 'response.created') {
        this.chunks = [];
        this.bytes = 0;
      }
      if (data.type === 'response.output_audio.delta' || data.type === 'response.audio.delta') {
        const bytes = Uint8Array.from(atob(data.delta || ''), (c) => c.charCodeAt(0));
        this.play(bytes);
        if (this.bytes + bytes.length < 10 * 1024 * 1024) {
          this.chunks.push(bytes);
          this.bytes += bytes.length;
        }
        this.callbacks.onAudio?.(bytes.length);
        return;
      }
      if (data.type === 'response.done' && this.chunks.length) {
        this.callbacks.onRecording?.(pcmWav(this.chunks, 24000));
        this.chunks = [];
        this.bytes = 0;
      }
      this.callbacks.onEvent?.(data);
    };
    this.socket.onerror = () =>
      this.fail(new Error('Realtime WebSocket failed to connect. Verify your proxy client key and Codex access.'));
    this.socket.onclose = () => {
      if (!this.closed) this.fail(new Error('Realtime voice connection closed. Microphone released.'));
    };
  }
  play(bytes) {
    if (this.closed || !this.context || !bytes.length) return;
    const samples = decodePCM16(bytes);
    const buffer = this.context.createBuffer(1, samples.length, 24000);
    buffer.copyToChannel(samples, 0);
    const src = this.context.createBufferSource();
    src.buffer = buffer;
    src.connect(this.context.destination);
    const when = Math.max(this.context.currentTime + 0.025, this.nextPlayback || 0);
    this.nextPlayback = when + buffer.duration;
    this.sources.add(src);
    src.onended = () => {
      this.sources.delete(src);
      src.disconnect();
    };
    src.start(when);
  }
  interrupt() {
    for (const src of this.sources) {
      try {
        src.stop();
      } catch {}
    }
    this.sources.clear();
    this.nextPlayback = 0;
  }
  mute(val) {
    this.muted = val;
    this.stream?.getAudioTracks().forEach((t) => (t.enabled = !val));
    return this.muted;
  }
  fail(err) {
    if (this.closed) return;
    this.callbacks.onError?.(err);
    this.stop();
  }
  async stop() {
    this.closed = true;
    this.ready = false;
    clearTimeout(this.timer);
    this.signal?.removeEventListener('abort', this.abort);
    this.interrupt();
    if (this.processor) {
      this.processor.onaudioprocess = null;
      this.processor.disconnect();
    }
    this.input?.disconnect();
    this.silent?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    if (this.socket) {
      this.socket.onclose = null;
      this.socket.onerror = null;
      this.socket.onmessage = null;
      this.socket.close();
    }
    await this.context?.close().catch(() => {});
  }
}

export async function gatherICE(peer, signal, timeoutMs = 10000) {
  if (peer.iceGatheringState === 'complete') return peer.localDescription.sdp;
  return new Promise((resolve, reject) => {
    const cleanup = () => {
      clearTimeout(timer);
      peer.removeEventListener('icegatheringstatechange', check);
      signal?.removeEventListener('abort', abort);
    };
    const check = () => {
      if (peer.iceGatheringState === 'complete') {
        cleanup();
        resolve(peer.localDescription.sdp);
      }
    };
    const abort = () => {
      cleanup();
      reject(new DOMException('Stopped', 'AbortError'));
    };
    const timer = setTimeout(() => {
      cleanup();
      reject(new Error('Timed out gathering WebRTC ICE candidates. Try GPT-Realtime WebSocket instead.'));
    }, timeoutMs);
    peer.addEventListener('icegatheringstatechange', check);
    signal?.addEventListener('abort', abort, { once: true });
    if (signal?.aborted) abort();
    else check();
  });
}

import { speechRecognizer } from '@kit.CoreSpeechKit'
import { fileIo as fs } from '@kit.CoreFileKit'
import { Line, Store } from './Store'

// Core Speech Kit accepts raw mono 16 kHz audio in 20 or 40 ms packets.
// It is offline, including for the rolling preview. A saved recording is
// always transcribed anew, with a separate engine and a complete source.
export class LocalSpeech {
  private engine?: speechRecognizer.SpeechRecognitionEngine
  private session: string = Date.now().toString()
  private stopped: boolean = false
  private ready: boolean = false
  private complete: boolean = false
  private bytes: number = 0
  private pending: Uint8Array = new Uint8Array(0)
  private lines: Line[] = []
  private partial: string = ''
  private failure: string = ''
  private preview: (text: string) => void
  constructor(preview: (text: string) => void) { this.preview = preview }
  static supported(): boolean { return canIUse('SystemCapability.AI.SpeechRecognizer') }
  async start(): Promise<void> {
    if (!LocalSpeech.supported()) { throw new Error('unsupported') }
    const params: Record<string, Object> = { 'locate': 'CN', 'recognizerMode': 'long' }
    const e = await speechRecognizer.createEngine({ language: 'zh-CN', online: 1, extraParams: params })
    if (this.stopped) { e.shutdown(); return }
    this.engine = e
    const listener: speechRecognizer.RecognitionListener = {
      onStart: () => { this.ready = true },
      onEvent: () => {},
      onComplete: () => { this.complete = true },
      onError: (_id: string, code: number, message: string) => { this.failure = code.toString() + ' ' + message },
      onResult: (_id: string, result: speechRecognizer.SpeechRecognitionResult) => {
        if (this.stopped) { return }
        this.partial = result.result.trim()
        if (this.partial) { this.preview(this.partial) }
        if (result.isFinal || result.isLast) { this.commit() }
        if (result.isLast) { this.complete = true }
      }
    }
    e.setListener(listener)
    // Supplying recognitionMode=0 would open a second microphone. The
    // default file mode takes only the samples passed to writeAudio.
    e.startListening({ sessionId: this.session, audioInfo: { audioType: 'pcm', sampleRate: 16000, soundChannel: 1, sampleBit: 16 } })
    await this.wait(false)
  }
  private async wait(end: boolean): Promise<void> {
    let until = Date.now() + (end ? 20000 : 8000)
    while (!this.stopped && !this.failure && !(end ? this.complete : this.ready)) {
      if (Date.now() > until) { throw new Error('timeout') }
      await new Promise<void>(resolve => setTimeout(resolve, 40))
    }
    if (this.failure) { throw new Error(this.failure) }
  }
  private commit(): void {
    if (!this.partial) { return }
    const i = this.lines.length
    this.lines.push({ idx: i, start: i > 0 ? this.lines[i - 1].end : 0, end: this.bytes / 32000, text: this.partial, speaker: -1 })
    this.partial = ''
  }
  append(data: ArrayBuffer): void {
    if (!this.ready || this.stopped) { return }
    if (this.failure || this.complete) { throw new Error('ended') }
    const chunk = new Uint8Array(this.pending.length + data.byteLength)
    chunk.set(this.pending)
    chunk.set(new Uint8Array(data), this.pending.length)
    let pos = 0
    while (pos + 640 <= chunk.length) {
      this.engine?.writeAudio(this.session, chunk.slice(pos, pos + 640))
      pos += 640
      this.bytes += 640
    }
    this.pending = chunk.slice(pos)
  }
  async file(path: string): Promise<Line[]> {
    const file = fs.openSync(path, fs.OpenMode.READ_ONLY)
    try {
      await this.start()
      // All library audio has a canonical 44-byte PCM header.
      const size = fs.statSync(file.fd).size
      fs.readSync(file.fd, new ArrayBuffer(44))
      for (let pos = 44; pos < size; pos += 1280) {
        if (this.stopped) { throw new Error('cancelled') }
        const packet = new ArrayBuffer(1280)
        if (fs.readSync(file.fd, packet) <= 0) { throw new Error('read') }
        this.append(packet)
        await new Promise<void>(resolve => setTimeout(resolve, 40))
      }
      this.engine?.finish(this.session)
      await this.wait(true)
      this.commit()
      return this.lines
    } finally {
      fs.closeSync(file)
      this.close()
    }
  }
  close(): void {
    this.stopped = true
    const e = this.engine
    this.engine = undefined
    if (e) {
      try { if (!this.complete) { e.cancel(this.session) } } catch (_) {}
      try { e.shutdown() } catch (_) {}
    }
  }
}

interface ServiceResult { system: boolean }

// Called only after the user approves the selected service. LocalSpeech
// cannot upload, and cancelling it never retries the external service.
export async function transcribeWithFallback(store: Store, id: string, offline: () => Promise<void>): Promise<void> {
  const result = await store.call<ServiceResult>('transcribe', { id: id, canFallback: LocalSpeech.supported() })
  if (result.system) { await offline() }
}

import { audio } from '@kit.AudioKit'
import { media } from '@kit.MediaKit'
import { fileIo as fs } from '@kit.CoreFileKit'
import { BusinessError } from '@kit.BasicServicesKit'

// One append-only track per input. Only a closed track can be finalized.
export class Track {
  private file: fs.File
  private capturer?: audio.AudioCapturer
  private system: boolean
  private tick: (data: ArrayBuffer, seconds: number) => void
  private failed: () => void
  focus?: (available: boolean) => void
  private replaceInput: boolean = false
  private lastSync: number = 0
  private closed: boolean = false
  paused: boolean = false
  bytes: number = 0

  constructor(dir: string, system: boolean, tick: (data: ArrayBuffer, seconds: number) => void, failed: () => void) {
    this.file = fs.openSync(dir + (system ? '/system.pcm' : '/mic.pcm'), fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.APPEND)
    this.system = system
    this.tick = tick
    this.failed = failed
  }
  append(buffer: ArrayBuffer): void {
    if (this.closed || this.paused) { return }
    try {
      let n = 0
      while (n < buffer.byteLength) {
        const wrote = fs.writeSync(this.file.fd, n === 0 ? buffer : buffer.slice(n))
        if (wrote <= 0) { throw new Error('write') }
        n += wrote
      }
      this.bytes += n
      if (this.bytes - this.lastSync >= 320000) {
        this.lastSync = this.bytes
        fs.fsync(this.file.fd).catch(() => this.failed())
      }
    } catch (_) {
      this.paused = true
      this.failed()
      return
    }
    this.tick(buffer, this.bytes / 32000)
  }
  async start(): Promise<void> {
    const options: audio.AudioCapturerOptions = {
      streamInfo: { samplingRate: audio.AudioSamplingRate.SAMPLE_RATE_16000, channels: audio.AudioChannel.CHANNEL_1,
        sampleFormat: audio.AudioSampleFormat.SAMPLE_FORMAT_S16LE, encodingType: audio.AudioEncodingType.ENCODING_TYPE_RAW },
      capturerInfo: { source: audio.SourceType.SOURCE_TYPE_MIC, capturerFlags: 0 }
    }
    if (this.system) {
      options.playbackCaptureMode = audio.AudioPlaybackCaptureMode.MODE_MEDIA | audio.AudioPlaybackCaptureMode.MODE_EXCLUDING_SELF
    }
    const capture = await audio.createAudioCapturer(options)
    if (this.closed) { await capture.release(); throw new Error() }
    this.capturer = capture
    capture.on('readData', (data: ArrayBuffer) => { if (capture === this.capturer) { this.append(data) } })
    capture.on('audioInterrupt', (event: audio.InterruptEvent) => {
      if (capture === this.capturer) { this.interruption(event.hintType) }
    })
    await this.resume()
  }
  interruption(hint: audio.InterruptHint): void {
    if (this.closed) { return }
    if (!this.focus) {
      if (!this.paused && (hint === audio.InterruptHint.INTERRUPT_HINT_STOP || hint === audio.InterruptHint.INTERRUPT_HINT_PAUSE)) { this.failed() }
      return
    }
    if (hint === audio.InterruptHint.INTERRUPT_HINT_STOP || hint === audio.InterruptHint.INTERRUPT_HINT_PAUSE ||
      hint === audio.InterruptHint.INTERRUPT_HINT_MUTE) {
      if (hint === audio.InterruptHint.INTERRUPT_HINT_STOP && this.capturer) { this.replaceInput = true }
      this.paused = true
      this.focus(false)
    } else if (hint === audio.InterruptHint.INTERRUPT_HINT_RESUME || hint === audio.InterruptHint.INTERRUPT_HINT_UNMUTE) {
      this.focus(true)
    }
  }
  async resume(): Promise<void> {
    if (this.closed) { throw new Error() }
    const capture = this.capturer
    if (this.replaceInput) {
      if (capture) { await capture.release(); this.capturer = undefined }
      this.replaceInput = false
      try { await this.start() } catch (_) { this.replaceInput = true; throw new Error() }
      return
    }
    if (capture) {
      if (this.system) {
        await new Promise<void>((resolve, reject) => {
          capture.requestPlaybackCaptureStart((state: audio.PlaybackCaptureStartState) => {
            if (state === audio.PlaybackCaptureStartState.STATE_SUCCESS) { resolve() } else { reject(new Error('permission')) }
          })
        })
      } else {
        await capture.start()
      }
    }
    this.paused = false
  }
  async pause(): Promise<void> {
    this.paused = true
    if (this.capturer && (!this.focus || this.capturer.state === audio.AudioState.STATE_RUNNING)) {
      await this.capturer.stop()
    }
  }
  async close(): Promise<void> {
    if (this.closed) { return }
    this.closed = true
    const capture = this.capturer
    if (capture) {
      try { capture.off('audioInterrupt') } catch (_) {}
      try { capture.off('readData') } catch (_) {}
      try { await capture.stop() } catch (_) {}
      try { await capture.release() } catch (_) {}
    }
    try { await fs.fsync(this.file.fd) } finally { fs.closeSync(this.file) }
  }
}

// AVPlayer needs the file descriptor until release, including during seeks.
export class Player {
  private av?: media.AVPlayer
  private file?: fs.File
  private generation: number = 0
  async close(): Promise<void> {
    this.generation++
    const av = this.av
    const file = this.file
    this.av = undefined
    this.file = undefined
    try { await av?.release() } catch (_) {}
    if (file) { fs.closeSync(file) }
  }
  async open(path: string, onTime: (n: number) => void, onState: (s: string) => void, muted: boolean = false): Promise<void> {
    const current = ++this.generation
    const av = await media.createAVPlayer()
    if (this.generation !== current) { await av.release(); return }
    this.av = av
    this.file = fs.openSync(path, fs.OpenMode.READ_ONLY)
    av.on('timeUpdate', (n: number) => { if (current === this.generation) { onTime(n / 1000) } })
    av.on('error', (_err: BusinessError) => { if (current === this.generation) { onState('error') } })
    av.on('stateChange', (s: string) => {
      if (current !== this.generation) { return }
      if (s === 'initialized') {
        av.prepare().catch(() => { if (current === this.generation) { onState('error') } })
      } else {
        if (s === 'prepared' && muted) { av.setVolume(0) }
        onState(s)
      }
    })
    av.fdSrc = { fd: this.file.fd }
  }
  async toggle(): Promise<void> {
    const av = this.av
    if (!av) { return }
    if (av.state === 'playing') { await av.pause() } else { await av.play() }
  }
  speed(rate: number): void {
    const options = [media.PlaybackSpeed.SPEED_FORWARD_1_00_X, media.PlaybackSpeed.SPEED_FORWARD_1_25_X,
      media.PlaybackSpeed.SPEED_FORWARD_1_50_X, media.PlaybackSpeed.SPEED_FORWARD_2_00_X]
    this.av?.setSpeed(options[[1, 1.25, 1.5, 2].indexOf(rate)])
  }
  seek(seconds: number): void { this.av?.seek(Math.round(seconds * 1000), media.SeekMode.SEEK_CLOSEST) }
}

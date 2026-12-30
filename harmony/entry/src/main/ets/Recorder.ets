import { LengthMetrics } from '@kit.ArkUI'
import { abilityAccessCtrl, common } from '@kit.AbilityKit'
import { Track } from './Audio'
import { Notebook, Mixer } from './Notebook'
import { Store, Models, clock, Line, Silence, RecordingGap } from './Store'
import { LocalSpeech } from './Speech'
import { fileIo as fs } from '@kit.CoreFileKit'
import { caption } from './Controls'

// Times are measured in captured samples, independent of timer throttling.
// A negative result means the user has had the full countdown to intervene.
export class SilenceWatch {
  private lastSound: number = 0
  reset(time: number): void { this.lastSound = time }
  tick(policy: Silence, data: ArrayBuffer, time: number, through: number): number {
    const pcm = new Int16Array(data)
    let sum = 0
    for (let i = 0; i < pcm.length; i++) { sum += pcm[i] * pcm[i] }
    if (Math.sqrt(sum / Math.max(1, pcm.length)) / 32768 >= policy.level) {
      this.lastSound = Math.max(this.lastSound, time)
      return 0
    }
    const silent = through - this.lastSound - policy.after
    if (silent < 0) { return 0 }
    return silent >= policy.countdown ? -1 : Math.ceil(policy.countdown - silent)
  }
}

// Implemented by the handheld entry only. The PC HAP does not import the
// background task service or request its permission.
export interface CaptureTask {
  onLoss: () => void
  acquire(): Promise<void>
  release(): Promise<void>
}

// The window owns the tracks. Navigating away only removes the card.
@Observed
export class RecordingSession {
  store: Store
  book: Notebook = new Notebook(new Store(), '')
  private mixer: Mixer = new Mixer()
  private position: number = 0
  constructor(store: Store) { this.store = store }
  notify: (text: ResourceStr) => void = () => {}
  done: (id: string) => void = () => {}
  private directory: string = ''
  private tracks: Track[] = []
  private speech?: LocalSpeech
  private stopTinyPreview?: () => void
  private task?: CaptureTask
  private foreground: boolean = true
  private gaps: RecordingGap[] = []
  private resumeAllowed: boolean = false
  private loss: boolean = false
  private starting: boolean = false
  interrupted: boolean = false
  foregroundOnly: boolean = false
  private async keepAlive(): Promise<void> {
    if (!this.task) { return }
    if (!this.foreground || this.closed) { throw new Error() }
    try { await this.task.acquire(); this.foregroundOnly = false }
    catch (_) { this.foregroundOnly = true }
    if (this.closed || !this.foreground) { await this.endTask(); throw new Error() }
  }
  private async endTask(): Promise<void> {
    try { await this.task?.release() } catch (_) { this.notify($r('app.string.background_stop_failed')) }
  }
  visible(value: boolean): void {
    this.foreground = value
    if (!this.task || this.closed || !this.active) { return }
    if (!value && this.foregroundOnly && !this.paused) { this.focus(false) }
    if (value) { this.drainFocus() }
  }
  // interruptions.json travels with the PCM in core.FinishLive. Frame counts
  // exclude pauses. Wall time is in seconds, as in core.RecordingInterruption.
  private saveGaps(): void {
    const path = this.directory + '/interruptions.json'
    try {
      const file = fs.openSync(path + '.tmp', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try {
        const text = JSON.stringify(this.gaps)
        if (fs.writeSync(file.fd, text) !== text.length) { throw new Error() }
        fs.fsyncSync(file.fd)
      } finally { fs.closeSync(file) }
      fs.renameSync(path + '.tmp', path)
    } catch (_) { this.notify($r('app.string.gap_failed')) }
  }
  private focus(available: boolean): void {
    if (this.closed || this.saving || (!this.active && !this.starting)) { return }
    if (this.paused && !this.interrupted && !this.starting) { return }
    this.resumeAllowed = available
    if (!available && (!this.paused || this.starting)) {
      this.loss = true
      for (const track of this.tracks) { track.paused = true }
    }
    this.drainFocus()
  }
  private drainFocus(): void {
    if (!this.active || this.closed || this.busy) { return }
    if (this.loss) { this.hold(true) }
    else if (this.interrupted && this.foreground && this.resumeAllowed) { this.pause() }
  }
  private async hold(interrupted: boolean): Promise<void> {
    this.busy = true
    this.loss = false
    this.interrupted = interrupted
    this.paused = true
    this.keepRecording()
    if (interrupted) {
      this.book.interrupted = true
      this.book.draft = ''
      this.speech?.close()
      this.speech = undefined
      this.stopTinyPreview?.()
      this.stopTinyPreview = undefined
      this.message = $r('app.string.capture_interrupted')
      const last = this.gaps[this.gaps.length - 1]
      if (!last || last.resumed !== undefined) {
        this.gaps.push({ frame: Math.floor(this.tracks[0].bytes / 2), interrupted: Date.now() / 1000 })
        this.saveGaps()
      }
    }
    try {
      for (const track of this.tracks) { await track.pause() }
      if (this.preview && this.previewMode === 'system') { this.send(this.mixer.flush()) }
    } catch (_) { this.busy = false; this.interrupt(); return }
    await this.endTask()
    this.busy = false
    this.drainFocus()
  }
  playbackSupported: boolean = canIUse('SystemCapability.Multimedia.Audio.PlaybackCapture')
  mic: boolean = true
  system: boolean = false
  live: boolean = LocalSpeech.supported()
  // Keep the user's live preference separate from the current recording.
  language: string = ''
  tinyAvailable: boolean = false
  tinySelected: boolean = false
  tinyReady: boolean = false
  tinyHasPacks: boolean = false
  disableSystem: boolean = false
  preview: boolean = false
  previewMode: string = ''
  private inputsRestored: boolean = false
  syncConfig(config: Models): void {
    this.language = config.language || ''
    this.tinyAvailable = !!config.tinyAvailable
    this.tinySelected = !!config.tinySelected
    this.tinyReady = !!config.tinyReady
    this.tinyHasPacks = !!config.tinyHasPacks
    this.disableSystem = !!config.disableSystem
    if (!this.inputsRestored && !this.live && this.tinyAvailable) { this.live = true }
  }
  canPreview(): boolean {
    if (this.tinySelected) {
      return this.tinyReady || (LocalSpeech.supported() && LocalSpeech.allows(this.language) && !this.disableSystem)
    }
    return LocalSpeech.supported() && LocalSpeech.allows(this.language)
  }
  previewHint(): Resource {
    if (this.tinySelected && !this.tinyReady) {
      return this.tinyHasPacks ? $r('app.string.tiny_pack_missing') : $r('app.string.tiny_need_pack')
    }
    return $r('app.string.preview_unavailable')
  }
  active: boolean = false
  paused: boolean = false
  busy: boolean = false
  saving: boolean = false
  message: ResourceStr = ''
  elapsed: number = 0
  micLevel: number = 0
  systemLevel: number = 0
  micHistory: number[] = []
  systemHistory: number[] = []
  silence?: Silence
  remaining: number = 0
  private watch: SilenceWatch = new SilenceWatch()
  keepRecording(): void { this.remaining = 0; this.watch.reset(this.elapsed) }
  private closed: boolean = false
  private lastMic: number = 0
  private lastSystem: number = 0

  // Store only the choice of sources and live text. Never start on launch.
  restore(): void {
    try {
      const values = fs.readTextSync(this.store.home + '/inputs').split(',')
      if (!['mic', 'system', 'both'].includes(values[0])) { return }
      this.inputsRestored = true
      this.system = this.playbackSupported && values[0] !== 'mic'
      this.mic = !this.system || values[0] !== 'system'
      this.live = (LocalSpeech.supported() || this.tinyAvailable) && values[1] === 'live'
    } catch (_) {}
  }
  select(mic: boolean, system: boolean, live: boolean): void {
    if (this.active || this.busy || !(mic || system)) { return }
    this.mic = mic
    this.system = system
    this.live = live
    try {
      const fd = fs.openSync(this.store.home + '/inputs', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { fs.writeSync(fd.fd, (mic ? (system ? 'both' : 'mic') : 'system') + (live ? ',live' : '')) }
      finally { fs.closeSync(fd) }
    } catch (_) { this.notify($r('app.string.failed')) }
  }
  async close(): Promise<void> {
    this.closed = true
    this.book.close()
    await this.release()
  }
  private samples(data: ArrayBuffer, time: number, system: boolean): void {
    if (this.closed || this.paused || this.loss) { return }
    if (this.silence && this.active && !this.busy) {
      // Count only audio that has arrived from both tracks.
      const end = this.system && this.mic ? Math.min(this.lastSystem, this.lastMic) : time
      const left = this.watch.tick(this.silence, data, time, end)
      if (left < 0) { this.finish(); return }
      if (left !== this.remaining) { this.remaining = left }
    }
    if (time >= (system ? this.lastSystem : this.lastMic) + 0.08) {
      this.elapsed = Math.max(this.elapsed, time)
      const v = new Int16Array(data)
      let peak = 0
      for (let i = 0; i < v.length; i += 4) { peak = Math.max(peak, Math.abs(v[i])) }
      const level = Math.max(0, Math.min(1, (20 * Math.log10(Math.max(1, peak) / 32768) + 55) / 45))
      if (system) {
        this.lastSystem = time; this.systemLevel = level
        this.systemHistory = this.systemHistory.slice(-19).concat([level])
      } else {
        this.lastMic = time; this.micLevel = level
        this.micHistory = this.micHistory.slice(-19).concat([level])
      }
    }
    if (this.preview && this.previewMode === 'system') { this.send(this.mixer.feed(data, time, system, this.system && this.mic)) }
  }
  private send(data: ArrayBuffer): void {
    if (!data.byteLength) { return }
    this.position += data.byteLength / 32000
    try { this.speech?.append(data) } catch (_) { this.noPreview() }
  }
  retry(): void {
    if (this.closed || this.paused || this.saving || !this.preview) { return }
    if (this.previewMode === 'tiny') {
      if (this.stopTinyPreview || !this.directory) { return }
      const book = this.book
      this.message = ''
      const stop = this.store.streamPreview(this.directory, this.mic, this.system, (turns: Line[], warn: string) => {
        if (this.closed || this.stopTinyPreview !== stop) { return }
        for (const line of turns) { book.append(line, 0) }
        if (warn) { this.message = warn }
      }, (err: string) => {
        if (this.stopTinyPreview !== stop) { return }
        this.stopTinyPreview = undefined
        book.interrupted = true
        book.draft = ''
        this.message = err || $r('app.string.preview_failed')
      })
      this.stopTinyPreview = stop
      return
    }
    if (this.speech) { return }
    const offset = this.position
    const book = this.book
    this.message = ''
    const speech = new LocalSpeech((text: string) => { book.draft = text; book.revision++ },
      (line: Line) => book.append(line, offset))
    this.speech = speech
    speech.start().catch(() => { if (speech === this.speech) { this.noPreview() } })
  }
  private noPreview(): void {
    this.book.interrupted = true
    this.book.draft = ''
    this.speech?.close()
    this.speech = undefined
    this.stopTinyPreview?.()
    this.stopTinyPreview = undefined
    this.message = $r('app.string.preview_failed')
  }
  async start(ctx: common.UIAbilityContext, folder: string, task?: CaptureTask): Promise<void> {
    if (this.closed || this.busy || this.active) { return }
    this.busy = true
    try {
      if (this.mic) {
        const result = await abilityAccessCtrl.createAtManager().requestPermissionsFromUser(ctx, ['ohos.permission.MICROPHONE'])
        if (result.authResults[0] !== 0) { this.message = $r('app.string.mic_denied'); return }
      }
    } catch (_) { this.message = $r('app.string.record_failed'); return }
    finally { this.busy = false }
    await this.begin(folder, task, (track: Track) => track.start())
  }
  async begin(folder: string, task: CaptureTask | undefined, startTrack: (track: Track) => Promise<void>): Promise<void> {
    if (this.closed || this.busy || this.active || (!this.mic && !this.system)) { return }
    this.busy = true
    this.task = task
    if (task) { task.onLoss = () => this.focus(false) }
    this.resumeAllowed = this.interrupted = this.loss = this.foregroundOnly = false
    this.gaps = []
    this.starting = true
    this.micHistory = []; this.systemHistory = []
    this.lastMic = this.lastSystem = this.micLevel = this.systemLevel = 0
    this.paused = false
    if (this.live && this.tinySelected && this.tinyReady) {
      this.preview = true
      this.previewMode = 'tiny'
    } else if (this.live && LocalSpeech.supported() && LocalSpeech.allows(this.language) && (!this.tinySelected || !this.disableSystem)) {
      this.preview = true
      this.previewMode = 'system'
    } else {
      this.preview = false
      this.previewMode = ''
    }
    this.message = ''
    this.mixer = new Mixer()
    this.position = 0
    this.elapsed = 0
    this.keepRecording()
    try {
      await this.keepAlive()
      if (this.closed) { await this.release(); return }
      this.directory = await this.store.call<string>('start', { folder: folder, mic: this.mic, system: this.system })
      this.book = new Notebook(this.store, this.directory)
      if (this.preview && this.previewMode === 'system') { this.retry() }
      // Ask for system capture first, so no mic samples are collected while
      // the permission dialog is on the screen.
      for (const system of [true, false]) {
        if (this.closed) { await this.release(); return }
        if (system ? !this.system : !this.mic) { continue }
        const track = new Track(this.directory, system, (buffer, seconds) => {
          this.samples(buffer, seconds, system)
        }, () => this.interrupt())
        if (task) { track.focus = (available: boolean) => this.focus(available) }
        this.tracks.push(track)
        await startTrack(track)
      }
      if (this.closed) { await this.release(); return }
      this.active = true
      if (this.preview && this.previewMode === 'tiny') { this.retry() }
      if (this.foregroundOnly && !this.foreground) { this.focus(false) }
    } catch (_) {
      await this.release()
      if (this.directory) {
        try {
          const id = await this.store.call<string>('finish', { value: this.directory })
          if (id) { this.done(id) }
        } catch (_) {}
      }
      this.directory = ''
      this.message = $r('app.string.record_failed')
    } finally { this.busy = this.starting = false; this.drainFocus() }
  }
  private async release(): Promise<void> {
    this.speech?.close()
    this.speech = undefined
    this.stopTinyPreview?.()
    this.stopTinyPreview = undefined
    const closing = this.tracks
    this.tracks = []
    for (const track of closing) {
      try { await track.close() } catch (_) { this.message = $r('app.string.interrupted') }
    }
    await this.endTask()
  }
  private interrupt(): void {
    if (!this.closed && this.active && !this.busy) {
      this.notify($r('app.string.interrupted'))
      this.finish()
    }
  }
  async pause(): Promise<void> {
    if (this.closed || this.busy || !this.active) { return }
    if (this.task) {
      this.resumeAllowed = false
      if (!this.paused) { await this.hold(false); return }
      this.busy = this.starting = true
      try {
        await this.keepAlive()
        for (const track of this.tracks) { await track.resume() }
        if (this.foregroundOnly && !this.foreground) { this.focus(false) }
        if (this.loss || this.closed) { return }
        if (this.interrupted) {
          const last = this.gaps[this.gaps.length - 1]
          last.resumed = Math.max(last.interrupted, Date.now() / 1000)
          this.saveGaps()
          this.interrupted = false
        }
        this.keepRecording()
        this.paused = false
        this.message = ''
        if (this.preview && ((this.previewMode === 'tiny' && !this.stopTinyPreview) || (this.previewMode === 'system' && !this.speech))) { this.retry() }
      } catch (_) {
        this.message = $r('app.string.resume_failed')
        await this.endTask()
      } finally { this.busy = this.starting = false; this.drainFocus() }
      return
    }
    this.busy = true
    try {
      for (const track of this.tracks) {
        if (this.paused) { await track.resume() } else { await track.pause() }
      }
      if (!this.paused && this.preview && this.previewMode === 'system') { this.send(this.mixer.flush()) }
      this.keepRecording()
      this.paused = !this.paused
    } catch (_) { this.busy = false; this.interrupt(); return }
    this.busy = false
  }
  async finish(): Promise<void> {
    if (this.busy || !this.active) { return }
    this.busy = true
    this.keepRecording()
    this.saving = true
    this.message = ''
    this.active = false
    try {
      this.paused = true
      if (this.preview && this.previewMode === 'system') { this.send(this.mixer.flush()) }
      if (this.previewMode === 'tiny') {
        // TinyPreview decodes incrementally at pauses; full-file TinyASR runs after saving.
        this.book.interrupted = true
      }
      const speech = this.speech
      this.speech = undefined
      await this.release()
      if (speech && !(await speech.flush())) { this.book.interrupted = true }
      if (this.gaps.length) { this.saveGaps() }
      const id = await this.book.finish()
      this.done(id)
    } catch (e) { this.message = (e as Error).message || $r('app.string.record_failed'); this.done('') }
    finally { this.directory = ''; this.elapsed = 0; this.saving = false; this.busy = false }
  }
}

@Component
export struct RecordButton {
  @ObjectLink session: RecordingSession
  show: () => void = () => {}
  start: () => void = () => {}
  @Builder
  sources() {
    Menu() {
      if (this.session.playbackSupported) {
        MenuItem({ content: $r('app.string.both') }).selected(this.session.mic && this.session.system)
          .onClick(() => this.session.select(true, true, this.session.live))
      }
      MenuItem({ content: $r('app.string.only_mic') }).selected(this.session.mic && !this.session.system)
        .onClick(() => this.session.select(true, false, this.session.live))
      if (this.session.playbackSupported) {
        MenuItem({ content: $r('app.string.only_system') }).selected(!this.session.mic && this.session.system)
          .onClick(() => this.session.select(false, true, this.session.live))
      }
      if (LocalSpeech.supported() || this.session.tinyAvailable) {
        MenuItem({ content: this.session.canPreview() ? $r('app.string.preview') : this.session.previewHint() })
          .selected(this.session.live && this.session.canPreview()).enabled(this.session.canPreview())
          .onClick(() => this.session.select(this.session.mic, this.session.system, !this.session.live))
      }
    }
  }
  build() {
    if (this.session.saving) {
      Row({ space: 8 }) {
        LoadingProgress().width(18).height(18).color($r('app.color.accent'))
        caption($r('app.string.saving'))
      }.width('100%').height(40).justifyContent(FlexAlign.Center)
    } else if (this.session.active) {
      Button({ type: ButtonType.Normal }) {
        Row({ space: 8 }) {
          Circle().width(10).height(10).fill(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
          Text(this.session.paused ? $r('app.string.paused') : $r('app.string.recording')).fontSize(14)
            .fontColor(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
          Text(clock(this.session.elapsed)).fontFamily('Geist').fontFeature('"tnum" 1').fontSize(14)
            .fontColor(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
        }
      }.width('100%').height(40).borderRadius(8).padding(0).onClick(this.show)
        .backgroundColor(this.session.paused ? $r('app.color.hover') : $r('app.color.tint'))
    } else {
      Row() {
        Button({ type: ButtonType.Normal }) {
          Row({ space: 8 }) {
            Image($r('app.media.ic_microphone_inverse')).width(18).height(18)
            Text($r('app.string.record')).fontSize(16).fontWeight(FontWeight.Medium).fontColor(Color.White)
          }
        }.height(40).layoutWeight(1).padding({ left: 40 }).backgroundColor(Color.Transparent).onClick(this.start)
        Button({ type: ButtonType.Normal }) {
          Image($r('app.media.ic_chevrondown_inverse')).width(18).height(18)
        }.height(40).width(40).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.sources'))
          .bindMenu(this.sources)
      }.width('100%').height(40).backgroundColor('#0071E3').borderRadius(12).clip(true).enabled(!this.session.busy)
    }
  }
}

@Component
export struct RecordingControls {
  @ObjectLink session: RecordingSession
  build() {
    Row({ space: 12 }) {
      Circle().width(10).height(10).fill(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
      Text(this.session.paused ? $r('app.string.paused') : $r('app.string.recording'))
        .fontWeight(FontWeight.Medium).fontSize(16).fontColor($r('app.color.ink'))
      Text(clock(this.session.elapsed)).fontFamily('Geist').fontFeature('"tnum" 1').fontSize(16).fontColor($r('app.color.dim'))
      Blank()
      Button(this.session.paused ? $r('app.string.resume') : $r('app.string.pause'), { type: ButtonType.Normal })
        .height(36).borderRadius(8).fontSize(14).fontColor($r('app.color.ink')).backgroundColor($r('app.color.page'))
        .onClick(() => this.session.pause())
      Button($r('app.string.finish'), { type: ButtonType.Normal }).height(36).borderRadius(8).fontSize(14)
        .fontColor(Color.White).backgroundColor('#0071E3').onClick(() => this.session.finish())
    }.width('100%').enabled(!this.session.busy)
  }
}

@Component
export struct LiveCard {
  @ObjectLink session: RecordingSession
  show: () => void = () => {}
  @Builder
  meter(symbol: Resource, label: Resource, level: () => number) {
    Row({ space: 8 }) {
      Image(symbol).width(18).height(18)
      caption(label)
      Progress({ value: this.session.paused ? 0 : level() * 100, total: 100, type: ProgressType.Linear })
        .width(104).color($r('app.color.accent')).backgroundColor($r('app.color.selected'))
    }.height(28)
  }
  build() {
    Column({ space: 12 }) {
      RecordingControls({ session: this.session })
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(24) } }) {
        if (this.session.mic) { this.meter($r('app.media.ic_microphone'), $r('app.string.mic'), () => this.session.micLevel) }
        if (this.session.system) { this.meter($r('app.media.ic_volumehigh'), $r('app.string.system_audio'), () => this.session.systemLevel) }
      }.width('100%')
      if (this.session.live && !this.session.preview) { caption(this.session.previewHint()) }
      if (this.session.preview) {
        Text($r('app.string.show_live')).fontSize(14).fontColor($r('app.color.accent')).onClick(this.show)
      }
    }.width('100%').padding(16).alignItems(HorizontalAlign.Start).backgroundColor($r('app.color.fill')).borderRadius(16)
  }
}

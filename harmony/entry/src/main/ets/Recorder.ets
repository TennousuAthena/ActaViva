import { LengthMetrics } from '@kit.ArkUI'
import { abilityAccessCtrl, common } from '@kit.AbilityKit'
import { Track } from './Audio'
import { Notebook, Mixer } from './Notebook'
import { Store, clock, Line } from './Store'
import { LocalSpeech } from './Speech'
import { fileIo as fs } from '@kit.CoreFileKit'
import { caption } from './Controls'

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
  playbackSupported: boolean = canIUse('SystemCapability.Multimedia.Audio.PlaybackCapture')
  mic: boolean = true
  system: boolean = false
  live: boolean = LocalSpeech.supported()
  active: boolean = false
  paused: boolean = false
  busy: boolean = false
  saving: boolean = false
  message: ResourceStr = ''
  elapsed: number = 0
  micLevel: number = 0
  systemLevel: number = 0
  private closed: boolean = false
  private lastMic: number = 0
  private lastSystem: number = 0

  // Store only the choice of sources and live text. Never start on launch.
  restore(): void {
    try {
      const values = fs.readTextSync(this.store.home + '/inputs').split(',')
      if (!['mic', 'system', 'both'].includes(values[0])) { return }
      this.system = this.playbackSupported && values[0] !== 'mic'
      this.mic = !this.system || values[0] !== 'system'
      this.live = LocalSpeech.supported() && values[1] === 'live'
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
  close(): void {
    this.closed = true
    this.book.close()
    this.release()
  }
  private samples(data: ArrayBuffer, time: number, system: boolean): void {
    if (this.closed || this.paused) { return }
    if (time >= (system ? this.lastSystem : this.lastMic) + 0.08) {
      this.elapsed = Math.max(this.elapsed, time)
      const v = new Int16Array(data)
      let peak = 0
      for (let i = 0; i < v.length; i += 4) { peak = Math.max(peak, Math.abs(v[i])) }
      const level = Math.max(0, Math.min(1, (20 * Math.log10(Math.max(1, peak) / 32768) + 55) / 45))
      if (system) { this.lastSystem = time; this.systemLevel = level }
      else { this.lastMic = time; this.micLevel = level }
    }
    if (this.live) { this.send(this.mixer.feed(data, time, system, this.system && this.mic)) }
  }
  private send(data: ArrayBuffer): void {
    if (!data.byteLength) { return }
    this.position += data.byteLength / 32000
    try { this.speech?.append(data) } catch (_) { this.noPreview() }
  }
  retry(): void {
    if (this.closed || this.paused || this.saving || this.speech || !this.live) { return }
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
    this.message = $r('app.string.preview_failed')
  }
  async start(ctx: common.UIAbilityContext, folder: string): Promise<void> {
    if (this.closed || this.busy || this.active || (!this.mic && !this.system)) { return }
    this.busy = true
    this.lastMic = this.lastSystem = this.micLevel = this.systemLevel = 0
    this.paused = false
    this.message = ''
    this.mixer = new Mixer()
    this.position = 0
    this.elapsed = 0
    try {
      if (this.mic) {
        const result = await abilityAccessCtrl.createAtManager().requestPermissionsFromUser(ctx, ['ohos.permission.MICROPHONE'])
        if (result.authResults[0] !== 0) { this.message = $r('app.string.mic_denied'); return }
      }
      if (this.closed) { return }
      this.directory = await this.store.call<string>('start', { folder: folder, mic: this.mic, system: this.system })
      this.book = new Notebook(this.store, this.directory)
      if (this.live) { this.retry() }
      // Ask for system capture first, so no mic samples are collected while
      // the permission dialog is on the screen.
      for (const system of [true, false]) {
        if (this.closed) { await this.release(); return }
        if (system ? !this.system : !this.mic) { continue }
        const track = new Track(this.directory, system, (buffer, seconds) => {
          this.samples(buffer, seconds, system)
        }, () => this.interrupt())
        this.tracks.push(track)
        await track.start()
      }
      if (this.closed) { await this.release(); return }
      this.active = true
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
    } finally { this.busy = false }
  }
  private async release(): Promise<void> {
    this.speech?.close()
    this.speech = undefined
    for (const track of this.tracks) {
      try { await track.close() } catch (_) { this.message = $r('app.string.interrupted') }
    }
    this.tracks = []
  }
  private interrupt(): void {
    if (!this.closed && this.active && !this.busy) {
      this.notify($r('app.string.interrupted'))
      this.finish()
    }
  }
  async pause(): Promise<void> {
    if (this.busy || !this.active) { return }
    this.busy = true
    try {
      for (const track of this.tracks) {
        if (this.paused) { await track.resume() } else { await track.pause() }
      }
      if (!this.paused && this.live) { this.send(this.mixer.flush()) }
      this.paused = !this.paused
    } catch (_) { this.busy = false; this.interrupt(); return }
    this.busy = false
  }
  async finish(): Promise<void> {
    if (this.busy || !this.active) { return }
    this.busy = true
    this.saving = true
    this.message = ''
    this.active = false
    try {
      this.paused = true
      if (this.live) { this.send(this.mixer.flush()) }
      const speech = this.speech
      this.speech = undefined
      await this.release()
      if (speech && !(await speech.flush())) { this.book.interrupted = true }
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
      if (LocalSpeech.supported()) {
        MenuItem({ content: $r('app.string.preview') }).selected(this.session.live)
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
          Text(clock(this.session.elapsed)).fontFamily('Geist').fontSize(14)
            .fontColor(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
        }
      }.width('100%').height(40).borderRadius(8).padding(0).onClick(this.show)
        .backgroundColor(this.session.paused ? $r('app.color.hover') : $r('app.color.tint'))
    } else {
      Row() {
        Button({ type: ButtonType.Normal }) {
          Row({ space: 8 }) {
            Image($r('app.media.ic_microphone_inverse')).width(18).height(18)
            Text($r('app.string.record')).fontSize(14).fontWeight(FontWeight.Medium).fontColor($r('app.color.page'))
          }
        }.height(40).layoutWeight(1).padding({ left: 40 }).backgroundColor(Color.Transparent).onClick(this.start)
        Button({ type: ButtonType.Normal }) {
          Image($r('app.media.ic_chevrondown_inverse')).width(18).height(18)
        }.height(40).width(40).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.sources'))
          .bindMenu(this.sources)
      }.width('100%').height(40).backgroundColor($r('app.color.accent')).borderRadius(8).clip(true).enabled(!this.session.busy)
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
      Text(clock(this.session.elapsed)).fontFamily('Geist').fontSize(16).fontColor($r('app.color.dim'))
      Blank()
      Button(this.session.paused ? $r('app.string.resume') : $r('app.string.pause'), { type: ButtonType.Normal })
        .height(36).borderRadius(8).fontSize(14).fontColor($r('app.color.ink')).backgroundColor($r('app.color.page'))
        .onClick(() => this.session.pause())
      Button($r('app.string.finish'), { type: ButtonType.Normal }).height(36).borderRadius(8).fontSize(14)
        .fontColor($r('app.color.page')).backgroundColor($r('app.color.accent')).onClick(() => this.session.finish())
    }.width('100%').enabled(!this.session.busy)
  }
}

@Component
export struct LiveCard {
  @ObjectLink session: RecordingSession
  full: boolean = false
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
      if (this.session.live && !this.full) {
        Text($r('app.string.show_live')).fontSize(14).fontColor($r('app.color.accent')).onClick(this.show)
      }
    }.width('100%').padding(16).alignItems(HorizontalAlign.Start).backgroundColor($r('app.color.fill')).borderRadius(16)
  }
}

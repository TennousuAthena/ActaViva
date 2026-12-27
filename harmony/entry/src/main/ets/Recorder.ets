import { abilityAccessCtrl, common } from '@kit.AbilityKit'
import { Track } from './Audio'
import { Store, clock } from './Store'
import { LocalSpeech } from './Speech'
import { action, caption, heading } from './Controls'

@Component
export struct Recorder {
  store: Store = new Store()
  folder: string = ''
  lock: (active: boolean) => void = () => {}
  done: (id: string) => void = () => {}
  private directory: string = ''
  private tracks: Track[] = []
  private speech?: LocalSpeech
  private playbackSupported: boolean = canIUse('SystemCapability.Multimedia.Audio.PlaybackCapture')
  @State mic: boolean = true
  @State system: boolean = false
  @State live: boolean = LocalSpeech.supported()
  @State active: boolean = false
  @State paused: boolean = false
  @State busy: boolean = false
  @State message: ResourceStr = ''
  @State preview: string = ''
  @State elapsed: number = 0
  @State levels: number[] = Array.from<number>({ length: 36 }).fill(4)

  aboutToDisappear(): void {
    this.speech?.close()
    for (const track of this.tracks) { track.close().catch(() => {}) }
  }
  private samples(data: ArrayBuffer, time: number): void {
    if (time >= this.elapsed + 0.08) {
      this.elapsed = time
      const v = new Int16Array(data)
      let peak = 0
      for (let i = 0; i < v.length; i += 4) { peak = Math.max(peak, Math.abs(v[i])) }
      this.levels = this.levels.slice(1).concat([4 + Math.min(60, Math.sqrt(peak) * 0.5)])
    }
    try { this.speech?.append(data) } catch (_) { this.noPreview() }
  }
  private noPreview(): void {
    this.speech?.close()
    this.speech = undefined
    this.message = $r('app.string.preview_failed')
  }
  private async start(): Promise<void> {
    if (this.busy || this.active || (!this.mic && !this.system)) { return }
    this.busy = true
    this.lock(true)
    this.message = ''
    this.preview = ''
    this.elapsed = 0
    try {
      if (this.mic) {
        const result = await abilityAccessCtrl.createAtManager().requestPermissionsFromUser(this.getUIContext().getHostContext() as common.UIAbilityContext, ['ohos.permission.MICROPHONE'])
        if (result.authResults[0] !== 0) { this.message = $r('app.string.mic_denied'); return }
      }
      this.directory = await this.store.call<string>('start', { folder: this.folder, mic: this.mic, system: this.system })
      // Ask for system capture first, so no mic samples are collected while
      // the permission dialog is on the screen.
      for (const system of [true, false]) {
        if (system ? !this.system : !this.mic) { continue }
        const track = new Track(this.directory, system, (buffer, seconds) => {
          if (!system || !this.mic) { this.samples(buffer, seconds) }
        }, () => this.interrupt())
        this.tracks.push(track)
        await track.start()
      }
      this.active = true
      this.paused = false
      if (this.live) {
        const speech = new LocalSpeech((text: string) => { this.preview = text })
        this.speech = speech
        speech.start().catch(() => { if (speech === this.speech) { this.noPreview() } })
      }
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
    } finally { this.busy = false; this.lock(this.active) }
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
    if (this.active && !this.busy) {
      this.getUIContext().getPromptAction().showToast({ message: $r('app.string.interrupted') })
      this.finish()
    }
  }
  private async pause(): Promise<void> {
    if (this.busy || !this.active) { return }
    this.busy = true
    try {
      for (const track of this.tracks) {
        if (this.paused) { await track.resume() } else { await track.pause() }
      }
      this.paused = !this.paused
    } catch (_) { this.busy = false; this.interrupt() }
    finally { this.busy = false }
  }
  private async finish(): Promise<void> {
    if (this.busy || !this.active) { return }
    this.busy = true
    this.active = false
    this.preview = ''
    try {
      await this.release()
      const id = await this.store.call<string>('finish', { value: this.directory })
      this.done(id)
    } catch (e) { this.message = (e as Error).message || $r('app.string.record_failed'); this.done('') }
    finally { this.directory = ''; this.elapsed = 0; this.busy = false; this.lock(false) }
  }
  @Builder
  option(label: Resource, selected: () => boolean, change: (v: boolean) => void) {
    Row() {
      Text(label).fontSize(16).fontColor($r('app.color.ink'))
      Blank()
      Toggle({ type: ToggleType.Switch, isOn: selected() }).selectedColor($r('app.color.accent')).onChange(change)
    }.height(44).width('100%')
  }
  build() {
    Scroll() {
      Column({ space: 24 }) {
        if (this.active) {
          if (this.paused) { heading($r('app.string.paused')) } else { heading($r('app.string.recording')) }
          Text(clock(this.elapsed)).fontSize(40).fontFamily('Geist').fontColor($r('app.color.ink')).fontWeight(FontWeight.Medium)
          Row({ space: 4 }) {
            ForEach(this.levels, (height: number) => {
              Column().width(4).height(height).borderRadius(4).backgroundColor(this.paused ? $r('app.color.dim') : $r('app.color.accent'))
            }, (v: number, i: number) => i.toString() + '-' + v.toString())
          }.height(68)
          Row({ space: 12 }) {
            if (this.paused) { action($r('app.string.resume'), () => this.pause(), false, () => !this.busy) }
            else { action($r('app.string.pause'), () => this.pause(), false, () => !this.busy) }
            action($r('app.string.finish'), () => this.finish(), true, () => !this.busy)
          }
          Text(this.preview).fontSize(16).lineHeight(26).maxLines(4).fontColor($r('app.color.ink'))
        } else {
          Image($r('app.media.ic_microphone')).width(36).height(36)
          Column({ space: 8 }) {
            this.option($r('app.string.mic'), () => this.mic, (v: boolean) => { this.mic = v })
            if (this.playbackSupported) { this.option($r('app.string.system_audio'), () => this.system, (v: boolean) => { this.system = v }) }
            if (LocalSpeech.supported()) {
              this.option($r('app.string.preview'), () => this.live, (v: boolean) => { this.live = v })
              if (this.live) { caption($r('app.string.preview_hint')) }
            }
          }.width('100%').enabled(!this.busy).alignItems(HorizontalAlign.Start)
          action($r('app.string.start'), () => this.start(), true, () => !this.busy && (this.mic || this.system))
        }
        if (this.message) { Text(this.message).fontSize(14).fontColor($r('app.color.dim')) }
      }.width('100%').constraintSize({ maxWidth: 376 }).padding({ top: 20, bottom: 20 })
    }.width('100%').height('100%')
  }
}

import { common } from '@kit.AbilityKit'
import { fileIo as fs, picker } from '@kit.CoreFileKit'
import { Store } from './Store'
import { preferred, readTheme } from './Theme'
import { action, caption, signal } from './Controls'

@Component
export struct LibraryExport {
  store: Store = new Store()
  @Prop recording: boolean = false
  @Prop pending: boolean = false
  lock: (value: boolean) => void = () => {}
  @State running: boolean = false
  @State stopping: boolean = false
  @State percent: number = 0
  @State message: ResourceStr = ''
  @State tone: string = 'info'
  private marker: string = ''
  private timer: number = -1

  private confirm(): void {
    if (this.recording || this.pending || this.running) { return }
    this.getUIContext().showAlertDialog({ title: $r('app.string.library_export'), message: $r('app.string.library_export_notice'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.library_export'), action: () => this.save() } })
  }
  private cancel(): void {
    if (!this.marker || this.stopping) { return }
    try {
      const flag = fs.openSync(this.marker + '.cancel', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY)
      fs.closeSync(flag)
      this.stopping = true
    } catch (_) { this.message = $r('app.string.failed'); this.tone = 'error' }
  }
  private progress(): void {
    try {
      const value = Number.parseInt(fs.readTextSync(this.marker))
      if (value >= 0 && value <= 99) { this.percent = value }
    } catch (_) {} // The first progress update follows the database snapshot.
  }
  private remove(path: string): void {
    try { fs.unlinkSync(path) } catch (_) {}
  }
  aboutToDisappear(): void { this.cancel(); clearInterval(this.timer) }
  private async save(): Promise<void> {
    if (this.recording || this.pending || this.running) { return }
    const ctx = this.getUIContext().getHostContext() as common.UIAbilityContext
    const id = Date.now().toString()
    this.running = true
    this.lock(true)
    this.percent = 0
    this.message = ''
    this.stopping = false
    this.marker = this.store.home + '/.export-' + id
    try {
      const dialog = new picker.DocumentViewPicker(ctx)
      const chosen = await dialog.save({ newFileNames: ['ActaViva-' + id + '.actaviva'] })
      if (!chosen.length || this.stopping) { return }
      const file = await fs.open(chosen[0], fs.OpenMode.WRITE_ONLY)
      let complete = false
      let started = false
      try {
        if (fs.statSync(file.fd).size !== 0) {
          this.message = $r('app.string.library_export_exists'); this.tone = 'error'; return
        }
        started = true
        this.timer = setInterval(() => this.progress(), 250)
        complete = await this.store.call<boolean>('exportLibrary', { id: id, value: preferred(), index: readTheme(ctx) }, file.fd)
        if (complete) { await fs.fsync(file.fd) }
      } finally {
        if (started && !complete) {
          try { fs.truncateSync(file.fd, 0) } catch (_) {}
        }
        fs.closeSync(file)
        if (started && !complete) { this.remove(chosen[0]) }
      }
      this.message = complete ? $r('app.string.library_export_done') : $r('app.string.library_export_cancelled')
      this.tone = complete ? 'good' : 'info'
    } catch (_) { this.tone = 'error'; this.message = $r('app.string.library_export_failed') }
    finally {
      clearInterval(this.timer)
      this.remove(this.marker); this.remove(this.marker + '.cancel')
      this.marker = ''
      this.running = false
      this.lock(false)
    }
  }
  build() {
    Column({ space: 8 }) {
      if (this.running) {
        Row({ space: 12 }) {
          Progress({ value: this.percent, total: 100, type: ProgressType.Linear }).color($r('app.color.accent')).layoutWeight(1)
          caption(this.percent.toString() + '%')
          action($r('app.string.cancel'), () => this.cancel(), false, () => !this.stopping)
        }.width('100%')
      } else {
        action($r('app.string.library_export'), () => this.confirm(), false, () => !this.recording && !this.pending)
      }
      if (this.recording) { caption($r('app.string.library_export_recording')) }
      else if (this.pending) { caption($r('app.string.library_export_pending')) }
      else if (this.message) { signal(this.message, this.tone) }
    }.alignItems(HorizontalAlign.Start).width('100%')
  }
}

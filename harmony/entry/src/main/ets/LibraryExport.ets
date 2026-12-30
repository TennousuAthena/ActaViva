import { BusinessError } from '@kit.BasicServicesKit'
import { common } from '@kit.AbilityKit'
import { fileIo as fs, picker } from '@kit.CoreFileKit'
import { Store } from './Store'
import { preferred, readTheme } from './Theme'
import { action, caption, signal } from './Controls'

interface Omission {
  kind: string
  reason: string
  file?: string
  recording?: string
  title?: string
  date?: string
}
interface ExportResult { status: string; skipped?: Omission[] }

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
  @State skipped: Omission[] = []
  @State visible: number = 4
  private marker: string = ''
  private timer: number = -1

  private result(report: ExportResult): void {
    this.skipped = report.skipped || []
    this.tone = 'error'
    switch (report.status) {
      case 'cancelled': this.message = $r('app.string.library_export_cancelled'); this.tone = 'info'; return
      case 'space': this.message = $r('app.string.library_export_space'); return
      case 'changed': this.message = $r('app.string.library_export_changed'); return
      case 'database': this.message = $r('app.string.library_export_database'); return
      case 'write': this.message = $r('app.string.library_export_write'); return
      case 'done': {
        if (!this.skipped.length) {
          this.message = $r('app.string.library_export_done'); this.tone = 'good'; return
        }
        const audio = this.skipped.filter((v: Omission) => v.kind === 'audio').length
        this.tone = 'info'
        this.message = audio === this.skipped.length ? $r('app.string.library_export_audio', audio.toString()) :
          $r('app.string.library_export_partial', this.skipped.length.toString())
        return
      }
      default: this.message = $r('app.string.library_export_failed')
    }
  }
  private category(v: Omission): ResourceStr {
    switch (v.kind) {
      case 'audio': return $r('app.string.library_skip_audio')
      case 'history': return $r('app.string.library_skip_history')
      case 'settings': return $r('app.string.settings')
      case 'voice': return $r('app.string.voices')
      case 'avatar': return $r('app.string.library_skip_avatar')
      default: return $r('app.string.library_skip_attachment')
    }
  }
  private reason(v: Omission): ResourceStr {
    switch (v.reason) {
      case 'missing': return $r('app.string.library_skip_missing')
      case 'link': return $r('app.string.library_skip_link')
      case 'unreadable': return $r('app.string.library_skip_unreadable')
      default: return $r('app.string.library_skip_invalid')
    }
  }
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
    this.skipped = []
    this.visible = 4
    this.percent = 0
    this.message = ''
    this.stopping = false
    this.marker = this.store.home + '/.export-' + id
    let writing = true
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
        writing = false
        const report = await this.store.call<ExportResult>('exportLibrary', { id: id, value: preferred(), index: readTheme(ctx) }, file.fd)
        writing = true
        complete = report.status === 'done'
        this.result(report)
      } finally {
        if (started && !complete) {
          try { fs.truncateSync(file.fd, 0) } catch (_) {}
        }
        fs.closeSync(file)
        if (started && !complete) { this.remove(chosen[0]) }
      }
    } catch (e) {
      this.result({ status: (e as BusinessError).code === 13900025 ? 'space' : (writing ? 'write' : 'database') })
    } finally {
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
          caption(() => this.percent.toString() + '%')
          action($r('app.string.cancel'), () => this.cancel(), false, () => !this.stopping)
        }.width('100%')
      } else {
        action($r('app.string.library_export'), () => this.confirm(), false, () => !this.recording && !this.pending)
      }
      if (this.recording) { caption($r('app.string.library_export_recording')) }
      else if (this.pending) { caption($r('app.string.library_export_pending')) }
      else if (this.message) {
        signal(this.message, this.tone)
        ForEach(this.skipped.slice(0, this.visible), (v: Omission) => {
          Row({ space: 12 }) {
            Text(v.title || v.file?.split('/').pop() || $r('app.string.library_export_library'))
              .fontSize(14).fontColor($r('app.color.ink')).layoutWeight(1).maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis })
            if (v.date) { caption(v.date.substring(0, 10)) }
            caption(this.category(v))
            caption(this.reason(v))
          }.width('100%')
        })
        if (this.visible < this.skipped.length) {
          action($r('app.string.library_export_more'), () => { this.visible += 20 })
        }
      }
    }.alignItems(HorizontalAlign.Start).width('100%')
  }
}

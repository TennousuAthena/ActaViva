import { Detail, Models, Store } from './Store'
import { LocalSpeech, transcribeWithFallback } from './Speech'

// App-scoped language pack transfers. Leaving LanguagePacks keeps the active
// download running; only an explicit cancel or app exit stops it.
@Observed
export class PackDownloads {
  private store: Store
  private cancelCurrent?: () => void
  private cancelled: boolean = false
  private closed: boolean = false
  activeFile: string = ''
  deleting: boolean = false
  progress: number = 0
  failure: ResourceStr = ''
  revision: number = 0
  onChanged: (next: Models) => void = () => {}

  constructor(store: Store) { this.store = store }

  download(file: string): Promise<boolean> {
    if (this.closed || this.activeFile) { return Promise.resolve(false) }
    this.failure = ''
    this.activeFile = file
    this.deleting = false
    this.progress = 0
    this.cancelled = false
    this.revision++
    const task = this.store.run<boolean>('tinyDownload', { value: file }, (done: number) => {
      if (!this.closed && this.activeFile === file) {
        this.progress = Math.max(0, Math.min(1, done))
        this.revision++
      }
    })
    this.cancelCurrent = task.cancel
    return task.promise.then(async () => {
      if (this.closed) { return false }
      const next = await this.store.call<Models>('config')
      if (!this.closed) { this.onChanged(next) }
      return true
    }).catch((e: Error) => {
      if (!this.closed && !this.cancelled) {
        this.failure = e.message || $r('app.string.download_failed')
      }
      return false
    }).finally(() => {
      this.cancelCurrent = undefined
      if (!this.closed) {
        this.activeFile = ''
        this.progress = 0
        this.revision++
      }
    })
  }

  cancel(): void {
    if (!this.activeFile || this.deleting) { return }
    this.cancelled = true
    this.failure = ''
    this.cancelCurrent?.()
  }

  remove(file: string): Promise<boolean> {
    if (this.closed || this.activeFile) { return Promise.resolve(false) }
    this.failure = ''
    this.activeFile = file
    this.deleting = true
    this.progress = 0
    this.revision++
    return this.store.call<boolean>('tinyDelete', { value: file }).then(async () => {
      if (this.closed) { return false }
      const next = await this.store.call<Models>('config')
      if (!this.closed) { this.onChanged(next) }
      return true
    }).catch((e: Error) => {
      if (!this.closed) { this.failure = e.message || $r('app.string.failed') }
      return false
    }).finally(() => {
      if (!this.closed) {
        this.activeFile = ''
        this.deleting = false
        this.revision++
      }
    })
  }

  close(): void {
    this.closed = true
    this.cancelled = true
    this.cancelCurrent?.()
    this.cancelCurrent = undefined
    this.activeFile = ''
    this.deleting = false
    this.progress = 0
  }
}

interface TranscriptionJob {
  active: boolean
  progress: number
  text: string
  error: ResourceStr
  cancelled: boolean
  cancel?: () => void
  local?: LocalSpeech
  done: Promise<void>
}

// App-scoped full-file transcriptions keyed by recording ID. Leaving a
// recording keeps work alive; a recording runs at most one pass at a time,
// and deleting the recording stops its transcription before removal.
@Observed
export class Transcriptions {
  private store: Store
  private jobs: Map<string, TranscriptionJob> = new Map()
  private closed: boolean = false
  revision: number = 0
  onNotify: (message: ResourceStr) => void = () => {}
  onFinished: (id: string) => void = () => {}

  constructor(store: Store) { this.store = store }

  isActive(id: string): boolean { return !!this.jobs.get(id)?.active }
  progressOf(id: string): number { return this.jobs.get(id)?.progress ?? -1 }
  textOf(id: string): string { return this.jobs.get(id)?.text || '' }
  errorOf(id: string): ResourceStr { return this.jobs.get(id)?.error || '' }

  clearError(id: string): void {
    const job = this.jobs.get(id)
    if (job && !job.active && job.error) {
      job.error = ''
      this.revision++
    }
  }

  startService(id: string, language: string | undefined, retry: boolean = false): Promise<void> {
    if (this.closed) { return Promise.resolve() }
    const existing = this.jobs.get(id)
    if (existing?.active) { return existing.done }
    const job: TranscriptionJob = {
      active: true,
      progress: 0,
      text: '',
      error: '',
      cancelled: false,
      done: Promise.resolve()
    }
    this.jobs.set(id, job)
    this.revision++
    const run = async (): Promise<void> => {
      try {
        await transcribeWithFallback(this.store, id, async () => {
          if (this.closed || job.cancelled) { return }
          job.progress = -1
          this.revision++
          this.onNotify($r('app.string.using_system'))
          await this.runLocal(id, language, job)
        }, retry, (done: number) => {
          if (!this.closed && !job.cancelled && job.active) {
            const next = Math.max(0, Math.min(100, Math.round(done * 100)))
            if (next !== job.progress) {
              job.progress = next
              this.revision++
            }
          }
        }, (cancel: () => void) => {
          job.cancel = cancel
          if (job.cancelled || this.closed) { cancel() }
        })
      } catch (e) {
        if (!this.closed && !job.cancelled) {
          job.error = (e as Error).message || $r('app.string.failed')
        }
      } finally {
        job.active = false
        job.cancel = undefined
        job.local = undefined
        job.progress = -1
        job.text = ''
        this.revision++
        if (!this.closed && !job.cancelled) { this.onFinished(id) }
      }
    }
    job.done = run()
    return job.done
  }

  startLocal(id: string, language: string | undefined): Promise<void> {
    if (this.closed) { return Promise.resolve() }
    const existing = this.jobs.get(id)
    if (existing?.active) { return existing.done }
    const job: TranscriptionJob = {
      active: true,
      progress: -1,
      text: '',
      error: '',
      cancelled: false,
      done: Promise.resolve()
    }
    this.jobs.set(id, job)
    this.revision++
    const run = async (): Promise<void> => {
      try {
        await this.runLocal(id, language, job)
      } catch (e) {
        if (!this.closed && !job.cancelled) {
          job.error = (e as Error).message || $r('app.string.asr_failed')
        }
      } finally {
        job.active = false
        job.local = undefined
        job.progress = -1
        job.text = ''
        this.revision++
        if (!this.closed && !job.cancelled) { this.onFinished(id) }
      }
    }
    job.done = run()
    return job.done
  }

  private async runLocal(id: string, language: string | undefined, job: TranscriptionJob): Promise<void> {
    if (!LocalSpeech.allows(language)) {
      job.error = $r('app.string.mandarin_unsupported')
      return
    }
    const detail = await this.store.call<Detail>('detail', { id: id })
    if (this.closed || job.cancelled || !detail.audio) { return }
    const local = new LocalSpeech((text: string) => {
      if (!this.closed && !job.cancelled && job.local === local) {
        job.text = text
        this.revision++
      }
    })
    job.local = local
    try {
      const lines = await local.file(detail.audio)
      if (this.closed || job.cancelled || job.local !== local) { return }
      if (lines.length > 0) {
        await this.store.call<boolean>('lines', { id: id, lines: lines })
      } else {
        job.error = $r('app.string.asr_failed')
      }
    } catch (_) {
      if (!this.closed && !job.cancelled && job.local === local) {
        job.error = $r('app.string.asr_failed')
      }
    } finally {
      if (job.local === local) { job.local = undefined }
    }
  }

  cancel(id: string): void {
    const job = this.jobs.get(id)
    if (!job || !job.active) { return }
    job.cancelled = true
    job.error = ''
    job.cancel?.()
    job.local?.close()
    job.local = undefined
    this.revision++
  }

  async stop(id: string): Promise<void> {
    const job = this.jobs.get(id)
    if (!job) { return }
    if (job.active) {
      this.cancel(id)
      await job.done.catch(() => {})
    }
    this.jobs.delete(id)
    this.revision++
  }

  close(): void {
    this.closed = true
    this.jobs.forEach((job: TranscriptionJob) => {
      if (job.active) {
        job.cancelled = true
        job.cancel?.()
        job.local?.close()
        job.local = undefined
      }
    })
    this.jobs.clear()
  }
}

import { Store } from './Store'

interface UpdateChecks { enabled: boolean; answered: boolean }
interface UpdateResult { state: string; text: string; version: string }

// A single session for the sidebar and About. Leaving Settings keeps the check alive.
@Observed
export class Updates {
  private store: Store
  private timer: number = -1
  private request: number = 0
  private closed: boolean = false
  enabled: boolean = false
  answered: boolean = false
  ready: boolean = false
  saving: boolean = false
  busy: boolean = false
  failed: boolean = false
  result: UpdateResult | null = null
  notify: (text: ResourceStr) => void = () => {}
  constructor(store: Store) { this.store = store }
  async start(): Promise<void> {
    this.closed = false
    try {
      const pref = await this.store.call<UpdateChecks>('updateChecks')
      if (this.closed) { return }
      this.ready = true
      this.configure(pref.enabled)
      this.answered = pref.answered
    } catch (_) { this.notify($r('app.string.failed')) }
  }
  private configure(enabled: boolean): void {
    clearInterval(this.timer)
    this.enabled = enabled
    if (enabled) {
      this.check(true)
      this.timer = setInterval(() => { this.check(true) }, 24 * 60 * 60 * 1000)
    } else {
      this.request++
      this.busy = false
      this.failed = false
    }
  }
  async save(enabled: boolean): Promise<void> {
    if (this.saving || !this.ready) { return }
    this.saving = true
    try {
      await this.store.call<boolean>('setUpdateChecks', { enabled: enabled })
      if (!this.closed) { this.answered = true; this.configure(enabled) }
    } catch (_) { this.notify($r('app.string.failed')) }
    finally { this.saving = false }
  }
  async check(automatic: boolean): Promise<void> {
    if (this.closed || this.busy || (automatic && !this.enabled)) { return }
    const id = ++this.request
    this.busy = true
    this.failed = false
    try {
      const value = await this.store.call<UpdateResult>(automatic ? 'autoCheckUpdate' : 'checkUpdate')
      if (id === this.request) { this.result = value }
    } catch (_) {
      if (id === this.request) { this.failed = true }
    } finally { if (id === this.request) { this.busy = false } }
  }
  close(): void {
    this.closed = true
    this.request++
    this.busy = false
    clearInterval(this.timer)
  }
}

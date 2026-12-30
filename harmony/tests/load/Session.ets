import native from 'libactaviva_session.so'

interface Reply<T> { error?: string; data?: T }
interface Question { name: string }
interface Pending { resolve: (raw: string) => void }
export interface Options { home: string; temp: string; locale: string; zone: string; utcOffset: number; offers: string[]; secrets?: Record<string, string> }

// The library in the app's process. The kinds are those of internal/mobile/session.go.
export class Session {
  private last: number = 0
  private calls: Map<number, Pending> = new Map()
  private host: (name: string, args: string) => Promise<Object>
  constructor(host: (name: string, args: string) => Promise<Object>) { this.host = host }
  async open(options: Options): Promise<void> {
    await native.open(JSON.stringify(options), (kind: number, id: number, data: string) => this.hear(kind, id, data))
  }
  close(): Promise<void> { return native.close() }
  private hear(kind: number, id: number, data: string): void {
    if (kind === 1) {
      const pending = this.calls.get(id)
      this.calls.delete(id)
      pending?.resolve(data)
    } else if (kind === 4) {
      this.host((JSON.parse(data) as Question).name, data)
        .then((v: Object) => native.answer(id, JSON.stringify({ 'data': v } as Record<string, Object>)))
        .catch((e: Error) => native.answer(id, JSON.stringify({ 'error': e.message } as Record<string, Object>)))
    }
  }
  start(method: string, args: Object): number {
    this.last++
    native.call(this.last, method, JSON.stringify(args))
    return this.last
  }
  cancel(id: number): void { native.cancel(id) }
  async wait<T>(id: number): Promise<T> {
    const raw = await new Promise<string>(resolve => this.calls.set(id, { resolve: resolve }))
    const reply = JSON.parse(raw) as Reply<T>
    if (reply.error) { throw new Error(reply.error) }
    return reply.data as T
  }
  call<T>(method: string, args: Object): Promise<T> { return this.wait<T>(this.start(method, args)) }
}

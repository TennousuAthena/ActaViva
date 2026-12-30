import { asset } from '@kit.AssetStoreKit'
import { util } from '@kit.ArkTS'
import { BusinessError } from '@kit.BasicServicesKit'
import native from 'libactaviva_session.so'
import { i18n } from '@kit.LocalizationKit'
import { language } from './Theme'
import { Store, Running } from './Store'

interface Options { home: string; temp: string; zone: string; utcOffset: number; locale: string;
  offers: string[]; secrets: Record<string, string> }
interface KeyData { secrets: Record<string, string> }
interface KeyRequest { name: string; args: KeyData }

// Asset Store limits each secret to 1024 bytes. Stage UTF-8 bytes in the
// inactive set, then replace one small manifest under the original alias.
// The Go SecretStore serializes saves. Never switch sets on a partial write.
export class DeviceKeys {
  private name: string
  constructor(name: string) { this.name = name }
  private bytes(s: string): Uint8Array { return new util.TextEncoder().encodeInto(s) }
  private match(name: string): asset.AssetMap {
    const query: asset.AssetMap = new Map()
    query.set(asset.Tag.ALIAS, this.bytes(name))
    return query
  }
  private async read(name: string): Promise<Uint8Array | undefined> {
    const query = this.match(name)
    query.set(asset.Tag.RETURN_TYPE, asset.ReturnType.ALL)
    try {
      const rows = await asset.query(query)
      if (!rows.length) { return undefined }
      const data = rows[0].get(asset.Tag.SECRET) as Uint8Array
      if (!data?.length) { throw new Error() }
      return data
    } catch (e) {
      if ((e as BusinessError).code === asset.ErrorCode.NOT_FOUND) { return undefined }
      throw new Error()
    }
  }
  private async remove(query: asset.AssetMap): Promise<void> {
    try { await asset.remove(query) }
    catch (e) { if ((e as BusinessError).code !== asset.ErrorCode.NOT_FOUND) { throw new Error() } }
  }
  private async clear(group: string): Promise<void> {
    // Remove by alias. API 26 does not accept a critical label alone for
    // remove(). Deleting last-to-first keeps even an interrupted cleanup
    // contiguous, so a later launch can always discover every unused part.
    const prefix = this.name + group
    let end = 0
    while (await this.read(prefix + end)) { end += 1024 }
    while (end > 0) { end -= 1024; await this.remove(this.match(prefix + end)) }
  }
  private async write(name: string, data: Uint8Array): Promise<void> {
    const query = this.match(name)
    query.set(asset.Tag.ACCESSIBILITY, asset.Accessibility.DEVICE_FIRST_UNLOCKED)
    query.set(asset.Tag.SYNC_TYPE, asset.SyncType.NEVER)
    query.set(asset.Tag.CONFLICT_RESOLUTION, asset.ConflictResolution.OVERWRITE)
    query.set(asset.Tag.SECRET, data)
    await asset.add(query)
  }
  private async head(): Promise<string> {
    const data = await this.read(this.name)
    if (!data) { return '' }
    const header = util.TextDecoder.create('utf-8').decodeToString(data)
    if (!header.startsWith('{') && !/^[ab]:[1-9][0-9]*$/.test(header)) { throw new Error() }
    return header
  }
  async load(): Promise<Record<string, string>> {
    const header = await this.head()
    if (!header) {
      await this.clear('a'); await this.clear('b')
      return {}
    }
    if (header.startsWith('{')) {
      const previous = JSON.parse(header) as Record<string, string>
      await this.save(previous)
      return previous
    }
    const group = header[0]
    const data = new Uint8Array(Number(header.substring(2)))
    for (let i = 0; i < data.length; i += 1024) {
      const part = await this.read(this.name + group + i)
      if (!part || part.length !== Math.min(1024, data.length - i)) { throw new Error() }
      data.set(part, i)
    }
    const result = JSON.parse(util.TextDecoder.create('utf-8').decodeToString(data)) as Record<string, string>
    // Recover from a process exit between the switch and old-set cleanup.
    await this.clear(group === 'a' ? 'b' : 'a')
    return result
  }
  async save(keys: Record<string, string>): Promise<void> {
    if (!Object.keys(keys).length) {
      await this.remove(this.match(this.name))
      await this.clear('a'); await this.clear('b')
      return
    }
    const group = (await this.head()).startsWith('a:') ? 'b' : 'a'
    await this.clear(group)
    const data = this.bytes(JSON.stringify(keys))
    try {
      for (let i = 0; i < data.length; i += 1024) {
        await this.write(this.name + group + i, data.slice(i, i + 1024))
      }
    } catch (_) { await this.clear(group); throw new Error() }
    await this.write(this.name, this.bytes(group + ':' + data.length))
    // A cleanup error after commit must not roll back the core's view.
    try { await this.clear(group === 'a' ? 'b' : 'a') } catch (_) {}
  }
}

interface Call { finish: (data: string) => void; fail: (error: Error) => void; progress?: (done: number) => void }

// Serialize window teardown and creation even if a window is closed before
// the initial open has finished. Regular library calls remain concurrent.
let transition: Promise<void> = Promise.resolve()
function change(fn: () => Promise<void>): Promise<void> {
  const current = transition.then(fn)
  transition = current.catch(() => {})
  return current
}

export class MobileSession {
  private keys: DeviceKeys
  constructor(keys: DeviceKeys = new DeviceKeys('ActaViva.services')) { this.keys = keys }
  private async host(id: number, data: string): Promise<void> {
    try {
      const request = JSON.parse(data) as KeyRequest
      if (request.name !== 'secrets.save') { throw new Error() }
      await this.keys.save(request.args.secrets)
    } catch (_) { native.answer(id, '{"error":"save"}'); return }
    native.answer(id, '{"data":true}')
  }
  private calls: Map<number, Call> = new Map()
  private next: number = 0
  private ready: boolean = false
  changed: () => void = () => {}
  store: Store = new Store(
    (method: string, body: string, fd?: number) => this.invoke(method, body, fd),
    (method: string, body: string, onProgress?: (done: number) => void) => this.run(method, body, onProgress)
  )
  private receive(kind: number, id: number, data: string): void {
    if (kind === 4) { this.host(id, data); return }
    if (kind === 3) { this.changed(); return }
    if (kind === 2) {
      const call = this.calls.get(id)
      if (call?.progress) {
        const value = Number(data)
        if (!Number.isNaN(value)) { call.progress(value) }
      }
      return
    }
    if (kind !== 1) { return }
    const call = this.calls.get(id)
    this.calls.delete(id)
    call?.finish(data)
  }
  async open(home: string, temp: string, extraOffers: string[] = []): Promise<void> {
    this.store.home = home
    await change(async () => {
      const offers = ['secrets'].concat(extraOffers)
      const options: Options = { home: home, temp: temp, locale: language(), offers: offers, secrets: await this.keys.load(),
        zone: i18n.getTimeZone().getID(), utcOffset: -new Date().getTimezoneOffset() }
      await native.open(JSON.stringify(options), (kind: number, id: number, data: string) => this.receive(kind, id, data))
      this.ready = true
    })
  }
  private invoke(method: string, body: string, fd?: number): Promise<string> {
    return new Promise<string>((finish, fail) => {
      if (!this.ready || fd !== undefined) { fail(new Error()); return }
      const id = ++this.next
      this.calls.set(id, { finish, fail })
      try { native.call(id, method, body) }
      catch (error) { this.calls.delete(id); fail(error as Error) }
    })
  }
  private run(method: string, body: string, onProgress?: (done: number) => void): Running<string> {
    let callId = 0
    const promise = new Promise<string>((finish, fail) => {
      if (!this.ready) { fail(new Error()); return }
      callId = ++this.next
      this.calls.set(callId, { finish, fail, progress: onProgress })
      try { native.call(callId, method, body) }
      catch (error) { this.calls.delete(callId); fail(error as Error) }
    })
    return {
      promise: promise,
      cancel: () => { if (callId && this.ready) { native.cancel(callId) } }
    }
  }
  async close(): Promise<void> {
    this.changed = () => {}
    await change(async () => {
      if (!this.ready) { return }
      this.ready = false
      this.calls.forEach((c: Call, id: number) => { native.cancel(id); c.fail(new Error()) })
      this.calls.clear()
      await native.close()
    })
  }
}

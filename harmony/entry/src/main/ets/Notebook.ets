import { Analysis, Branch, Line, LiveLine, Store, Voice } from './Store'

// Align by sample position, as in the saved WAV. Do not count two simultaneous
// inputs twice. A silent or stalled capture may hold the other up by 200 ms.
export class Mixer {
  private cursor: number = 0
  private frames: Map<number, Int32Array> = new Map()
  private ends: number[] = [0, 0]
  feed(data: ArrayBuffer, time: number, system: boolean, both: boolean): ArrayBuffer {
    const end = Math.round(time * 16000)
    const pcm = new Int16Array(data)
    const start = end - pcm.length
    this.ends[system ? 1 : 0] = end
    for (let i = Math.max(start, this.cursor); i < end;) {
      const key = Math.floor(i / 320)
      let frame = this.frames.get(key)
      if (!frame) { frame = new Int32Array(320); this.frames.set(key, frame) }
      const limit = Math.min((key + 1) * 320, end)
      while (i < limit) { frame[i % 320] += pcm[i - start]; i++ }
    }
    const high = Math.max(this.ends[0], this.ends[1])
    return this.take(both ? Math.max(Math.min(this.ends[0], this.ends[1]), high - 3200) : high)
  }
  flush(): ArrayBuffer { return this.take(Math.max(this.ends[0], this.ends[1])) }
  private take(end: number): ArrayBuffer {
    const out = new Int16Array(Math.max(0, Math.floor(end / 320) * 320 - this.cursor))
    for (let i = 0; i < out.length; i += 320) {
      const key = this.cursor / 320
      const frame = this.frames.get(key)
      if (frame) {
        for (let j = 0; j < 320; j++) { out[i + j] = Math.max(-32768, Math.min(32767, frame[j])) }
        this.frames.delete(key)
      }
      this.cursor += 320
    }
    return out.buffer
  }
}

// Owned by the recording, not a page. Old callbacks can only touch the book
// they were created for. Model requests never block capture or saving.
@Observed
export class Notebook {
  turns: LiveLine[] = []
  topics: Branch[] = []
  draft: string = ''
  ai: string = ''
  failed: boolean = false
  updating: boolean = false
  revision: number = 0
  interrupted: boolean = false
  private offline: Branch[] = []
  private refined: Branch[] = []
  private voices: Voice[] = []
  private queue: Promise<void> = Promise.resolve()
  private version: number = 0
  private closed: boolean = false
  private summarized: number = 0
  private timer: number = -1
  private next: number = 0
  private store: Store
  private dir: string
  constructor(store: Store, dir: string) { this.store = store; this.dir = dir }
  append(line: Line, offset: number): void {
    if (this.closed) { return }
    const index = this.turns.length
    const row: LiveLine = { index: index, start: offset + line.start, end: offset + line.end, text: line.text, speaker: -1, name: '' }
    this.turns = this.turns.concat([row])
    this.draft = ''
    this.revision++
    this.queue = this.queue.then(() => this.analyze(index))
    this.schedule()
  }
  private async analyze(index: number): Promise<void> {
    if (this.closed) { return }
    try {
      const result = await this.store.call<Analysis>('liveTurn', { value: this.dir, voices: this.voices, turns: this.turns.slice(0, index + 1) })
      if (this.closed) { return }
      this.voices = result.voices || []
      this.turns[index].speaker = result.speaker
      if (result.name) {
        this.turns.forEach((line: LiveLine) => { if (line.speaker === result.speaker) { line.name = result.name } })
      }
      this.turns = this.turns.slice()
      this.offline = result.topics
      this.combine()
    } catch (_) {
      this.offline = this.offline.concat([{ title: this.turns[index].text.slice(0, 14), points: [this.turns[index]] }])
      this.combine()
    }
  }
  private combine(): void {
    if (!this.summarized) { this.topics = this.offline; return }
    const after: Branch[] = []
    this.offline.forEach((item: Branch) => {
      const last = item.points.filter(p => p.index >= this.summarized)
      if (last.length) { after.push({ title: item.title, points: last }) }
    })
    this.topics = this.refined.concat(after)
  }
  title: string = ''
  private naming: Promise<void> = Promise.resolve()
  rename(value: string): Promise<void> {
    const name = value.trim()
    this.naming = this.naming.catch(() => {}).then(async () => {
      await this.store.call<boolean>('nameLive', { value: this.dir, was: name })
      this.title = name
    })
    return this.naming
  }
  select(model: string): void {
    clearTimeout(this.timer)
    this.version++
    this.timer = -1
    this.summarized = this.next = 0
    this.refined = []
    this.ai = model
    this.updating = this.failed = false
    this.combine()
    this.schedule()
  }
  private schedule(): void {
    if (this.closed || !this.ai || this.updating || this.timer >= 0 || this.turns.length === this.summarized) { return }
    const version = this.version
    this.timer = setTimeout(() => { this.timer = -1; this.refine(version) }, Math.max(0, this.next - Date.now()))
  }
  private async refine(version: number): Promise<void> {
    if (this.closed || version !== this.version) { return }
    this.updating = true
    await this.store.waitForNotes(this.ai)
    if (this.closed || version !== this.version) { return }
    const count = this.turns.length
    try {
      const result = await this.store.call<Branch[]>('liveMap', { turns: this.turns.slice(-28), model: this.ai, topics: this.topics })
      if (version !== this.version) { return }
      this.summarized = count
      this.refined = result
      this.updating = false
      this.combine()
      this.next = Date.now() + 15000
      this.schedule()
    } catch (_) {
      if (version === this.version) {
        // Keep the last verified map. Later speech uses local extraction.
        this.ai = ''; this.updating = false; this.failed = true; this.combine()
      }
    }
  }
  close(): void { this.closed = true; this.version++; clearTimeout(this.timer) }
  async finish(): Promise<string> {
    clearTimeout(this.timer)
    this.version++
    await this.queue
    await this.naming.catch(() => {})
    this.close()
    return this.store.call<string>('finish', { value: this.dir, turns: this.turns, topics: this.topics, enabled: !this.interrupted })
  }
}

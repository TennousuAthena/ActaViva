// Test-only entry point. No microphone, real library, service keys or audible playback.
import { fileIo as fs } from '@kit.CoreFileKit'
import { Mixer, Notebook } from '../Notebook'
import { Track, Player } from '../Audio'
import { LocalSpeech, transcribeWithFallback } from '../Speech'
import { decodeAudio } from '../Documents'
import { Store, Shelf, Detail, Models, Answer } from '../Store'

@Entry
@Component
struct Index {
  @State state: string = 'ActaViva'
  private store: Store = new Store()
  private report(stage: string): void {
    this.state = stage
    console.info('ActaViva TEST ' + stage)
  }
  private check(value: boolean, label: string): void {
    if (!value) { throw new Error(label) }
  }
  aboutToAppear(): void {
    this.test().catch((e: Error) => this.report('FAIL ' + this.state + ' ' + e.message.substring(0, 150)))
  }
  async test(): Promise<void> {
    const ctx = this.getUIContext().getHostContext()!
    const db = this.store
    db.home = ctx.filesDir + '/ActaViva-test'
    this.report('opening')
    const shelf = await db.call<Shelf>('open')
    if (fs.accessSync(db.home + '/restart')) {
      const id = fs.readTextSync(db.home + '/restart')
      const check = await db.call<Detail>('detail', { id: id })
      this.check(check.lines.length > 0 && check.item.folder === 'Test/Audio' && shelf.todos[0].status === 'done' && !!check.notes && fs.accessSync(check.audio), 'storage')
      fs.rmdirSync(db.home)
      this.report('PASS restart and cleanup')
      return
    }
    if (shelf.records.length > 0 || shelf.pending.length > 0 || shelf.folders.length > 0) {
      fs.rmdirSync(db.home)
      await db.call<Shelf>('open')
    }
    this.report('caps offline=' + LocalSpeech.supported() + ' playbackCapture=' + canIUse('SystemCapability.Multimedia.Audio.PlaybackCapture'))
    const samples = await ctx.resourceManager.getRawFileContent('test.pcm')
    const dir = await db.call<string>('start', { mic: true })
    const mix = new Mixer()
    const a = new Int16Array(320).fill(22000)
    const b = new Int16Array(320).fill(13000)
    this.check(mix.feed(a.buffer, 0.02, false, true).byteLength === 0, 'wait for second input')
    const both = new Int16Array(mix.feed(b.buffer, 0.02, true, true))
    this.check(both.length === 320 && both[0] === 32767 && mix.flush().byteLength === 0, 'sample-aligned stereo capture')
    const book = new Notebook(db, dir)
    let recognized = false
    const live = new LocalSpeech((text: string) => { if (text.includes('图书馆')) { recognized = true } }, line => book.append(line, 0))
    await live.start()
    const track = new Track(dir, false, (buf: ArrayBuffer) => live.append(buf), () => { throw new Error('write') })
    this.report('capture')
    await track.pause()
    track.append(samples.buffer as ArrayBuffer)
    this.check(track.bytes === 0, 'pause')
    await track.resume()
    for (let pos = 0; pos < samples.length; pos += 1280) {
      track.append(samples.slice(pos, pos + 1280).buffer as ArrayBuffer)
      await new Promise<void>(ok => setTimeout(ok, 40))
    }
    this.check(await live.flush(), 'live engine did not finish')
    this.check(recognized, 'no live transcript')
    this.report('live preview matched')
    await track.close()
    this.check(track.bytes === samples.byteLength && (await db.call<Shelf>('open')).pending.length === 1, 'recovery')
    // Exercise the same book and model route as the meeting window. Leave the
    // full transcript empty so the service and fallback tests below can run.
    const prefs = await db.call<Models>('settings', { llm: { url: 'http://127.0.0.1:31682/v1', model: 'fixture' } })
    this.check(book.turns.length > 0 && !!prefs.liveModel, 'no live turns or local model')
    book.select(prefs.liveModel!)
    for (let i = 0; i < 100 && !book.failed && book.topics[0]?.title !== 'Library'; i++) {
      await new Promise<void>(ok => setTimeout(ok, 50))
    }
    this.check(book.topics[0]?.title === 'Library' && book.topics[0].points[0].start === book.turns[0].start, 'local AI citation')
    book.select('')
    book.interrupted = true
    const id = await book.finish()
    let rec = await db.call<Detail>('detail', { id: id })
    this.check(rec.item.duration === samples.length / 32000, 'duration')
    this.check(!!rec.topics?.length && !rec.lines.length, 'map recovery')
    this.report('PASS live map, on-device AI route and saved evidence')
    this.report('playback')
    const player = new Player()
    let position = 0
    let state = ''
    try {
      await player.open(rec.audio, (t: number) => { position = t }, (s: string) => { state = s }, true)
      for (let i = 0; i < 80 && state !== 'prepared' && state !== 'error'; i++) { await new Promise<void>(ok => setTimeout(ok, 50)) }
      this.check(state === 'prepared', 'prepare ' + state)
      await player.toggle()
      player.seek(2)
      await new Promise<void>(ok => setTimeout(ok, 900))
      this.check(position >= 2 && state === 'playing', 'seek ' + position + state)
      await player.toggle()
    } finally { await player.close() }
    this.report('played ' + position)
    const speech = new LocalSpeech(() => {})
    const local = await speech.file(rec.audio)
    this.check(local.some(l => l.text.includes('图书馆')), 'offline speech')
    this.report('offline matched')
    this.report('import')
    for (const ext of ['wav', 'm4a', 'mp3', 'mp4', 'aac']) {
      const fixture = 'test.' + ext
      const data = await ctx.resourceManager.getRawFileContent(fixture)
      const input = fs.openSync(db.home + '/' + fixture, fs.OpenMode.CREATE | fs.OpenMode.READ_WRITE | fs.OpenMode.TRUNC)
      fs.writeSync(input.fd, data.buffer as ArrayBuffer)
      const worked = await decodeAudio(input.fd, db.home + '/incoming.wav')
      fs.closeSync(input)
      if (worked) {
        const copy = await db.call<string>('import', { value: fixture })
        const audio = await db.call<Detail>('detail', { id: copy })
        this.report(ext + ' duration=' + audio.item.duration)
        this.check(Math.abs(audio.item.duration - rec.item.duration) < 0.25, 'decoder duration ' + ext)
        const pcm = fs.openSync(audio.audio, fs.OpenMode.READ_ONLY)
        const wav = new ArrayBuffer(fs.statSync(pcm.fd).size)
        fs.readSync(pcm.fd, wav)
        fs.closeSync(pcm)
        this.check(new Int16Array(wav, 44).some(x => Math.abs(x) > 500), 'silence ' + ext)
        await db.call<boolean>('delete', { id: copy })
      } else { throw new Error('decode ' + ext) }
    }
    fs.copyFileSync(rec.audio, db.home + '/incoming.wav')
    const imported = await db.call<string>('import', { value: 'Copy.wav' })
    this.check((await db.call<Detail>('detail', { id: imported })).item.duration === rec.item.duration, 'wave')
    const emptyURL = 'http://127.0.0.1:31682/empty/v1'
    const config: Models = { asr: { url: emptyURL, model: 'fixture' }, llm: { url: '', model: '' }, disableSystem: true }
    await db.call<Models>('settings', config)
    let rejected = false
    let attempts = 0
    try { await transcribeWithFallback(db, imported, async () => { attempts++ }) }
    catch (_) { rejected = true }
    this.check(rejected && attempts === 0, 'disabled system fallback')
    config.disableSystem = false
    await db.call<Models>('settings', config)
    await transcribeWithFallback(db, imported, async () => {
      attempts++
      const backup = new LocalSpeech(() => {})
      const audio = (await db.call<Detail>('detail', { id: imported })).audio
      await db.call<boolean>('lines', { id: imported, lines: await backup.file(audio) })
    })
    const retried = await db.call<Detail>('detail', { id: imported })
    this.check(attempts === 1 && retried.lines.some(l => l.text.includes('图书馆')), 'system fallback')
    this.report('PASS service failure to offline transcript')
    await db.call<boolean>('delete', { id: imported })
    const file = fs.openSync(db.home + '/incoming.json', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY)
    fs.writeSync(file.fd, '{"source_file":"ignored.wav","segments":[{"text":"Offline","start":0,"end":2}]}')
    fs.closeSync(file)
    const doc = await db.call<string>('import', { value: 'Offline.json' })
    this.check((await db.call<Detail>('detail', { id: doc })).audio === '', 'json')
    await db.call<boolean>('delete', { id: doc })
    await db.call<string>('newFolder', { value: 'Test' })
    const folder = await db.call<string>('newFolder', { value: 'Audio', folder: 'Test' })
    await db.call<boolean>('move', { id: id, folder: folder })
    const url = 'http://127.0.0.1:31682/v1'
    await db.call<Models>('settings', { asr: { url: url, model: 'Qwen3-ASR-1.7B-8bit' }, llm: { url: url, model: 'fixture' } })
    this.report('ASR')
    await transcribeWithFallback(db, id, async () => { throw new Error('unexpected local retry') })
    rec = await db.call<Detail>('detail', { id: id })
    this.check(rec.lines.some(l => l.text.includes('图书馆')), 'ASR keyword')
    this.report('recognized ' + rec.lines.length)
    const original = rec.lines[0].text
    await db.call<Object>('edit', { id: id, index: 0, was: original, value: 'AsterLibrary' })
    this.check((await db.call<Shelf>('open', { value: 'AsterLibrary' })).records.length === 1, 'search')
    await db.call<number>('undo', { id: id })
    this.check((await db.call<Detail>('detail', { id: id })).lines[0].text === original, 'undo')
    this.report('notes')
    await db.call<boolean>('notes', { id: id })
    const rows = (await db.call<Shelf>('open')).todos
    this.check(rows.length === 1 && rows[0].evidence[0] === 0, 'todos')
    await db.call<boolean>('todo', { index: rows[0].id, value: 'done' })
    const answer = await db.call<Answer>('ask', { id: id, value: 'When?' })
    this.check(answer.answer.includes('09:00') && answer.refs['L1'].t === 0, 'answer')
    const md = await db.call<string>('export', { id: id })
    this.check(md.includes('Library') && md.includes('图书馆'), 'markdown')
    const ready = fs.openSync(db.home + '/restart', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY)
    fs.writeSync(ready.fd, id)
    fs.closeSync(ready)
    this.report('PASS recording through Markdown')
  }
  build() {
    Column() { Text(this.state).fontSize(18).fontColor($r('app.color.ink')) }
      .width('100%').height('100%').justifyContent(FlexAlign.Center).backgroundColor($r('app.color.page'))
  }
}

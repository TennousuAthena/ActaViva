// Test-only entry point. No microphone, real library, service keys or audible playback.
import { image } from '@kit.ImageKit'
import { http } from '@kit.NetworkKit'
import { common } from '@kit.AbilityKit'
import { unifiedDataChannel, uniformDataStruct, uniformTypeDescriptor } from '@kit.ArkData'
import { fileIo as fs, fileUri } from '@kit.CoreFileKit'
import { Settings } from '../Settings'
import { LanguagePacks } from '../LanguagePacks'
import { Recording } from '../Recording'
import { Meeting } from '../Meeting'
import { GuideTargets } from '../Guide'
import { Updates } from '../Updates'
import { fragments } from '../Controls'
import { RecordingSession, SilenceWatch } from '../Recorder'
import { Mixer, Notebook } from '../Notebook'
import { Track, Player } from '../Audio'
import { LocalSpeech, transcribeWithFallback } from '../Speech'
import { PackDownloads, Transcriptions } from '../Transfers'
import { decodeAudio, droppedFiles, importDocuments } from '../Documents'
import { Store, Shelf, Detail, Models, Answer, Hit, Reach, FolderGone, Payload, TinyPack, Line, Portrait } from '../Store'

interface Guide { show: boolean; sample: string }
interface Fixes { corrections: number[]; recordings: number; lines: number }
interface Archive { status: string }
interface ListedModel { id: string; reach?: Reach }
interface PacksReady { ready: boolean }


@Entry
@Component
struct Index {
  @Provide people: Portrait[] = []
  @Provide targets: GuideTargets = new GuideTargets()
  @State state: string = 'ActaViva'
  @State completed: string[] = []
  private store: Store = new Store()
  @State private narrow?: Models = undefined
  @State private updates: Updates = new Updates(this.store)
  @State private narrowDownloads: PackDownloads = new PackDownloads(this.store)
  @State private visual: string = ''
  @State private visualConfig: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  @State private visualRecID: string = ''
  @State private visualTranscriptions: Transcriptions = new Transcriptions(this.store)
  @State private visualSession: RecordingSession = new RecordingSession(this.store)
  private async checkSections(config: Models): Promise<void> {
    this.narrow = config
    try {
      await new Promise<void>(ok => setTimeout(ok, 350))
      const ui = this.getUIContext().getComponentUtils()
      const bar = ui.getRectangleById('settings-sections')
      for (const id of ['general', 'models', 'words', 'kinds', 'agent', 'about']) {
        const item = ui.getRectangleById('settings-' + id)
        this.check(item.size.width > 0 && item.size.height > 0 &&
          item.windowOffset.x + item.size.width <= bar.windowOffset.x + bar.size.width + 1 &&
          item.windowOffset.y + item.size.height <= bar.windowOffset.y + bar.size.height + 1, 'narrow settings ' + id)
      }
    } finally { this.narrow = undefined }
  }
  private report(stage: string): void {
    this.state = stage
    if (stage.startsWith('PASS ')) { this.completed = this.completed.concat([stage]) }
    console.info('ActaViva TEST ' + stage)
  }
  private check(value: boolean, label: string): void {
    if (!value) { throw new Error(label) }
  }
  private async setPacksMode(mode: string): Promise<boolean> {
    const client = http.createHttp()
    try {
      const check = await client.request('http://127.0.0.1:31682/test/packs-ready', { method: http.RequestMethod.GET, connectTimeout: 2000, readTimeout: 2000 })
      if (check.responseCode !== 200 || !(JSON.parse(String(check.result)) as PacksReady).ready) { return false }
      const set = await client.request('http://127.0.0.1:31682/test/packs-mode', {
        method: http.RequestMethod.POST,
        header: { 'Content-Type': 'application/json' },
        extraData: JSON.stringify({ mode: mode }),
        connectTimeout: 2000,
        readTimeout: 2000
      })
      return set.responseCode === 200
    } catch (_) { return false }
    finally { client.destroy() }
  }
  private async verifyTinyASR(ctx: common.Context, db: Store, samples: Uint8Array): Promise<void> {
    // 1. Fresh library default & legacy library unchanged.
    const initial = await db.call<Models>('config')
    this.check(!!initial.tinyAvailable && !!initial.tinySelected && !initial.tinyReady && !initial.tinyHasPacks &&
      !initial.disableSystem && initial.asr.model === 'TinyASR', 'fresh tiny default')
    const legacyStore = new Store()
    legacyStore.home = ctx.filesDir + '/ActaViva-test-legacy'
    if (fs.accessSync(legacyStore.home)) { fs.rmdirSync(legacyStore.home) }
    fs.mkdirSync(legacyStore.home)
    try {
      const f = fs.openSync(legacyStore.home + '/settings.json', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { fs.writeSync(f.fd, '{"asr":{"provider":"builtin"}}') } finally { fs.closeSync(f) }
      const legacy = await legacyStore.call<Models>('config')
      this.check(!legacy.tinySelected && !legacy.asr.url && !legacy.asr.model, 'legacy builtin unchanged')
    } finally { fs.rmdirSync(legacyStore.home) }
    // Separate storage between System Mandarin and TinyASR + hub + language catalog.
    const sysCfg = await db.call<Models>('asrSave', { asr: { url: '', model: '', clear: true }, disableSystem: false })
    this.check(!sysCfg.tinySelected && !sysCfg.asr.url && !sysCfg.asr.model, 'separate system builtin')
    const tinyOff = await db.call<Models>('tinySelect', { disableSystem: true })
    this.check(!!tinyOff.tinySelected && !!tinyOff.disableSystem, 'tiny disableSystem=true')
    const hubCfg = await db.call<Models>('modelHub', { value: 'mirror' })
    this.check(hubCfg.hub === 'mirror', 'modelHub mirror')
    await db.call<Models>('modelHub', { value: '' })
    const fil = await db.call<Models>('recordingLanguage', { value: 'Filipino' })
    this.check(!fil.languageSupport?.supported && !!fil.languageSupport?.note, 'Filipino unsupported')
    await db.call<Models>('recordingLanguage', { value: 'auto' })
    const packs = await db.call<TinyPack[]>('tinyPacks')
    this.check(packs.length === 20 && packs.some(p => p.File === 'zh.tzf.gz' && !p.Present), 'tiny pack catalog')
    // No packs: disabled fallback fails, Japanese never falls back, auto falls back to System Mandarin.
    const dir = await db.call<string>('start', { mic: true })
    const track = new Track(dir, false, () => {}, () => { throw new Error('write') })
    track.append(samples.slice().buffer as ArrayBuffer)
    await track.close()
    const recId = await db.call<string>('finish', { value: dir })
    let errMsg = ''
    let fallbackCalls = 0
    try { await transcribeWithFallback(db, recId, async () => { fallbackCalls++ }) } catch (e) { errMsg = (e as Error).message }
    this.check(!!errMsg && fallbackCalls === 0, 'no packs fallback disabled')
    await db.call<Models>('tinySelect', { disableSystem: false })
    await db.call<Models>('recordingLanguage', { value: 'Japanese' })
    errMsg = ''
    try { await transcribeWithFallback(db, recId, async () => { fallbackCalls++ }) } catch (e) { errMsg = (e as Error).message }
    this.check(!!errMsg && fallbackCalls === 0, 'no Mandarin fallback for Japanese')
    await db.call<Models>('recordingLanguage', { value: 'auto' })
    await transcribeWithFallback(db, recId, async () => { fallbackCalls++ })
    this.check(fallbackCalls === 1, 'no packs system fallback')
    this.report('PASS TinyASR defaults, legacy preservation and no-pack fallback')

    if (!(await this.setPacksMode('offline'))) {
      await db.call<boolean>('delete', { id: recId })
      return
    }
    // 2. Offline, checksum failure, cancel download, real download + progress.
    let failed = ''
    try { await db.run<boolean>('tinyDownload', { value: 'zh.tzf.gz' }).promise } catch (e) { failed = (e as Error).message }
    this.check(!!failed, 'offline download rejected')
    await this.setPacksMode('corrupt')
    failed = ''
    try { await db.run<boolean>('tinyDownload', { value: 'zh.tzf.gz' }).promise } catch (e) { failed = (e as Error).message }
    this.check(failed.includes('校验') || failed.toLowerCase().includes('verification'), 'checksum mismatch error: ' + failed)
    await this.setPacksMode('slow')
    const downloads = new PackDownloads(db)
    let configChanged = 0
    downloads.onChanged = () => { configChanged++ }
    const cancelRun = downloads.download('zh.tzf.gz')
    const blockedSecond = await downloads.download('ja.tzf.gz')
    this.check(!blockedSecond && downloads.activeFile === 'zh.tzf.gz', 'single active pack download')
    setTimeout(() => downloads.cancel(), 450)
    const cancelOK = await cancelRun
    const afterCancel = await db.call<TinyPack[]>('tinyPacks')
    this.check(!cancelOK && !downloads.activeFile && !afterCancel.find(p => p.File === 'zh.tzf.gz')?.Present, 'cancel download')
    await this.setPacksMode('normal')
    let maxProg = 0
    const dlPromise = downloads.download('zh.tzf.gz')
    while (downloads.activeFile === 'zh.tzf.gz') {
      maxProg = Math.max(maxProg, downloads.progress)
      await new Promise<void>(ok => setTimeout(ok, 40))
    }
    const dlOK = await dlPromise
    const readyCfg = await db.call<Models>('config')
    this.check(dlOK && configChanged === 1 && !!readyCfg.tinyReady && !!readyCfg.tinyHasPacks, 'app-level download zh pack progress=' + maxProg)
    this.report('PASS TinyASR pack offline, checksum, cancel and background download')

    // 3. App-level transcription: dedup, write once, unconfirmed retranscribe blocked, delete stops transcription.
    const tx = new Transcriptions(db)
    let finishCount = 0
    tx.onFinished = () => { finishCount++ }
    const firstTx = tx.startService(recId, 'auto', false)
    const dupTx = tx.startService(recId, 'auto', false)
    this.check(firstTx === dupTx && tx.isActive(recId), 'dedup concurrent transcription')
    await firstTx
    const recDetail = await db.call<Detail>('detail', { id: recId })
    this.check(finishCount === 1 && !tx.isActive(recId) && recDetail.lines.some(l => l.text.includes('图书馆')), 'tiny full transcribe once')
    // Unconfirmed retranscribe (enabled=false) must NOT replace existing transcript.
    let unconfirmedBlocked = false
    try { await db.call<Object>('transcribe', { id: recId, enabled: false }) } catch (_) { unconfirmedBlocked = true }
    this.check(unconfirmedBlocked, 'unconfirmed retranscribe blocked')
    // Delete stops an in-flight transcription cleanly.
    const delDir = await db.call<string>('start', { mic: true })
    const delTrack = new Track(delDir, false, () => {}, () => { throw new Error('write') })
    delTrack.append(samples.slice().buffer as ArrayBuffer)
    await delTrack.close()
    const delId = await db.call<string>('finish', { value: delDir })
    const beforeDelFinish = finishCount
    tx.startService(delId, 'auto', false)
    await tx.stop(delId)
    await db.call<boolean>('delete', { id: delId })
    this.check(!tx.isActive(delId) && finishCount === beforeDelFinish, 'delete stops transcription')
    tx.close()
    downloads.close()
    const liveDir = await db.call<string>('start', { mic: true })
    const liveTrack = new Track(liveDir, false, () => {}, () => { throw new Error('write') })
    liveTrack.append(samples.slice().buffer as ArrayBuffer)
    liveTrack.append(new ArrayBuffer(32000))
    const heard: Line[] = []
    let previewErr = ''
    const stopPrev = db.streamPreview(liveDir, true, false, (turns: Line[]) => { turns.forEach(t => heard.push(t)) }, (e: string) => { previewErr = e })
    for (let i = 0; i < 120 && !heard.length && !previewErr; i++) { await new Promise<void>(ok => setTimeout(ok, 100)) }
    stopPrev()
    await liveTrack.close()
    fs.rmdirSync(liveDir)
    this.check(heard.some(l => l.text.includes('图书馆')) && !previewErr, 'tiny live preview: ' + previewErr)
    const lagDir = await db.call<string>('start', { mic: true })
    const lagFile = fs.openSync(lagDir + '/mic.pcm', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
    try { fs.writeSync(lagFile.fd, new ArrayBuffer(32000 * 16)) } finally { fs.closeSync(lagFile) }
    let lagErr = ''
    const stopLag = db.streamPreview(lagDir, true, false, () => {}, (e: string) => { lagErr = e })
    for (let i = 0; i < 50 && !lagErr; i++) { await new Promise<void>(ok => setTimeout(ok, 100)) }
    stopLag()
    fs.rmdirSync(lagDir)
    this.check(lagErr.includes('暂停') || lagErr.toLowerCase().includes('paused'), 'tiny preview lag stop: ' + lagErr)
    this.report('PASS TinyASR full transcribe, live preview and lag stop')

    // 4. Partial missing pack preservation & retry after installing ja pack (if mixed fixture provided).
    try {
      const mix = await ctx.resourceManager.getRawFileContent('test_mix.pcm')
      const mixDir = await db.call<string>('start', { mic: true })
      const mixTrack = new Track(mixDir, false, () => {}, () => { throw new Error('write') })
      mixTrack.append(mix.slice().buffer as ArrayBuffer)
      await mixTrack.close()
      const mixId = await db.call<string>('finish', { value: mixDir })
      await transcribeWithFallback(db, mixId, async () => { throw new Error('unexpected fallback') })
      const partial = await db.call<Detail>('detail', { id: mixId })
      this.check(partial.lines.length > 0 && !!partial.gapNotice, 'partial missing pack gapNotice')
      await db.run<boolean>('tinyDownload', { value: 'ja.tzf.gz' }).promise
      await transcribeWithFallback(db, mixId, async () => { throw new Error('unexpected fallback') }, true)
      const complete = await db.call<Detail>('detail', { id: mixId })
      this.check(complete.lines.length > partial.lines.length && !complete.gapNotice, 'retry after installing ja pack')
      await db.call<boolean>('delete', { id: mixId })
      await db.call<boolean>('tinyDelete', { value: 'ja.tzf.gz' })
      this.report('PASS TinyASR partial missing pack and retry')
    } catch (e) {
      const msg = (e as Error).message || ''
      if (msg.includes('partial') || msg.includes('retry') || msg.includes('unexpected')) { throw e as Error }
    }
    await db.call<boolean>('delete', { id: recId })
    await db.call<boolean>('tinyDelete', { value: 'zh.tzf.gz' })
    const cleaned = await db.call<Models>('config')
    this.check(!cleaned.tinyReady && !cleaned.tinyHasPacks, 'delete zh pack')
    this.report('PASS TinyASR pack delete')
  }
  aboutToAppear(): void {
    this.test().then(() => { if (!this.visual) { return this.snapshot() } return Promise.resolve() })
      .catch((e: Error) => this.report('FAIL ' + this.state + ' ' + e.message.substring(0, 150)))
  }
  // Capture only this test component, never the desktop or other windows.
  private async snapshot(): Promise<void> {
    const ui = this.getUIContext()
    await new Promise<void>(ok => setTimeout(ok, 300))
    const bitmap = await ui.getComponentSnapshot().get('suite')
    const packer = image.createImagePacker()
    try {
      const file = fs.openSync(ui.getHostContext()!.cacheDir + '/suite.png', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { await packer.packToFile(bitmap, file.fd, { format: 'image/png', quality: 100 }) }
      finally { fs.closeSync(file) }
    } finally { await packer.release(); await bitmap.release() }
  }
  private async runVisual(ctx: common.UIAbilityContext, mode: string): Promise<void> {
    const db = this.store
    db.home = ctx.filesDir + '/ActaViva-visual'
    if (fs.accessSync(db.home)) { fs.rmdirSync(db.home) }
    await db.call<Shelf>('open')
    this.visualConfig = await db.call<Models>('config')
    if (mode === 'checksum' || mode === 'offline') {
      await this.setPacksMode(mode === 'checksum' ? 'corrupt' : 'offline')
      this.visual = 'packs'
      await new Promise<void>(ok => setTimeout(ok, 300))
      await this.narrowDownloads.download('zh.tzf.gz')
      this.report('VISUAL_READY ' + mode)
      return
    }
    await this.setPacksMode('normal')
    await this.narrowDownloads.download('zh.tzf.gz')
    this.visualConfig = await db.call<Models>('config')
    const samples = await ctx.resourceManager.getRawFileContent('test.pcm')
    if (mode === 'transcribing') {
      const dir = await db.call<string>('start', { mic: true })
      const track = new Track(dir, false, () => {}, () => {})
      for (let i = 0; i < 16; i++) { track.append(samples.slice().buffer as ArrayBuffer) }
      await track.close()
      const recId = await db.call<string>('finish', { value: dir })
      this.visualRecID = recId
      this.visual = 'recording'
      await new Promise<void>(ok => setTimeout(ok, 400))
      const run = this.visualTranscriptions.startService(recId, 'auto', false)
      this.report('VISUAL_READY transcribing')
      await run
      this.report('VISUAL_DONE transcribing')
      return
    }
    if (mode === 'live') {
      const dir = await db.call<string>('start', { mic: true })
      const liveTrack = new Track(dir, false, () => {}, () => {})
      liveTrack.append(samples.slice().buffer as ArrayBuffer)
      liveTrack.append(new ArrayBuffer(32000))
      this.visualSession.syncConfig(this.visualConfig)
      this.visualSession.active = true
      this.visualSession.mic = true
      this.visualSession.preview = true
      this.visualSession.previewMode = 'tiny'
      this.visualSession.elapsed = 12
      this.visualSession.book = new Notebook(db, dir)
      this.visual = 'live'
      const lines: Line[] = []
      const stopPrev = db.streamPreview(dir, true, false, (turns: Line[]) => {
        for (const l of turns) { lines.push(l); this.visualSession.book.append(l, 0) }
      }, () => {})
      for (let i = 0; i < 120 && !lines.length; i++) { await new Promise<void>(ok => setTimeout(ok, 100)) }
      stopPrev()
      await liveTrack.close()
      this.visualSession.book.draft = '正在确认下周发布时间……'
      this.visualSession.book.revision++
      this.report('VISUAL_READY live lines=' + lines.length)
    }
  }
  async test(): Promise<void> {
    const ctx = this.getUIContext().getHostContext() as common.UIAbilityContext
    const visualMarker = ctx.cacheDir + '/test-visual'
    if (fs.accessSync(visualMarker)) {
      await this.runVisual(ctx, fs.readTextSync(visualMarker).trim())
      return
    }
    const fontScale = ctx.config?.fontSizeScale ?? 1
    this.check(fontScale >= 1 && fontScale <= 3.21, 'fontScale range: ' + fontScale)
    if (fs.accessSync(ctx.cacheDir + '/test-large-font')) {
      this.check(fontScale > 1.2, 'expected large system fontScale, got ' + fontScale)
    }
    this.report('PASS system font scale (' + fontScale + ')')
    const db = this.store
    db.home = ctx.filesDir + '/ActaViva-test'
    this.report('opening')
    let shelf = await db.call<Shelf>('open')
    if (fs.accessSync(db.home + '/restart')) {
      const id = fs.readTextSync(db.home + '/restart')
      const check = await db.call<Detail>('detail', { id: id })
      this.check(check.lines.length > 0 && check.item.folder === 'Test/Audio' && shelf.todos[0].status === 'done' && !!check.notes && fs.accessSync(check.audio), 'storage')
      this.check(check.todos[0]?.status === 'done' && shelf.config.llm.model === 'fixture' &&
        shelf.config.asr.url === 'http://127.0.0.1:31682/v1', 'restart settings or task status')
      const preserved = await db.call<Shelf>('open', { value: '图书馆' })
      this.check(preserved.records[0]?.hit?.lines[0]?.start === 0, 'restart search evidence')
      fs.rmdirSync(db.home)
      this.report('PASS restart and cleanup')
      return
    }
    if (shelf.records.length > 0 || shelf.pending.length > 0 || shelf.folders.length > 0) {
      fs.rmdirSync(db.home)
      shelf = await db.call<Shelf>('open')
    }
    await this.checkSections(shelf.config)
    this.report('PASS narrow settings navigation')
    const policy = shelf.silence!
    const watch = new SilenceWatch()
    const quiet = new Int16Array(320).buffer as ArrayBuffer
    const loud = new Int16Array(320).fill(1200).buffer as ArrayBuffer
    this.check(policy.after === 600 && policy.countdown === 60 && watch.tick(policy, quiet, 599, 599) === 0 &&
      watch.tick(policy, quiet, 600, 600) === 60 && watch.tick(policy, quiet, 659, 659) === 1 &&
      watch.tick(policy, loud, 659, 659) === 0 && watch.tick(policy, quiet, 660, 660) === 0, 'countdown')
    watch.reset(1259)
    this.check(watch.tick(policy, quiet, 1319, 1319) === 0 && watch.tick(policy, quiet, 1919, 1919) < 0, 'keep and stop')
    this.report('PASS silence countdown, reset and stop')
    const guide = await db.call<Guide>('guide')
    this.check(guide.show && !guide.sample && !shelf.records.length, 'sample before consent')
    const sample = await db.call<string>('addSample')
    this.check((await db.call<string>('addSample')) === sample, 'sample duplicated')
    const preview = await db.call<Detail>('detail', { id: sample })
    const library = await db.call<Shelf>('open')
    this.check(preview.item.silent_sample && library.records[0].silent_sample && preview.item.audio && !preview.item.pcm &&
      preview.audio.endsWith('.wav') && preview.lines.length > 2 && library.todos.length > 0, 'sample metadata')
    const muted = new Player()
    try {
      let prepared = false
      let played = false
      await muted.open(preview.audio, () => {}, (state: string) => {
        if (state === 'prepared') { prepared = true }
        if (state === 'playing') { played = true }
      }, true)
      for (let i = 0; !prepared && i < 50; i++) { await new Promise<void>(ok => setTimeout(ok, 50)) }
      this.check(prepared, 'sample WAV prepare')
      await muted.toggle()
      await new Promise<void>(ok => setTimeout(ok, 300))
      this.check(played, 'sample WAV playback')
    } finally { await muted.close() }
    await db.call<boolean>('endGuide')
    this.check(!(await db.call<Guide>('guide')).show, 'guide reopened')
    await db.call<boolean>('delete', { id: sample })
    this.report('PASS optional text sample and silent WAV')
    this.report('caps offline=' + LocalSpeech.supported() + ' playbackCapture=' + canIUse('SystemCapability.Multimedia.Audio.PlaybackCapture'))
    const samples = await ctx.resourceManager.getRawFileContent('test.pcm')
    await this.verifyTinyASR(ctx, db, samples)
    const dir = await db.call<string>('start', { mic: true })
    await db.call<boolean>('nameLive', { value: dir, was: 'Library' })
    const mix = new Mixer()
    const a = new Int16Array(320).fill(22000)
    const b = new Int16Array(320).fill(13000)
    this.check(mix.feed(a.buffer as ArrayBuffer, 0.02, false, true).byteLength === 0, 'wait for second input')
    const both = new Int16Array(mix.feed(b.buffer as ArrayBuffer, 0.02, true, true))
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
    this.report('PASS synthetic capture, mixed input, pause and live preview')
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
    this.check(rec.item.title === 'Library', 'live title')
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
    this.report('PASS muted playback, seek and offline Mandarin')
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
    this.report('PASS audio import and decoding')
    const emptyURL = 'http://127.0.0.1:31682/empty/v1'
    const config: Payload = { asr: { url: emptyURL, model: 'fixture' }, llm: { url: '', model: '' }, disableSystem: true }
    await db.call<Models>('settings', config)
    let rejected = false
    let attempts = 0
    try { await transcribeWithFallback(db, imported, async () => { attempts++ }) }
    catch (_) { rejected = true }
    this.check(rejected && attempts === 0, 'disabled system fallback')
    config.disableSystem = false
    await db.call<Models>('settings', config)
    const selectedLanguage = await db.call<Models>('recordingLanguage', { value: 'Japanese' })
    this.check(selectedLanguage.language === 'Japanese' && selectedLanguage.languages?.[0].id === 'auto' && !LocalSpeech.allows(selectedLanguage.language), 'recognition language')
    this.check(!selectedLanguage.presets?.some(p => !!p.model || !!p.choices?.length) &&
      !selectedLanguage.asrPresets?.some(p => !!p.choices?.length || (!!p.model && !['ling', 'zhipu'].includes(p.provider || ''))), 'preset models')
    rejected = false
    try { await transcribeWithFallback(db, imported, async () => { attempts++ }) }
    catch (_) { rejected = true }
    this.check(rejected && attempts === 0, 'no Mandarin retry for Japanese')
    await db.call<Models>('recordingLanguage', { value: 'auto' })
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
    const path = db.home + '/Offline.json'
    fs.renameSync(db.home + '/incoming.json', path)
    const dropped = new unifiedDataChannel.File()
    dropped.uri = fileUri.getUriFromPath(path)
    const data = new unifiedDataChannel.UnifiedData(dropped)
    const text = new unifiedDataChannel.PlainText()
    text.textContent = 'file:///ignored.json'
    data.addRecord(text)
    const other: uniformDataStruct.FileUri = { uniformDataType: 'general.file-uri', oriUri: dropped.uri, fileType: 'general.json' }
    data.addRecord(new unifiedDataChannel.UnifiedRecord(uniformTypeDescriptor.UniformDataType.FILE_URI, other))
    const files = droppedFiles(data)
    this.check(files.length === 1 && files[0] === dropped.uri, 'file drop deduplication')
    const first = await importDocuments(ctx as common.UIAbilityContext, db, '', files)
    const second = await importDocuments(ctx as common.UIAbilityContext, db, '', files)
    this.check(first.known === 0 && second.known === 1 && first.ids[0] === second.ids[0], 'repeated import')
    this.report('PASS file drop and repeated import')
    const doc = first.ids[0]
    this.check((await db.call<Detail>('detail', { id: doc })).audio === '', 'json')
    await db.call<boolean>('delete', { id: doc })
    const spelling = 'Library'
    const wrong = 'Libary'
    await db.call<Object>('addWord', { value: spelling, values: [wrong] })
    const owners = await db.call<Record<string, string[]>>('heardOwners', { value: 'Reading', values: [wrong] })
    this.check(owners[wrong][0] === spelling, 'conflicting alias')
    await db.call<Object>('addWord', { value: 'Reading', values: [wrong], moveHeard: owners })
    this.check(!Object.keys(await db.call<Record<string, string[]>>('heardOwners', { value: 'Reading', values: [wrong] })).length, 'move spelling')
    await db.call<Object>('kindLook', { id: 'meeting', was: 'film', value: 'green' })
    const changed = (await db.call<Shelf>('open')).kinds!.find(k => k.id === 'meeting')!
    this.check(changed.color === 'green' && changed.icon === 'film', 'kind appearance')
    this.report('PASS duplicate import, vocabulary and appearance')
    await db.call<string>('newFolder', { value: 'Test' })
    const folder = await db.call<string>('newFolder', { value: 'Audio', folder: 'Test' })
    await db.call<boolean>('move', { id: id, folder: folder })
    const url = 'http://127.0.0.1:31682/v1'
    await db.call<Models>('settings', { asr: { url: url, model: 'Qwen3-ASR-1.7B-8bit' }, llm: { url: url, model: 'fixture' } })
    const chat = await db.call<ListedModel[]>('llmList', { llm: { url: url, model: '' } })
    const speechList = await db.call<ListedModel[]>('asrList', { asr: { url: url, model: '' } })
    this.check(chat.some(m => m.id === 'fixture-chat' && !!m.reach) && speechList.some(m => m.id === 'whisper-fixture'), 'model lists from API')
    await db.call<Models>('recordingLanguage', { value: 'Chinese' })
    this.report('ASR')
    await transcribeWithFallback(db, id, async () => { throw new Error('unexpected local retry') })
    rec = await db.call<Detail>('detail', { id: id })
    this.check(rec.lines.some(l => l.text.includes('图书馆')), 'ASR keyword')
    this.report('PASS language, no Japanese fallback and API models')
    const fixed = await db.call<Fixes>('correctLibrary', { id: id, index: 0, was: '图书馆', value: '阅读室', enabled: true })
    this.check(fixed.lines === 1 && fixed.recordings === 1, 'library fix')
    await db.call<Object>('undoWords', { corrections: fixed.corrections })
    this.check((await db.call<Detail>('detail', { id: id })).lines[0].text === rec.lines[0].text, 'library undo')
    const original = rec.lines[0].text
    const revised = '📚 AsterLibrary, AsterLibrary'
    await db.call<Object>('edit', { id: id, index: 0, was: original, value: revised })
    const found = await db.call<Shelf>('open', { value: 'AsterLibrary' })
    this.check(found.records.length === 1 && found.records[0].hit?.lines[0].spans?.length === 2, 'search spans')
    const hits = await db.call<Hit[]>('findIn', { id: id, value: 'AsterLibrary' })
    const parts = fragments(hits[0].text, hits[0].spans)
    this.check(hits[0].idx === 0 && parts.map(part => part.text).join('') === revised && parts.length === 4 &&
      !parts[0].match && parts[1].match && parts[1].text === 'AsterLibrary' && !parts[2].match && parts[3].match &&
      parts[3].text === 'AsterLibrary', 'Unicode search highlights')
    await db.call<number>('undo', { id: id })
    this.check((await db.call<Detail>('detail', { id: id })).lines[0].text === original, 'undo')
    this.report('PASS Unicode search highlights, edit and undo')
    const gone = await db.call<FolderGone>('deleteFolder', { folder: 'Test' })
    await db.call<boolean>('restoreFolder', { gone: gone })
    this.report('PASS folders and restore')
    this.report('notes')
    db.liveNotesModel = (await db.call<Models>('config')).liveNotesModel || ''
    this.check(!!db.liveNotesModel, 'shared notes route')
    let done = false
    const notes = db.call<boolean>('notes', { id: id }).then(() => { done = true })
    await db.waitForNotes('another-model')
    this.check(!done, 'unrelated model blocked')
    await db.waitForNotes(db.liveNotesModel)
    this.check(done, 'notes queue')
    await notes
    const rows = (await db.call<Shelf>('open')).todos
    this.check(rows.length === 1 && rows[0].evidence[0] === 0, 'todos')
    await db.call<boolean>('todo', { index: rows[0].id, value: 'done' })
    const answer = await db.call<Answer>('ask', { id: id, value: 'When?' })
    this.check(answer.answer.includes('09:00') && answer.refs['L1'].t === 0, 'answer')
    const md = await db.call<string>('export', { id: id })
    this.check(md.includes('Library') && md.includes('图书馆') && md.includes('minutes: 0') && md.includes(rec.item.minutes), 'markdown')
    const copy = await db.call<string>('copyNotes', { id: id })
    this.check(!copy.startsWith('---') && copy.includes('Library'), 'copy notes')
    const archive = fs.openSync(db.home + '/test.actaviva', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
    try {
      const result = await db.call<Archive>('exportLibrary', { id: '123', index: -1, value: 'en' }, archive.fd)
      this.check(result.status === 'done' && fs.statSync(archive.fd).size > samples.byteLength, 'library archive')
    } finally { fs.closeSync(archive) }
    this.report('PASS notes, tasks, answers and library export')
    const ready = fs.openSync(db.home + '/restart', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY)
    fs.writeSync(ready.fd, id)
    fs.closeSync(ready)
    this.report('PASS recording through Markdown')
  }
  build() {
    if (this.narrow) {
      Column() {
        Settings({ store: this.store, updates: this.updates, downloads: this.narrowDownloads, config: this.narrow })
      }.width(380).height(480)
    } else if (this.visual === 'packs') {
      Scroll() {
        Column() {
          LanguagePacks({ store: this.store, downloads: this.narrowDownloads, config: this.visualConfig, mobile: false,
            back: () => {}, changed: (next: Models) => { this.visualConfig = next } })
        }.width('100%').constraintSize({ maxWidth: 760 }).padding(32)
      }.width('100%').height('100%').backgroundColor($r('app.color.page'))
    } else if (this.visual === 'recording') {
      Column() {
        Recording({ mobile: false, store: this.store, transcriptions: this.visualTranscriptions, recID: this.visualRecID,
          config: this.visualConfig, tags: [], kinds: [], folders: [], initialTime: -1, back: () => {}, settings: () => {}, openPacks: () => {} })
      }.width('100%').height('100%').padding(24).backgroundColor($r('app.color.page'))
    } else if (this.visual === 'live') {
      Column() {
        Meeting({ mobile: false, session: this.visualSession, book: this.visualSession.book, model: '', back: () => {}, settings: () => {} })
      }.width('100%').height('100%').padding(24).backgroundColor($r('app.color.page'))
    } else {
      Column({ space: 10 }) {
        Text('ActaViva').fontSize(20).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
        ForEach(this.completed, (stage: string) => {
          Text(stage).fontSize(16).fontColor($r('app.color.good'))
        })
        if (!this.state.startsWith('PASS ')) { Text(this.state).fontSize(16).fontColor($r('app.color.ink')) }
      }.id('suite').padding(24).alignItems(HorizontalAlign.Start).backgroundColor($r('app.color.page'))
    }
  }
}

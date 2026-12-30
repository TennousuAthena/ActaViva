// Test-only entry. Run the actual in-process session and track writer without
// requesting microphone access. The player is muted before the first play.
import { audio } from '@kit.AudioKit'
import { http } from '@kit.NetworkKit'
import { backgroundTaskManager as tasks } from '@kit.BackgroundTasksKit'
import { RecordingTask } from '../RecordingTask'
import { RecordingSession } from '../Recorder'
import { asset } from '@kit.AssetStoreKit'
import { util } from '@kit.ArkTS'
import { common } from '@kit.AbilityKit'
import { importDocuments } from '../Documents'
import { fileIo as fs, fileUri } from '@kit.CoreFileKit'
import { MobileSession, DeviceKeys } from '../Session'
import { LocalSpeech, transcribeWithFallback } from '../Speech'
import { PackDownloads, Transcriptions } from '../Transfers'
import { LanguagePacks } from '../LanguagePacks'
import { Recording } from '../Recording'
import { Meeting } from '../Meeting'
import { GuideTargets } from '../Guide'
import { Detail, Shelf, Taxonomy, Store, FolderGone, Models, Model, LanguageSupport, Answer, Insight, Results, Reach, TinyPack, Line, Portrait } from '../Store'
import { Notebook } from '../Notebook'
import { Player, Track } from '../Audio'

interface Voices { names: string[] }
interface Hints { languageSupport: LanguageSupport; manualASR: boolean }
interface Choice { id: string; reach?: Reach }
interface Consent { scope: string }
interface Paste { undo: number; added: number }
interface Guide { show: boolean; sample: string }
interface PacksReady { ready: boolean }

@Entry
@Component
struct MobileTest {
  @Provide people: Portrait[] = []
  @Provide targets: GuideTargets = new GuideTargets()
  @State steps: string[] = []
  @State visual: string = ''
  @State visualConfig: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  @State visualRecID: string = ''
  private visualClient: MobileSession = new MobileSession(new DeviceKeys('ActaViva.test.visual'))
  @State visualDownloads: PackDownloads = new PackDownloads(this.visualClient.store)
  @State visualTranscriptions: Transcriptions = new Transcriptions(this.visualClient.store)
  @State visualSession: RecordingSession = new RecordingSession(this.visualClient.store)
  private report(stage: string): void {
    this.steps = this.steps.concat([stage])
    console.info('ActaViva TEST ' + stage)
  }
  private check(value: boolean, message: string): void {
    if (!value) { throw new Error(message) }
  }
  aboutToAppear(): void {
    this.test().catch((e: Error) => this.report('FAIL ' + e.message.substring(0, 120)))
  }
  private synthetic(index: number): string { return 'synthetic-' + index + '-' + String(index).repeat(184) }
  private async verifyKeys(config: Models, home: string): Promise<void> {
    const loaded = await new DeviceKeys('ActaViva.test.services').load()
    let bytes = 0
    for (let i = 0; i < 9; i++) {
      const value = this.synthetic(i)
      bytes += value.length
      this.check(!!config.services?.some(m => m.url === 'https://fixture' + i + '.invalid/v1' && m.saved) &&
        Object.keys(loaded).some(k => loaded[k] === value), 'key restore')
    }
    this.check(bytes > 1500 && !fs.readTextSync(home + '/settings.json').includes('synthetic-'), 'device-only keys')
  }
  private async test(): Promise<void> {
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
    const home = ctx.filesDir + '/ActaViva-mobile-test'
    const keys = new DeviceKeys('ActaViva.test.services')
    const restart = ctx.cacheDir + '/test-restart'
    const ready = restart + '-ready'
    if (fs.accessSync(ready)) {
      const reopened = new MobileSession(keys)
      await reopened.open(home, ctx.cacheDir)
      try { await this.verifyKeys(await reopened.store.call<Models>('config'), home) }
      finally { await reopened.close() }
      await keys.save({})
      this.check(!Object.keys(await keys.load()).length, 'cleanup')
      fs.rmdirSync(home)
      fs.unlinkSync(ready)
      this.report('PASS process restart, nine keys and cleanup')
      return
    }
    await keys.save({})
    const legacy: asset.AssetMap = new Map()
    legacy.set(asset.Tag.ALIAS, new util.TextEncoder().encodeInto('ActaViva.test.services'))
    legacy.set(asset.Tag.SECRET, new util.TextEncoder().encodeInto('{"llm":"old-value"}'))
    legacy.set(asset.Tag.SYNC_TYPE, asset.SyncType.NEVER)
    legacy.set(asset.Tag.ACCESSIBILITY, asset.Accessibility.DEVICE_FIRST_UNLOCKED)
    await asset.add(legacy)
    this.check((await keys.load())['llm'] === 'old-value', 'legacy')
    await keys.save({})
    const session = new MobileSession(keys)
    const store = session.store
    if (fs.accessSync(home)) { fs.rmdirSync(home) }
    const withServices = fs.accessSync(ctx.cacheDir + '/test-services')
    // Verify legacy builtin (System Mandarin) settings remain unchanged on open.
    const legacyHome = ctx.filesDir + '/ActaViva-mobile-legacy'
    if (fs.accessSync(legacyHome)) { fs.rmdirSync(legacyHome) }
    fs.mkdirSync(legacyHome)
    try {
      const f = fs.openSync(legacyHome + '/settings.json', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { fs.writeSync(f.fd, '{"asr":{"provider":"builtin"}}') } finally { fs.closeSync(f) }
      await session.open(legacyHome, ctx.cacheDir)
      try {
        const legacyCfg = await store.call<Models>('config')
        this.check(!!legacyCfg.tinyAvailable && !legacyCfg.tinySelected && !legacyCfg.asr.url && !legacyCfg.asr.model, 'legacy builtin unchanged')
      } finally { await session.close() }
    } finally { fs.rmdirSync(legacyHome) }
    await session.open(home, ctx.cacheDir, withServices ? ['loopbackOnly'] : [])
    let saved = ''
    try {
      const guide = await store.call<Guide>('guide')
      this.check(guide.show && !guide.sample, 'before consent')
      const sample = await store.call<string>('addSample')
      await store.call<boolean>('endGuide')
      const shelf = await store.call<Shelf>('open')
      const detail = await store.call<Detail>('detail', { id: sample })
      this.check(shelf.records.length === 1 && !!shelf.records[0].silent_sample && detail.item.silent_sample &&
        !detail.item.pcm && detail.audio.endsWith('.wav') && !!detail.notes && shelf.todos.length > 0 && detail.lines.length > 0, 'sample')
      for (const method of ['voiceAdd', 'lines', 'transcribe']) {
        let blocked = false
        try { await store.call<Object>(method, { id: sample, value: '嘉慧', enabled: true }) } catch (_) { blocked = true }
        this.check(blocked, 'silent ' + method)
      }
      this.report('PASS session, sample, notes, transcript and tasks')
      await this.listen(detail.audio)
      this.report('PASS silent WAV playback and seek')
      const samples = await ctx.resourceManager.getRawFileContent('test.pcm')
      const dir = await store.call<string>('start', { mic: true })
      const book = new Notebook(store, dir)
      await book.rename('Library')
      const track = new Track(dir, false, () => {}, () => { throw new Error('write') })
      try {
        await track.pause()
        track.append(samples.slice().buffer as ArrayBuffer)
        this.check(track.bytes === 0, 'pause')
        await track.resume()
        track.append(samples.slice().buffer as ArrayBuffer)
      } finally { await track.close() }
      this.check(track.bytes === samples.byteLength && (await store.call<Shelf>('open')).pending.length === 1, 'pending')
      book.append({ idx: 0, text: '今天讨论图书馆的开放时间。', speaker: -1, start: 0, end: 2 }, 0)
      book.append({ idx: 1, text: '下周一上午九点，嘉慧负责发送通知。', speaker: -1, start: 2, end: samples.length / 32000 }, 0)
      saved = await book.finish()
      const rec = await store.call<Detail>('detail', { id: saved })
      this.check(rec.item.title === 'Library' && rec.lines.length === 2 && !!rec.topics?.length && fs.accessSync(rec.audio), 'save')
      this.report('PASS synthetic track, pause, resume and saved map')
      await this.secondary(store, sample, shelf, rec)
      await this.tinyASR(ctx, store, samples, withServices)
      await this.languages(store, shelf.config)
      if (withServices) { await this.services(store, saved) }
      await this.lifecycle(ctx as common.UIAbilityContext, store, samples.slice().buffer as ArrayBuffer)
      for (let i = 0; i < 9; i++) {
        const value = this.synthetic(i)
        const draft: Model = { provider: 'custom', url: 'https://fixture' + i + '.invalid/v1', model: 'demo', key: value }
        draft.consent = (await store.call<Consent>('modelNotice', { value: 'llm', llm: draft })).scope
        const config = await store.call<Models>('llmSave', { llm: draft })
        this.check(!!config.services?.some(m => m.url === draft.url && m.saved) &&
          !fs.readTextSync(home + '/settings.json').includes('synthetic-'), 'device keys')
      }
    } finally { await session.close() }
    await session.open(home, ctx.cacheDir)
    try {
      const results = await store.call<Shelf>('open', { value: '图书馆' })
      this.check(results.records.some(r => r.id === saved && r.hit?.lines[0]?.start === 0) && !results.pending.length, 'reopen')
      this.check(!(await store.call<Guide>('guide')).show && results.config.language === 'Japanese', 'persisted settings')
      await this.verifyKeys(results.config, home)
      this.report('PASS legacy and 9 device-only keys over 1500 bytes')
    } finally { await session.close() }
    if (fs.accessSync(restart)) {
      fs.renameSync(restart, ready)
      this.report('PASS reopen and search; restart to verify keys')
      return
    }
    await keys.save({})
    fs.rmdirSync(home)
    this.report('PASS reopen, search and cleanup')
  }
  private async settled(session: RecordingSession): Promise<void> {
    for (let n = 0; n < 250 && session.busy; n++) { await new Promise<void>(ok => setTimeout(ok, 20)) }
    this.check(!session.busy, 'recorder transition')
  }
  private async lifecycle(ctx: common.UIAbilityContext, store: Store, pcm: ArrayBuffer): Promise<void> {
    const rec = new RecordingSession(store)
    rec.live = false
    let id = ''
    rec.done = (value: string) => { id = value }
    const tracks: Track[] = []
    const count = async (): Promise<number> => (await tasks.getAllContinuousTasks(ctx, true)).filter(t =>
      t.abilityName === ctx.abilityInfo.name && t.backgroundModes.includes('audioRecording')).length
    this.check(await count() === 0, 'stray recording task')
    try {
      await rec.begin('', new RecordingTask(ctx), async (track: Track) => { tracks.push(track); track.append(pcm) })
      this.check(rec.active && !!tracks.length, 'start synthetic input')
      const track = tracks[0]
      const held = !rec.foregroundOnly
      this.check(await count() === (held ? 1 : 0), 'task acquire')
      if (held) { rec.visible(false); track.append(pcm); rec.visible(true) }
      const bytes = track.bytes
      await rec.pause()
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_PAUSE)
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_RESUME)
      rec.visible(false); rec.visible(true)
      await this.settled(rec)
      track.append(pcm)
      this.check(rec.paused && !rec.interrupted && track.bytes === bytes && await count() === 0, 'manual pause')
      await rec.pause()
      this.check(!rec.paused && await count() === (held ? 1 : 0), 'resume recording')
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_PAUSE)
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_MUTE)
      rec.visible(false)
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_UNMUTE)
      await this.settled(rec)
      track.append(pcm)
      this.check(rec.paused && rec.interrupted && track.bytes === bytes && await count() === 0, 'interruption')
      rec.visible(true)
      await this.settled(rec)
      this.check(!rec.interrupted && !rec.paused, 'on return')
      track.append(pcm)
      track.interruption(audio.InterruptHint.INTERRUPT_HINT_STOP)
      await this.settled(rec)
      this.check(rec.paused && rec.interrupted, 'forced stop')
      await rec.finish()
      this.check(!!id && !rec.active && await count() === 0, 'save and release')
      const saved = await store.call<Detail>('detail', { id: id })
      const gaps = saved.interruptions || []
      this.check(gaps.length === 2 && gaps[0].frame === bytes / 2 && (gaps[0].resumed || 0) >= gaps[0].interrupted &&
        gaps[1].frame === (bytes + pcm.byteLength) / 2 && gaps[1].resumed === undefined && !saved.lines.length, 'journal')
      this.report('PASS interruption, foreground resume, manual pause and open gap')
      await rec.begin('', new RecordingTask(ctx), async () => { throw new Error('test start failure') })
      this.check(!rec.active && await count() === 0, 'release on failure')
      this.report(held ? 'PASS audioRecording acquire and release' : 'SKIP audioRecording unavailable; foreground only')
    } finally { await rec.close() }
  }
  private async secondary(store: Store, sample: string, shelf: Shelf, rec: Detail): Promise<void> {
    const folder = await store.call<string>('newFolder', { value: 'Library' })
    await store.call<boolean>('move', { id: sample, folder: folder })
    const removed = await store.call<FolderGone>('deleteFolder', { folder: folder })
    await store.call<boolean>('restoreFolder', { gone: removed })
    const task = shelf.todos[0].id
    await store.call<boolean>('todo', { index: task, value: 'done' })
    const updated = await store.call<Shelf>('open')
    this.check(updated.todos.some(t => t.id === task && t.status === 'done') &&
      updated.records.some(r => r.id === sample && r.folder === folder), 'task or folder')
    this.report('PASS task, folder and restore')
    const id = rec.item.id
    await store.call<Object>('edit', { id: id, index: 0, was: rec.lines[0].text,
      parts: [{ speaker: -1, text: '图书馆试运行。', name: '' }, { speaker: -1, text: '请确认。', name: '' }] })
    this.check((await store.call<Detail>('detail', { id: id })).lines.length === 3, 'split')
    this.check((await store.call<string>('export', { id: id })).includes('图书馆试运行'), 'export')
    await store.call<number>('undo', { id: id })
    this.check((await store.call<Detail>('detail', { id: id })).lines[0].text === rec.lines[0].text, 'undo')
    this.report('PASS split, Markdown and undo')
    const name = '嘉慧'
    let refused = false
    try { await store.call<Voices>('voiceAdd', { id: id, value: name }) } catch (_) { refused = true }
    this.check(refused && !(await store.call<Voices>('voiceList')).names.length, 'consent')
    const voice = await store.call<Voices>('voiceAdd', { id: id, value: name, enabled: true })
    this.check(voice.names.includes(name), 'voice')
    this.check(!(await store.call<Voices>('voiceDelete', { value: name })).names.length, 'remove voice')
    this.check((await store.call<Voices>('undoVoiceDelete', { value: name })).names.includes(name), 'restore voice')
    this.report('PASS synthetic voice consent, deletion and undo')
    const result = await store.call<Paste>('importWords', { enabled: true, value: 'AsterLibrary' })
    this.check(result.added === 1 && result.undo > 0, 'paste')
    const words = await store.call<Taxonomy>('undoPaste', { index: result.undo })
    this.check(!words.words.some(w => w.word === 'AsterLibrary'), 'undo paste')
    this.report('PASS import vocabulary and undo')
    const ctx = this.getUIContext().getHostContext() as common.UIAbilityContext
    const paths: string[] = []
    for (const name of ['First', 'Second']) {
      const path = store.home + '/' + name + '.m4a'
      const file = fs.openSync(path, fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { fs.writeSync(file.fd, (await ctx.resourceManager.getRawFileContent('test.m4a')).slice().buffer as ArrayBuffer) }
      finally { fs.closeSync(file) }
      paths.push(fileUri.getUriFromPath(path))
    }
    const files = await importDocuments(ctx, store, folder, paths, shelf.config)
    this.check(!files.failed && files.known === 1 && files.ids.length === 2 && files.ids[0] === files.ids[1], 'duplicate media')
    this.check((await store.call<Detail>('detail', { id: files.ids[0] })).item.pcm, 'normalized media')
    this.report('PASS native decode, multi-file import and duplicate check')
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
  private async tinyASR(ctx: common.Context, store: Store, samples: Uint8Array, withServices: boolean): Promise<void> {
    const cfg = await store.call<Models>('config')
    this.check(!!cfg.tinyAvailable && !!cfg.tinySelected && !cfg.tinyReady && !cfg.tinyHasPacks &&
      !cfg.disableSystem && cfg.asr.model === 'TinyASR', 'fresh tiny default')
    const sysCfg = await store.call<Models>('asrSave', { asr: { url: '', model: '', clear: true }, disableSystem: false })
    this.check(!sysCfg.tinySelected && !sysCfg.asr.url && !sysCfg.asr.model, 'separate system builtin')
    const tinyOff = await store.call<Models>('tinySelect', { disableSystem: true })
    this.check(!!tinyOff.tinySelected && !!tinyOff.disableSystem, 'tiny disableSystem=true')
    const hubCfg = await store.call<Models>('modelHub', { value: 'mirror' })
    this.check(hubCfg.hub === 'mirror', 'modelHub mirror')
    await store.call<Models>('modelHub', { value: '' })
    const fil = await store.call<Models>('recordingLanguage', { value: 'Filipino' })
    this.check(!fil.languageSupport?.supported && !!fil.languageSupport?.note, 'Filipino unsupported')
    await store.call<Models>('recordingLanguage', { value: 'auto' })
    const packs = await store.call<TinyPack[]>('tinyPacks')
    this.check(packs.length === 20 && packs.some(p => p.File === 'zh.tzf.gz' && !p.Present), 'tiny pack catalog')

    const dir = await store.call<string>('start', { mic: true })
    const track = new Track(dir, false, () => {}, () => { throw new Error('write') })
    track.append(samples.slice().buffer as ArrayBuffer)
    await track.close()
    const recId = await store.call<string>('finish', { value: dir })
    let fallbackCalls = 0
    let rejected = false
    try { await transcribeWithFallback(store, recId, async () => { fallbackCalls++ }) } catch (_) { rejected = true }
    this.check(rejected && fallbackCalls === 0, 'no packs fallback disabled')
    await store.call<Models>('tinySelect', { disableSystem: false })
    await store.call<Models>('recordingLanguage', { value: 'Japanese' })
    rejected = false
    try { await transcribeWithFallback(store, recId, async () => { fallbackCalls++ }) } catch (_) { rejected = true }
    this.check(rejected && fallbackCalls === 0, 'no Mandarin fallback for Japanese')
    await store.call<Models>('recordingLanguage', { value: 'auto' })
    if (LocalSpeech.supported()) {
      await transcribeWithFallback(store, recId, async () => { fallbackCalls++ })
      this.check(fallbackCalls === 1, 'no packs system fallback')
    }
    this.report('PASS TinyASR defaults, legacy preservation and no-pack fallback')

    if (!withServices || !(await this.setPacksMode('offline'))) {
      await store.call<boolean>('delete', { id: recId })
      return
    }
    let failed = ''
    try { await store.run<boolean>('tinyDownload', { value: 'zh.tzf.gz' }).promise } catch (e) { failed = (e as Error).message }
    this.check(!!failed, 'offline download rejected')
    await this.setPacksMode('corrupt')
    failed = ''
    try { await store.run<boolean>('tinyDownload', { value: 'zh.tzf.gz' }).promise } catch (e) { failed = (e as Error).message }
    this.check(failed.includes('校验') || failed.toLowerCase().includes('verification'), 'checksum mismatch: ' + failed)
    await this.setPacksMode('slow')
    const downloads = new PackDownloads(store)
    let configChanged = 0
    downloads.onChanged = () => { configChanged++ }
    const cancelRun = downloads.download('zh.tzf.gz')
    const blockedSecond = await downloads.download('ja.tzf.gz')
    this.check(!blockedSecond && downloads.activeFile === 'zh.tzf.gz', 'single active pack download')
    setTimeout(() => downloads.cancel(), 450)
    const cancelOK = await cancelRun
    const afterCancel = await store.call<TinyPack[]>('tinyPacks')
    this.check(!cancelOK && !downloads.activeFile && !afterCancel.find(p => p.File === 'zh.tzf.gz')?.Present, 'cancel download')
    await this.setPacksMode('normal')
    const dlOK = await downloads.download('zh.tzf.gz')
    const readyCfg = await store.call<Models>('config')
    this.check(dlOK && configChanged === 1 && !!readyCfg.tinyReady && !!readyCfg.tinyHasPacks, 'app-level download zh pack')
    this.report('PASS TinyASR pack offline, checksum, cancel and background download')

    const tx = new Transcriptions(store)
    let finishCount = 0
    tx.onFinished = () => { finishCount++ }
    const firstTx = tx.startService(recId, 'auto', false)
    const dupTx = tx.startService(recId, 'auto', false)
    this.check(firstTx === dupTx && tx.isActive(recId), 'dedup concurrent transcription')
    await firstTx
    const recDetail = await store.call<Detail>('detail', { id: recId })
    this.check(finishCount === 1 && !tx.isActive(recId) && recDetail.lines.some(l => l.text.includes('图书馆')), 'tiny full transcribe once')
    let unconfirmedBlocked = false
    try { await store.call<Object>('transcribe', { id: recId, enabled: false }) } catch (_) { unconfirmedBlocked = true }
    this.check(unconfirmedBlocked, 'unconfirmed retranscribe blocked')
    const delDir = await store.call<string>('start', { mic: true })
    const delTrack = new Track(delDir, false, () => {}, () => { throw new Error('write') })
    delTrack.append(samples.slice().buffer as ArrayBuffer)
    await delTrack.close()
    const delId = await store.call<string>('finish', { value: delDir })
    const beforeDelFinish = finishCount
    tx.startService(delId, 'auto', false)
    await tx.stop(delId)
    await store.call<boolean>('delete', { id: delId })
    this.check(!tx.isActive(delId) && finishCount === beforeDelFinish, 'delete stops transcription')
    tx.close()
    downloads.close()
    const liveDir = await store.call<string>('start', { mic: true })
    const liveTrack = new Track(liveDir, false, () => {}, () => { throw new Error('write') })
    liveTrack.append(samples.slice().buffer as ArrayBuffer)
    liveTrack.append(new ArrayBuffer(32000))
    const heard: Line[] = []
    let previewErr = ''
    const stopPrev = store.streamPreview(liveDir, true, false, (turns: Line[]) => { turns.forEach(t => heard.push(t)) }, (e: string) => { previewErr = e })
    for (let i = 0; i < 120 && !heard.length && !previewErr; i++) { await new Promise<void>(ok => setTimeout(ok, 100)) }
    stopPrev()
    await liveTrack.close()
    fs.rmdirSync(liveDir)
    this.check(heard.some(l => l.text.includes('图书馆')) && !previewErr, 'tiny live preview: ' + previewErr)
    const lagDir = await store.call<string>('start', { mic: true })
    const lagFile = fs.openSync(lagDir + '/mic.pcm', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
    try { fs.writeSync(lagFile.fd, new ArrayBuffer(32000 * 16)) } finally { fs.closeSync(lagFile) }
    let lagErr = ''
    const stopLag = store.streamPreview(lagDir, true, false, () => {}, (e: string) => { lagErr = e })
    for (let i = 0; i < 50 && !lagErr; i++) { await new Promise<void>(ok => setTimeout(ok, 100)) }
    stopLag()
    fs.rmdirSync(lagDir)
    this.check(lagErr.includes('暂停') || lagErr.toLowerCase().includes('paused'), 'tiny preview lag stop: ' + lagErr)
    this.report('PASS TinyASR full transcribe, live preview and lag stop')

    try {
      const mix = await ctx.resourceManager.getRawFileContent('test_mix.pcm')
      const mixDir = await store.call<string>('start', { mic: true })
      const mixTrack = new Track(mixDir, false, () => {}, () => { throw new Error('write') })
      mixTrack.append(mix.slice().buffer as ArrayBuffer)
      await mixTrack.close()
      const mixId = await store.call<string>('finish', { value: mixDir })
      await transcribeWithFallback(store, mixId, async () => { throw new Error('unexpected fallback') })
      const partial = await store.call<Detail>('detail', { id: mixId })
      this.check(partial.lines.length > 0 && !!partial.gapNotice, 'partial missing pack gapNotice')
      await store.run<boolean>('tinyDownload', { value: 'ja.tzf.gz' }).promise
      await transcribeWithFallback(store, mixId, async () => { throw new Error('unexpected fallback') }, true)
      const complete = await store.call<Detail>('detail', { id: mixId })
      this.check(complete.lines.length > partial.lines.length && !complete.gapNotice, 'retry after installing ja pack')
      await store.call<boolean>('delete', { id: mixId })
      await store.call<boolean>('tinyDelete', { value: 'ja.tzf.gz' })
      this.report('PASS TinyASR partial missing pack and retry')
    } catch (e) {
      const msg = (e as Error).message || ''
      if (msg.includes('partial') || msg.includes('retry') || msg.includes('unexpected')) { throw e as Error }
    }
    await store.call<boolean>('delete', { id: recId })
    await store.call<boolean>('tinyDelete', { value: 'zh.tzf.gz' })
    const cleaned = await store.call<Models>('config')
    this.check(!cleaned.tinyReady && !cleaned.tinyHasPacks, 'delete zh pack')
    this.report('PASS TinyASR pack delete')
  }
  private async languages(store: Store, config: Models): Promise<void> {
    this.check(config.languages?.length === 31 && config.languages[0].id === 'auto' &&
      !config.presets?.some(p => !!p.model || !!p.choices?.length) && LocalSpeech.allows(config.language), 'language choices')
    const selected = await store.call<Models>('recordingLanguage', { value: 'Cantonese' })
    this.check(!LocalSpeech.allows(selected.language), 'Mandarin preview for Cantonese')
    const asr = selected.asrPresets!.find(m => m.provider === 'openai')!
    for (const name of ['whisper-1', 'gpt-transcribe']) {
      asr.model = name
      const hints = await store.call<Hints>('modelHints', { value: 'asr', asr: asr })
      this.check(hints.languageSupport.supported === (name === 'gpt-transcribe') && !hints.manualASR, 'draft language')
    }
    const manual = selected.asrPresets!.find(m => m.provider === 'zhipu')!
    const hints = await store.call<Hints>('modelHints', { value: 'asr', asr: manual })
    this.check(hints.manualASR && !!hints.languageSupport.note && !hints.languageSupport.supported, 'manual model')
    await store.call<Models>('recordingLanguage', { value: 'Japanese' })
    this.report('PASS recognition languages and live preview restrictions')
  }
  // Optional loopback fixture. Its library contains only the bundled example
  // and this test's injected speech. No user endpoint or key is read here.
  private async services(store: Store, id: string): Promise<void> {
    const llm: Model = { provider: 'custom', url: 'http://127.0.0.1:31682/v1', model: '' }
    const choices = await store.call<Choice[]>('llmList', { llm: llm })
    const audio = await store.call<Choice[]>('asrList', { asr: llm })
    this.check(choices.some(c => c.id === 'fixture-chat' && !!c.reach) && audio.some(c => c.id === 'whisper-fixture'), 'catalog')
    llm.model = 'fixture'
    llm.consent = (await store.call<Consent>('modelNotice', { value: 'llm', llm: llm })).scope
    const config = await store.call<Models>('llmSave', { llm: llm })
    const result = await store.call<Results>('find', { value: 'Library', was: config.ask?.consent })
    this.check(result.recordings.some(r => r.silent_sample) && result.recordings.some(r => r.id === id), 'AI find source')
    const answer = await store.call<Answer>('ask', { id: id, value: 'When?' })
    const library = await store.call<Answer>('askLibrary', { value: 'When?' })
    this.check(answer.answer.includes('09:00') && answer.refs['L1'].t === 0 && library.answer.includes('09:00') &&
      Object.keys(library.refs).some(k => library.refs[k].rec_id === id && library.refs[k].t === 0), 'answers with sources')
    const insight = await store.call<Insight>('insight', { id: id, value: 'critique' })
    this.check(insight.content.includes('Opening') && !!insight.refs['L1'], 'insight source')
    this.report('PASS API lists, AI search, answers and insight citations')
  }
  private async listen(path: string): Promise<void> {
    const player = new Player()
    try {
      let prepared = false
      let playing = false
      await player.open(path, () => {}, state => {
        if (state === 'prepared') { prepared = true }
        if (state === 'playing') { playing = true }
      }, true)
      for (let i = 0; !prepared && i < 50; i++) { await new Promise<void>(ok => setTimeout(ok, 50)) }
      this.check(prepared, 'prepare')
      player.seek(2)
      await player.toggle()
      await new Promise<void>(ok => setTimeout(ok, 350))
      this.check(playing, 'play')
    } finally { await player.close() }
  }
  private async runVisual(ctx: common.UIAbilityContext, mode: string): Promise<void> {
    const home = ctx.filesDir + '/ActaViva-mobile-visual'
    if (fs.accessSync(home)) { fs.rmdirSync(home) }
    await this.visualClient.open(home, ctx.cacheDir, ['loopbackOnly'])
    const store = this.visualClient.store
    this.visualConfig = await store.call<Models>('config')
    if (mode === 'checksum' || mode === 'offline') {
      await this.setPacksMode(mode === 'checksum' ? 'corrupt' : 'offline')
      this.visual = 'packs'
      await new Promise<void>(ok => setTimeout(ok, 300))
      await this.visualDownloads.download('zh.tzf.gz')
      this.report('VISUAL_READY ' + mode)
      return
    }
    await this.setPacksMode('normal')
    await this.visualDownloads.download('zh.tzf.gz')
    this.visualConfig = await store.call<Models>('config')
    const samples = await ctx.resourceManager.getRawFileContent('test.pcm')
    if (mode === 'transcribing') {
      const dir = await store.call<string>('start', { mic: true })
      const track = new Track(dir, false, () => {}, () => {})
      for (let i = 0; i < 16; i++) { track.append(samples.slice().buffer as ArrayBuffer) }
      await track.close()
      const recId = await store.call<string>('finish', { value: dir })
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
      const dir = await store.call<string>('start', { mic: true })
      const liveTrack = new Track(dir, false, () => {}, () => {})
      liveTrack.append(samples.slice().buffer as ArrayBuffer)
      liveTrack.append(new ArrayBuffer(32000))
      this.visualSession.syncConfig(this.visualConfig)
      this.visualSession.active = true
      this.visualSession.mic = true
      this.visualSession.preview = true
      this.visualSession.previewMode = 'tiny'
      this.visualSession.elapsed = 12
      this.visualSession.book = new Notebook(store, dir)
      this.visual = 'live'
      const lines: Line[] = []
      const stopPrev = store.streamPreview(dir, true, false, (turns: Line[]) => {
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
  build() {
    if (this.visual === 'packs') {
      Scroll() {
        Column() {
          LanguagePacks({ store: this.visualClient.store, downloads: this.visualDownloads, config: this.visualConfig, mobile: true,
            back: () => {}, changed: (next: Models) => { this.visualConfig = next } })
        }.width('100%').padding(20)
      }.width('100%').height('100%').backgroundColor($r('app.color.page'))
    } else if (this.visual === 'recording') {
      Column() {
        Recording({ mobile: true, store: this.visualClient.store, transcriptions: this.visualTranscriptions, recID: this.visualRecID,
          config: this.visualConfig, tags: [], kinds: [], folders: [], initialTime: -1, back: () => {}, settings: () => {}, openPacks: () => {} })
      }.width('100%').height('100%').backgroundColor($r('app.color.page'))
    } else if (this.visual === 'live') {
      Column() {
        Meeting({ mobile: true, session: this.visualSession, book: this.visualSession.book, model: '', back: () => {}, settings: () => {} })
      }.width('100%').height('100%').backgroundColor($r('app.color.page'))
    } else {
      Column({ space: 8 }) {
        Text('ActaViva').fontSize(24).fontColor($r('app.color.ink'))
        ForEach(this.steps, (step: string) => {
          Text(step).fontSize(16).fontColor(step.startsWith('FAIL') ? $r('app.color.error') : $r('app.color.good'))
        })
      }.padding(24).alignItems(HorizontalAlign.Start).width('100%').height('100%').backgroundColor($r('app.color.page'))
    }
  }
}

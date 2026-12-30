import { common } from '@kit.AbilityKit'
import { HdsTabs, HdsTabsController, HdsBarLayoutMode, HdsBarStyle, hdsMaterial } from '@kit.UIDesignKit'
import { MobileSession } from '../Session'
import { Store, Shelf, Recalled, Results, Models, FolderGone, Item, Portrait, Kind, Folder, Hit, Point, clock, displayDate } from '../Store'
import { RecordingTask } from '../RecordingTask'
import { RecordingSession } from '../Recorder'
import { Recording } from '../Recording'
import { Meeting } from '../Meeting'
import { GuideTargets } from '../Guide'
import { Questions, Conversation } from '../Questions'
import { Todos } from '../Todos'
import { Voices } from '../Voices'
import { Settings } from '../Settings'
import { Updates } from '../Updates'
import { PackDownloads, Transcriptions } from '../Transfers'
import { importDocuments } from '../Documents'
import { Avatar } from '../Looks'
import { destination, caption, heading, signal, marked, action, pageTitle, touchIcon, PageBack, mobileLink } from '../Controls'

interface LibraryRow { item: Item; firstInMonth: boolean }
interface Guide { show: boolean; sample: string }

@Entry
@Component
struct Mobile {
  @Provide people: Portrait[] = []
  @Provide targets: GuideTargets = new GuideTargets()
  private client: MobileSession = new MobileSession()
  private store: Store = this.client.store
  @State session: RecordingSession = new RecordingSession(this.store)
  @State updates: Updates = new Updates(this.store)
  @State downloads: PackDownloads = new PackDownloads(this.store)
  @State transcriptions: Transcriptions = new Transcriptions(this.store)
  @State chat: Conversation = new Conversation()
  @State shelf: Shelf = { records: [], folders: [], todos: [], pending: [], config: { asr: { url: '', model: '' }, llm: { url: '', model: '' } } }
  @State tab: number = 0
  @State side: boolean = false
  @State shortWindow: boolean = false
  @State showSearch: boolean = false
  private settingsBack: PageBack = new PageBack()
  private recordingBack: PageBack = new PageBack()
  private voicesBack: PageBack = new PageBack()
  @State compact: boolean = true
  @State ready: boolean = false
  @State busy: boolean = false
  @State error: ResourceStr = ''
  @State detail: string = ''
  @State seek: number = -1
  @State settings: boolean = false
  @State models: boolean = false
  @State live: boolean = false
  @State query: string = ''
  @State kind: string = ''
  @State managing: boolean = false
  @State folderName: string = ''
  @State parentFolder: string = ''
  @State renaming: string = ''
  @State removed?: FolderGone = undefined
  @State recalled?: Recalled[] = undefined
  @State finding: boolean = false
  @State paging: boolean = false
  private firstRecording: number = 0
  private firstResult: number = 0
  private findRequest: number = 0
  @State folder: string = ''
  @State guide: boolean = false
  @State sample: string = ''
  @State setup: string = ''
  @State autoTranscribe: boolean = false
  @State choosing: boolean = false
  private tabs: HdsTabsController = new HdsTabsController()
  private request: number = 0
  private refresh: number = -1
  private disposed: boolean = false
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  aboutToAppear(): void {
    this.getUIContext().getFont().registerFont({ familyName: 'Geist Mono', familySrc: $rawfile('GeistMono.ttf') })
    this.getUIContext().getFont().registerFont({ familyName: 'Geist', familySrc: $rawfile('Geist.ttf') })
    this.session.notify = (message: ResourceStr) => this.getUIContext().getPromptAction().showToast({ message: message })
    this.downloads.onChanged = (next: Models) => this.settingsSaved(next)
    this.transcriptions.onNotify = this.session.notify
    this.transcriptions.onFinished = () => { this.load() }
    this.session.done = (id: string) => {
      this.live = false
      if (id) {
        this.autoTranscribe = !!(this.shelf.config.tinySelected && this.shelf.config.tinyReady)
        this.open(id, -1, this.autoTranscribe)
      }
      this.load()
    }
    this.begin().catch((e: Error) => { this.error = e.message || $r('app.string.failed') })
  }
  private async begin(): Promise<void> {
    await this.client.open(this.ctx().filesDir + '/ActaViva', this.ctx().cacheDir)
    if (this.disposed) { return }
    this.session.restore()
    // Handheld capture is microphone-only. A PC source choice must not request system audio.
    this.session.mic = true
    this.session.system = false
    const guide = await this.store.call<Guide>('guide')
    await this.load()
    if (this.disposed) { return }
    this.ready = true
    this.client.changed = () => this.queueLoad()
    this.guide = guide.show
    this.sample = guide.sample || ''
    this.choosing = guide.show && !this.sample
  }
  private async restartGuide(): Promise<void> {
    if (this.busy || this.session.active) { return }
    this.busy = true
    try {
      const guide = await this.store.call<Guide>('guide', { enabled: true })
      this.sample = guide.sample || ''
      this.settings = false
      this.guide = true
      this.choosing = !this.sample
    } catch (_) { this.session.notify($r('app.string.failed')) }
    finally { this.busy = false }
  }
  private async chooseSample(accept: boolean): Promise<void> {
    if (!this.choosing || this.busy) { return }
    this.busy = true
    try {
      if (accept) { this.sample = await this.store.call<string>('addSample'); await this.load() }
      else { await this.store.call<boolean>('endGuide') }
      this.choosing = false
    } catch (_) { this.session.notify(accept ? $r('app.string.sample_error') : $r('app.string.failed')); this.choosing = false }
    finally { this.busy = false }
  }
  private async finishGuide(open: boolean = false, record: boolean = false): Promise<void> {
    if (this.busy || this.choosing) { return }
    this.busy = true
    try { await this.store.call<boolean>('endGuide'); this.guide = false }
    catch (_) { this.session.notify($r('app.string.failed')); return }
    finally { this.busy = false }
    if (open && this.sample) { this.open(this.sample) }
    if (record) { this.start() }
  }
  @Builder
  welcome() {
    Column({ space: 20 }) {
      if (this.choosing) {
        Scroll() {
          Column({ space: 20 }) {
            Image($r('app.media.ic_playlist')).width(44).height(44).supportSvg2(true).colorFilter($r('app.color.accent'))
            Text($r('app.string.sample_question')).fontWeight(FontWeight.Bold).fontSize(22).textAlign(TextAlign.Center).fontColor($r('app.color.ink'))
            Button($r('app.string.sample_import')).width('100%').constraintSize({ minHeight: 52 }).padding({ top: 10, bottom: 10 }).fontSize(18).maxFontScale(1.5).backgroundColor('#0071E3')
              .onClick(() => this.chooseSample(true))
            Button($r('app.string.sample_decline')).constraintSize({ minHeight: 48 }).padding({ top: 8, bottom: 8 }).fontSize(16).maxFontScale(1.5).fontColor($r('app.color.accent'))
              .backgroundColor(Color.Transparent).onClick(() => this.chooseSample(false))
          }.width('100%').constraintSize({ maxWidth: 360 }).padding(16)
        }.width('100%').layoutWeight(1).align(Alignment.Center)
      } else {
        Row() {
          pageTitle($r('app.string.mobile_guide'))
          Button($r('app.string.guide_end')).constraintSize({ minHeight: 44 }).fontSize(16).maxFontScale(1.4).backgroundColor(Color.Transparent)
            .fontColor($r('app.color.accent')).onClick(() => this.finishGuide())
        }.width('100%')
        Scroll() {
          Column({ space: 16 }) {
            if (this.sample) {
              heading($r('app.string.guide_sample'))
              caption($r('app.string.guide_play'))
              caption($r('app.string.guide_name'))
              caption($r('app.string.guide_task'))
              mobileLink($r('app.media.ic_play'), $r('app.string.open_record'), () => this.finishGuide(true))
            }
            mobileLink($r('app.media.ic_microphone'), $r('app.string.guide_record'), () => this.finishGuide(false, true))
            heading($r('app.string.models'))
            if (this.shelf.config.tinySelected && !this.shelf.config.tinyHasPacks) {
              mobileLink($r('app.media.ic_documentdownload'), $r('app.string.download_packs'), () => this.preferences(true, 'packs'))
            }
            mobileLink($r('app.media.ic_soundwave'), $r('app.string.choose_transcription'), () => this.preferences(true, 'asr'))
            mobileLink($r('app.media.ic_cpu'), $r('app.string.choose_notes'), () => this.preferences(true, 'llm'))
          }.width('100%').alignItems(HorizontalAlign.Start).padding({ bottom: 24, right: 8 })
        }.layoutWeight(1).width('100%').align(Alignment.TopStart)
      }
    }.width('100%').height('100%').constraintSize({ maxWidth: 600 }).padding(24).enabled(!this.busy)
  }
  private search(v: string): void {
    this.firstRecording = this.firstResult = 0
    this.findRequest++
    this.finding = false
    this.recalled = undefined
    this.query = v
    this.queueLoad()
  }
  private settingsSaved(next: Models): void {
    const old = this.shelf.config.ask || this.shelf.config.llm
    const current = next.ask || next.llm
    if (old.url !== current.url || old.model !== current.model || old.destinations !== current.destinations || old.consent !== current.consent) {
      this.chat = new Conversation()
      this.search(this.query)
    }
    this.session.syncConfig(next)
    this.shelf.config = next
    this.load()
  }
  private async find(): Promise<void> {
    if (this.finding || !this.query.trim()) { return }
    if (this.recalled) { this.recalled = undefined; return }
    const model = this.shelf.config.ask || this.shelf.config.llm
    if (!model.url || !model.consent) { this.preferences(true); return }
    const request = ++this.findRequest
    this.finding = true
    try {
      const result = await this.store.call<Results>('find', { value: this.query.trim(), was: model.consent })
      if (request === this.findRequest) { this.recalled = result.recordings || [] }
    } catch (e) { if (request === this.findRequest) { this.error = (e as Error).message || $r('app.string.failed') } }
    finally { if (request === this.findRequest) { this.finding = false } }
  }
  private async moreHits(item: Item): Promise<void> {
    const hit = item.hit
    if (!hit || this.paging) { return }
    const revision = this.request
    this.paging = true
    try {
      const page = await this.store.call<Results>('moreHits', { value: this.query, id: item.id,
        index: Math.max(hit.lines.length, hit.notes?.length || 0) })
      if (revision !== this.request || !page.recordings.length) { return }
      const next = page.recordings[0]
      item.hit = { lines: hit.lines.concat(next.lines), notes: (hit.notes || []).concat(next.notes || []),
        total: next.total, note_total: next.note_total }
      this.shelf.records = this.shelf.records.slice()
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.paging = false }
  }
  private queueLoad(): void {
    this.request++
    clearTimeout(this.refresh)
    this.refresh = setTimeout(() => this.load(), 180)
  }
  private async load(): Promise<void> {
    const current = ++this.request
    try {
      const shelf = await this.store.call<Shelf>('open', { value: this.query.trim() })
      if (this.disposed || current !== this.request) { return }
      this.shelf = shelf
      this.people = shelf.people || []
      this.session.syncConfig(shelf.config)
      this.session.silence = shelf.silence
      this.store.liveNotesModel = shelf.config.liveNotesModel || ''
      this.error = ''
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
  }
  aboutToDisappear(): void {
    this.disposed = true
    clearTimeout(this.refresh)
    this.downloads.close()
    this.transcriptions.close()
    this.session.close().finally(() => this.client.close()).catch(() => {})
  }
  onPageShow(): void { this.session.visible(true) }
  onPageHide(): void { this.session.visible(false) }
  onBackPress(): boolean {
    if (this.guide && !this.settings) { this.finishGuide(); return true }
    else if (this.live) { this.live = false }
    else if (this.settings) { if (!this.settingsBack.handle()) { this.settings = false } }
    else if (this.detail) { if (!this.recordingBack.handle()) { this.back() } }
    else if (this.managing) { this.managing = false }
    else if (this.tab === 3 && this.voicesBack.handle()) { return true }
    else if (this.showSearch) { this.showSearch = false; this.search('') }
    else if (this.query) { this.search('') }
    else if (this.tab !== 0) { this.tab = 0 }
    else if (this.session.active) { this.ctx().moveAbilityToBackground().catch(() => {}); return true }
    else { return false }
    return true
  }
  private open(id: string, time: number = -1, autoTranscribe: boolean = false): void {
    this.managing = false; this.settings = false; this.seek = time; this.autoTranscribe = autoTranscribe; this.detail = id
  }
  private back(): void { this.autoTranscribe = false; this.detail = ''; this.load() }
  private preferences(models: boolean = false, setup: string = ''): void { this.setup = setup; this.models = models; this.settings = true }
  private async start(): Promise<void> {
    if (!this.ready || this.busy || this.session.busy || this.session.active) { return }
    await this.session.start(this.ctx(), this.folder, new RecordingTask(this.ctx()))
    if (this.session.active) { this.live = true }
    else { this.tab = 0; this.load() }
  }
  private async chooseFiles(): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    try {
      const result = await importDocuments(this.ctx(), this.store, this.folder, undefined, this.shelf.config)
      if (result.failed) { this.session.notify($r('app.string.import_result', String(result.ids.length - result.known), String(result.known), String(result.failed))) }
      else if (result.known && result.ids.length === result.known) {
        this.session.notify(result.known === 1 ? $r('app.string.already_imported') : $r('app.string.all_known', String(result.known)))
      } else if (result.ids.length) {
        this.session.notify(result.known ? $r('app.string.import_some', String(result.ids.length - result.known), String(result.known)) :
          $r('app.string.imported', String(result.ids.length)))
      }
      if (result.ids.length) {
        this.search(''); this.kind = ''; await this.load()
        if (result.ids.length === 1) { this.open(result.ids[0]) }
      }
    } catch (e) { this.session.notify((e as Error).message || $r('app.string.failed')) }
    finally { this.busy = false }
  }
  private list(): Item[] {
    return this.shelf.records.filter(item => (!this.kind || item.kind === this.kind) &&
      (!this.folder || item.folder === this.folder || item.folder.startsWith(this.folder + '/')))
  }
  private async folderChange(method: string, path: string): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    try {
      if (method === 'deleteFolder') {
        this.removed = await this.store.call<FolderGone>(method, { folder: path })
        if (this.folder === path || this.folder.startsWith(path + '/')) { this.folder = '' }
      } else if (method === 'restoreFolder') {
        await this.store.call<boolean>(method, { gone: this.removed }); this.removed = undefined
      } else {
        const result = await this.store.call<string>(method, { value: this.folderName.trim(), folder: path })
        if (path && (this.folder === path || this.folder.startsWith(path + '/'))) { this.folder = result + this.folder.substring(path.length) }
      }
      this.parentFolder = this.renaming = this.folderName = ''
      await this.load()
    } catch (e) { this.session.notify((e as Error).message || $r('app.string.failed')) }
    finally { this.busy = false }
  }
  @Builder
  folderMenu(f: Folder) {
    Menu() {
      if (!f.parent) {
        MenuItem({ content: $r('app.string.subfolder') }).onClick(() => { this.folderName = this.renaming = ''; this.parentFolder = f.path })
      }
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.folderName = f.name; this.renaming = f.path; this.parentFolder = '' })
      MenuItem({ content: $r('app.string.delete_item') }).onClick(() => {
        this.getUIContext().showAlertDialog({ title: f.path, message: $r('app.string.delete_item'),
          primaryButton: { value: $r('app.string.cancel'), action: () => {} },
          secondaryButton: { value: $r('app.string.delete_item'), action: () => this.folderChange('deleteFolder', f.path) } })
      })
    }
  }
  @Builder
  folders() {
    Column({ space: 16 }) {
      Row() {
        pageTitle($r('app.string.manage_folders'))
        action($r('app.string.guide_end'), () => { this.managing = false })
      }.width('100%')
      List() {
        ForEach(this.shelf.folders, (f: Folder) => {
          ListItem() {
            Row({ space: 12 }) {
              Image($r('app.media.ic_folder')).width(20).height(20)
              Text(f.name).layoutWeight(1).fontSize(16).fontColor($r('app.color.ink')).onClick(() => {
                this.folder = f.path; this.managing = false
              })
              caption(String(f.count))
              Button({ type: ButtonType.Circle }) { Image($r('app.media.ic_more')).width(22).height(22) }
                .width(44).height(44).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.more')).bindMenu(this.folderMenu(f))
            }.width('100%').constraintSize({ minHeight: 52 }).padding({ left: f.parent ? 24 : 0 })
          }
        })
        ListItem() {
          Column({ space: 8 }) {
            if (this.parentFolder || this.renaming) { caption(() => this.parentFolder || this.renaming) }
            Row({ space: 8 }) {
              TextInput({ text: this.folderName, placeholder: $r('app.string.folder_name') }).constraintSize({ minHeight: 44 }).layoutWeight(1).onChange(v => { this.folderName = v })
              action(() => this.renaming ? $r('app.string.rename') : $r('app.string.new_folder'), () => this.folderChange(
                this.renaming ? 'renameFolder' : 'newFolder', this.renaming || this.parentFolder), true, () => !!this.folderName.trim())
            }.width('100%')
            if (this.parentFolder || this.renaming) { action($r('app.string.cancel'), () => { this.parentFolder = this.renaming = this.folderName = '' }) }
            if (this.removed) { action($r('app.string.undo'), () => this.folderChange('restoreFolder', '')) }
          }.width('100%').padding({ top: 16 })
        }
      }.layoutWeight(1).width('100%')
    }.width('100%').constraintSize({ maxWidth: 680 }).layoutWeight(1).padding(20).enabled(!this.busy)
  }
  @Builder
  filters() {
    Menu() {
      MenuItem({ content: $r('app.string.manage_folders') }).onClick(() => { this.managing = true })
      MenuItemGroup({ header: $r('app.string.kind') }) {
        ForEach(this.shelf.kinds || [], (item: Kind) => {
          MenuItem({ content: item.name }).selected(item.id === this.kind).onClick(() => { this.kind = this.kind === item.id ? '' : item.id })
        })
      }
      if (this.shelf.folders.length) {
        MenuItemGroup({ header: $r('app.string.folders') }) {
          ForEach(this.shelf.folders, (item: Folder) => {
            MenuItem({ content: item.path }).selected(item.path === this.folder).onClick(() => { this.folder = this.folder === item.path ? '' : item.path })
          })
        }
      }
      if (this.kind || this.folder) {
        MenuItem({ content: $r('app.string.clear_filters') }).onClick(() => { this.kind = this.folder = '' })
      }
    }
  }
  @Builder
  hit(id: string, text: string, spans?: number[][], time?: number, who?: string) {
    Row({ space: 8 }) {
      if (who) { caption(who) }
      if (typeof time === 'number') {
        Text(clock(time)).fontFamily('Geist Mono').fontSize(14).fontColor($r('app.color.accent'))
          .constraintSize({ minHeight: 44 }).onClick(() => this.open(id, time))
      }
    }
    Text() { marked(text, spans) }.fontSize(16).lineHeight(28).fontColor($r('app.color.ink'))
      .constraintSize({ minHeight: 44 }).onClick(() => this.open(id))
  }
  @Builder
  row(item: Item, index: number, firstInMonth: boolean) {
    Column({ space: 8 }) {
      if (!this.shortWindow && !this.query && firstInMonth) {
        Row() { Text(displayDate(item.date, true)).fontSize(18).fontWeight(FontWeight.Bold).maxFontScale(1.6).fontColor($r('app.color.ink')) }.margin({ top: index ? 24 : 8, bottom: 8 })
      }
      Row({ space: 8 }) {
        Column({ space: 8 }) {
          Text() { marked(item.title, item.hit?.notes?.find(n => n.field === 'title' && n.text === item.title)?.spans) }
            .fontSize(16).fontWeight(FontWeight.Medium).lineHeight(24).fontColor($r('app.color.ink'))
          if (item.silent_sample) { Text($r('app.string.silent_sample')).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.dim')) }
          Text([displayDate(item.date), clock(item.duration), this.shelf.kinds?.find(k => k.id === item.kind)?.name || ''].filter(t => !!t).join('   '))
            .fontSize(14).maxFontScale(1.5).fontFeature('"tnum" 1').lineHeight(20).fontColor($r('app.color.dim'))
          if (this.transcriptions.revision >= 0 && this.transcriptions.isActive(item.id)) {
            Row({ space: 6 }) {
              LoadingProgress().width(14).height(14).color($r('app.color.accent'))
              Text($r('app.string.transcribing')).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.accent'))
              if (this.transcriptions.progressOf(item.id) >= 0) {
                Text(String(this.transcriptions.progressOf(item.id)) + '%').fontSize(14).maxFontScale(1.5).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
              }
            }
          }
          if (item.summary && !this.query && !this.shortWindow) {
            Text(item.summary).fontSize(14).maxFontScale(2).lineHeight(22).maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.dim'))
          }
        }.layoutWeight(1).alignItems(HorizontalAlign.Start)
        Image($r('app.media.ic_chevronright')).width(18).height(18).supportSvg2(true).colorFilter($r('app.color.dim'))
      }.width('100%').onClick(() => this.open(item.id))
      ForEach((item.hit?.notes || []).filter(n => n.field !== 'title' || n.text !== item.title), (note: Point) => { this.hit(item.id, note.text, note.spans, note.t, this.ctx().resourceManager.getStringSync($r('app.string.notes').id)) })
      ForEach(item.hit?.lines || [], (line: Hit) => { this.hit(item.id, line.text, line.spans, line.start, line.who) })
      if ((item.hit?.total || 0) > (item.hit?.lines.length || 0) || (item.hit?.note_total || 0) > (item.hit?.notes?.length || 0)) {
        action($r('app.string.more_hits'), () => this.moreHits(item), false, () => !this.paging)
      }
    }.alignItems(HorizontalAlign.Start).width('100%').padding({ top: this.shortWindow ? 6 : 12, bottom: this.shortWindow ? 6 : 12 })
  }
  private grouped(): LibraryRow[] {
    const items = this.list()
    return items.map((item: Item, i: number): LibraryRow => {
      return { item: item, firstInMonth: !i || item.date.substring(0, 7) !== items[i - 1].date.substring(0, 7) }
    })
  }
  @Builder
  rows() {
    // Read state inside ForEach. A by-value builder argument retains the old
    // rows when a search returns the same recording with different hits.
    List({ initialIndex: Math.min(this.firstRecording, this.list().length - 1) }) {
      ForEach(this.grouped(), (row: LibraryRow, i: number) => {
        ListItem() { this.row(row.item, i, row.firstInMonth) }
      }, (row: LibraryRow, i: number) => i + ':' + JSON.stringify(row))
    }.layoutWeight(1).width('100%').maintainVisibleContentPosition(true)
      .onScrollIndex((first: number) => { if (first >= 0) { this.firstRecording = first } })
  }
  @Builder
  home() {
    Row() {
      if (this.shortWindow) {
        if (this.showSearch || this.query) {
          Search({ value: this.query, placeholder: $r('app.string.search_recordings') }).height(44).layoutWeight(1)
            .fontColor($r('app.color.ink')).onChange(v => { this.search(v) })
          touchIcon($r('app.media.ic_x'), $r('app.string.close'), () => { this.showSearch = false; this.search('') })
        } else {
          Blank()
          touchIcon($r('app.media.ic_search'), $r('app.string.search'), () => { this.showSearch = true })
        }
      } else { pageTitle($r('app.string.recordings_tab')) }
      Button({ type: ButtonType.Circle }) { Image($r('app.media.ic_add')).width(20).height(20) }
        .width(44).height(44).backgroundColor(Color.Transparent).accessibilityText($r('app.string.import_file')).onClick(() => this.chooseFiles())
      if (!this.shortWindow || this.shelf.records.length || this.kind || this.folder) {
        Button({ type: ButtonType.Circle }) {
          Image($r('app.media.ic_filter')).width(20).height(20).supportSvg2(true).colorFilter(this.kind || this.folder ? $r('app.color.accent') : $r('app.color.ink'))
        }.width(44).height(44).backgroundColor(Color.Transparent).accessibilityText($r('app.string.filter_recordings')).bindMenu(this.filters)
      }
      Button({ type: ButtonType.Circle }) { Avatar({ name: this.shelf.config.owner || '', diameter: 32 }) }
        .width(44).height(44).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.settings')).onClick(() => this.preferences())
    }.width('100%')
    if (!this.shortWindow && (this.shelf.records.length || this.query || this.kind || this.folder)) {
      Search({ value: this.query, placeholder: $r('app.string.search_recordings') }).height(44).width('100%')
        .fontColor($r('app.color.ink')).onChange(v => { this.search(v) })
    }
    if (this.shelf.pending.length && !this.session.active && !this.session.busy) {
      action($r('app.string.recover'), async () => {
        try { this.open(await this.store.call<string>('finish', { value: this.shelf.pending[0] })) }
        catch (_) { this.session.notify($r('app.string.failed')) }
      })
    }
    if (this.session.message) { signal(this.session.message, 'error') }
    if (this.query.trim()) {
      Row({ space: 12 }) {
        if (this.finding) { LoadingProgress().width(28).height(28) }
        else { action(() => this.recalled ? $r('app.string.stop_find') : $r('app.string.find_ai'), () => this.find()) }
        Column() { destination((this.shelf.config.ask || this.shelf.config.llm).privacy) }.layoutWeight(1)
      }.width('100%')
    }
    if (this.recalled?.length) {
      List({ space: 20, initialIndex: Math.min(this.firstResult, this.recalled.length - 1) }) {
        ForEach(this.recalled, (rec: Recalled) => {
          ListItem() {
            Column({ space: 8 }) {
              Text(rec.title).fontSize(16).fontColor($r('app.color.ink')).fontWeight(FontWeight.Medium)
                .constraintSize({ minHeight: 44 }).onClick(() => this.open(rec.id))
              if (rec.silent_sample) { caption($r('app.string.silent_sample')) }
              if (rec.why) { caption(rec.why) }
              ForEach(rec.lines || [], (l: Hit) => { this.hit(rec.id, l.text, l.spans, l.start, l.who) })
            }.width('100%').alignItems(HorizontalAlign.Start)
          }
        })
      }.width('100%').layoutWeight(1).maintainVisibleContentPosition(true)
        .onScrollIndex((first: number) => { if (first >= 0) { this.firstResult = first } })
    } else if (!this.recalled && this.list().length) {
      this.rows()
    } else {
      Column({ space: 16 }) {
        Image($r('app.media.ic_playlist')).width(44).height(44).supportSvg2(true).colorFilter($r('app.color.dim'))
        Text(this.query ? $r('app.string.no_result', this.query) : this.kind || this.folder ? $r('app.string.no_match') : $r('app.string.empty'))
          .fontSize(18).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Center)
    }
  }
  @Builder
  record(inTabs: boolean = false) {
    if (this.session.active) {
      Row({ space: 4 }) {
        Button({ type: ButtonType.Capsule }) {
          Row({ space: 4 }) {
            Circle().width(8).height(8).fill(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
            Text(clock(this.session.elapsed)).fontFamily('Geist Mono').maxFontScale(1.2).fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.ink'))
          }
        }.height(44).padding(4).backgroundColor(Color.Transparent).layoutWeight(1).onClick(() => { this.live = true })
        Button({ type: ButtonType.Circle }) {
          Image(this.session.paused ? $r('app.media.ic_play_solid') : $r('app.media.ic_pause_solid')).width(16).height(16)
            .supportSvg2(true).colorFilter($r('app.color.accent'))
        }.width(44).height(44).padding(0).backgroundColor(Color.Transparent).onClick(() => this.session.pause())
          .accessibilityText(this.session.paused ? $r('app.string.resume') : $r('app.string.pause')).enabled(!this.session.busy)
        Button({ type: ButtonType.Circle }) { Row().width(16).height(16).borderRadius(4).backgroundColor(Color.White) }
          .width(44).height(44).padding(0).backgroundColor('#0071E3').accessibilityText($r('app.string.finish'))
          .enabled(!this.session.busy).onClick(() => this.session.finish())
      }.height(48).width('100%').padding({ left: 4, right: 4 })
    } else if (inTabs) {
      Button({ type: ButtonType.Circle }) { Image($r('app.media.ic_microphone_inverse')).width(24).height(24) }
        .width(52).height(52).padding(0).backgroundColor('#0071E3').accessibilityText($r('app.string.record'))
        .enabled(this.ready && !this.busy && !this.session.busy).onClick(() => this.start())
    } else {
      Button({ type: ButtonType.Capsule }) {
        Row({ space: 4 }) {
          Image($r('app.media.ic_microphone_inverse')).width(18).height(18)
          Text($r('app.string.record')).fontSize(16).maxFontScale(1.5).fontWeight(FontWeight.Medium).maxLines(1).fontColor(Color.White).flexShrink(1)
        }
      }.constraintSize({ minHeight: 48 }).width('100%').padding({ left: 8, right: 8, top: 8, bottom: 8 }).backgroundColor('#0071E3')
        .enabled(this.ready && !this.busy && !this.session.busy).onClick(() => this.start())
    }
  }
  @Builder
  sideItem(index: number, label: Resource, image: Resource) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Image(image).width(20).height(20)
        Text(label).fontSize(16).maxFontScale(1.5).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink')).layoutWeight(1)
        if (index === 1 && this.shelf.mine) { caption(() => String(this.shelf.mine)) }
      }.width('100%')
    }.constraintSize({ minHeight: 48 }).padding({ top: 8, bottom: 8 }).borderRadius(12).width('100%').backgroundColor(this.tab === index ? $r('app.color.hover') : Color.Transparent)
      .onClick(() => this.select(index))
  }
  private select(index: number): void {
    this.tab = index
    if (index && this.query) { this.search('') }
  }
  @Builder
  page(index: number) {
    Column({ space: this.shortWindow ? 4 : 16 }) {
      if (this.error) { signal(this.error, 'error') }
      if (index === 0) { this.home() }
      else if (index === 1) {
        Todos({ mobile: true, tasks: this.shelf.todos, mine: this.shelf.mine || 0, owner: this.shelf.config.owner || '', store: this.store,
          reload: () => this.load(), open: (id: string, time: number) => this.open(id, time) })
      } else if (index === 2) {
        Row() { pageTitle($r('app.string.ask')) }.width('100%')
        Questions({ mobile: true, store: this.store, chat: this.chat, model: this.shelf.config.ask || this.shelf.config.llm, empty: !this.shelf.records.length,
          settings: () => this.preferences(true), open: (id: string, time: number) => this.open(id, time) })
      } else {
        Voices({ mobile: true, pageBack: this.voicesBack, store: this.store, records: this.shelf.records, reload: () => this.load(), open: (id: string) => this.open(id) })
      }
    }.width('100%').constraintSize({ maxWidth: 840 }).height('100%').alignItems(HorizontalAlign.Start)
      .padding({ top: this.shortWindow ? 0 : 16, left: this.compact ? 20 : 32, right: this.compact ? 20 : 32, bottom: this.side ? 20 : this.session.active && this.compact ? 152 : this.shortWindow ? 72 : 88 })
  }
  @Builder
  navigation() {
    // Keep a single mounted content tree when changing between floating tabs
    // and the sidebar. The system can reflow lists without losing text input.
    SideBarContainer(SideBarContainerType.Embed) {
      Column({ space: 8 }) {
        this.record()
        this.sideItem(0, $r('app.string.recordings_tab'), $r('app.media.ic_playlist'))
        this.sideItem(1, $r('app.string.todos'), $r('app.media.ic_checklist'))
        this.sideItem(2, $r('app.string.ask'), $r('app.media.ic_chatrounddots'))
        this.sideItem(3, $r('app.string.voices'), $r('app.media.ic_soundwave'))
      }.width('100%').height('100%').padding({ left: 16, right: 16, top: 24 }).backgroundColor($r('app.color.fill'))
      Stack({ alignContent: Alignment.Bottom }) {
        if (this.tab === 0) { this.page(0) }
        else if (this.tab === 1) { this.page(1) }
        else if (this.tab === 2) { this.page(2) }
        else { this.page(3) }
        if (!this.side) {
          HdsTabs({ barPosition: BarPosition.End, index: this.tab, controller: this.tabs }) {
            TabContent() {}.tabBar(BottomTabBarStyle.of($r('app.media.ic_playlist'), $r('app.string.recordings_tab')))
            TabContent() {}.tabBar(BottomTabBarStyle.of($r('app.media.ic_checklist'), $r('app.string.todos')))
            TabContent() {}.tabBar(BottomTabBarStyle.of($r('app.media.ic_chatrounddots'), $r('app.string.ask')))
            TabContent() {}.tabBar(BottomTabBarStyle.of($r('app.media.ic_soundwave'), $r('app.string.voices')))
          }.barOverlap(true).barFloatingStyle({
            systemMaterialEffect: { materialType: hdsMaterial.MaterialType.IMMERSIVE },
            miniBar: { miniBarBuilder: () => { this.record(true) }, enableMiniBarBackground: this.session.active,
              barLayoutMode: this.session.active ? HdsBarLayoutMode.VERTICAL : HdsBarLayoutMode.HORIZONTAL,
              miniBarStyle: HdsBarStyle.COLLAPSE } })
            .scrollable(false).onChange(i => this.select(i)).height(this.session.active ? 152 : 76).width(this.compact || this.session.active ? '100%' : 416)
        }
      }.height('100%').width('100%')
    }.sideBarWidth(232).minSideBarWidth(208).maxSideBarWidth(280).minContentWidth(0).showControlButton(false)
      .showSideBar(this.side).autoHide(false).width('100%').layoutWeight(1)
  }
  build() {
    Column() {
      if (this.session.active && !this.session.paused && this.session.foregroundOnly) {
        signal($r('app.string.foreground_only'), 'info')
      }
      if (this.session.active && this.session.remaining > 0) {
        Row({ space: 8 }) {
          Text($r('app.string.silence_stop', String(this.session.remaining))).fontSize(14).fontColor($r('app.color.ink')).layoutWeight(1)
          action($r('app.string.keep_recording'), () => this.session.keepRecording(), true)
        }.padding(12).width('100%')
      }
      if (!this.ready) {
        if (this.error) { signal(this.error, 'error') } else { LoadingProgress().width(32).height(32) }
      } else if (this.guide && !this.settings) { this.welcome() }
      else if (this.live) {
        if (this.session.saving) { caption($r('app.string.saving')) }
        else { Meeting({ mobile: true, session: this.session, book: this.session.book, model: this.shelf.config.liveModel || '',
          back: () => { this.live = false }, settings: () => { this.live = false; this.preferences(true) } }).layoutWeight(1) }
      } else if (this.settings || this.detail) {
        if (this.settings) {
          Settings({ mobile: true, store: this.store, updates: this.updates, downloads: this.downloads, models: this.models, config: this.shelf.config,
            restartGuide: () => this.restartGuide(), pageBack: this.settingsBack, setup: this.setup, close: () => { this.settings = false }, recording: this.session.active,
            saved: (next: Models) => this.settingsSaved(next) }).layoutWeight(1)
        } else {
          // Stopping from another recording's player replaces it, including its AVPlayer.
          ForEach([this.detail], (id: string) => {
            Recording({ mobile: true, pageBack: this.recordingBack, store: this.store, transcriptions: this.transcriptions, recID: id, config: this.shelf.config, tags: this.shelf.tags || [],
              kinds: this.shelf.kinds || [], folders: this.shelf.folders, initialTime: this.seek, autoTranscribe: this.autoTranscribe,
              back: () => this.back(), settings: () => this.preferences(true), openPacks: () => this.preferences(true, 'packs') }).layoutWeight(1)
          }, (id: string) => id)
        }
        if (this.session.active) { Row() { this.record() }.width(244).height(56) }
      } else if (this.managing) { this.folders() }
      else { this.navigation() }
    }.width('100%').height('100%').backgroundColor($r('app.color.page')).justifyContent(FlexAlign.Center)
      .onAreaChange((_, area) => { this.side = Number(area.width) >= 840; this.compact = Number(area.width) < 600; this.shortWindow = Number(area.height) < 480 })
  }
}

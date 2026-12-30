import { Frame, GuideTargets } from '../Guide'
import { Avatar, Facets, hue, symbol } from '../Looks'
import { Portrait } from '../Store'
import { language } from '../Theme'
import { common } from '@kit.AbilityKit'
import { Store, Shelf, Folder, Item, Results, Recalled, Hit, Point, FolderGone, Models, displayDate, clock } from '../Store'
import { RecordingSession, RecordingControls, LiveCard, RecordButton } from '../Recorder'
import { Conversation, Questions } from '../Questions'
import { Voices } from '../Voices'
import { Kind, Tag } from '../Store'
import { Meeting } from '../Meeting'
import { Recording } from '../Recording'
import { Settings } from '../Settings'
import { Todos } from '../Todos'
import { fileIo as fs } from '@kit.CoreFileKit'
import { Updates } from '../Updates'
import { PackDownloads, Transcriptions } from '../Transfers'
import { marked, destination, signal, action, heading, caption, icon } from '../Controls'
import { droppedFiles, importDocuments } from '../Documents'

interface Guide { show: boolean; sample: string }

@Entry
@Component
struct Index {
  @Provide people: Portrait[] = []
  @State profile: string = ''
  @Provide targets: GuideTargets = new GuideTargets()
  @State @Watch('positionGuide') step: number = -1
  @State frame?: Frame = undefined
  @State guideX: number = 0
  @State guideY: number = 0
  private guideHeight: number = 104
  private areaWidth: number = 0
  private areaHeight: number = 0
  private guideHere(): boolean {
    if (this.step >= 6) { return this.page === 'settings' }
    if (this.step >= 2 && this.step <= 4) { return this.page === 'detail' && this.selected === this.sample }
    return this.page === 'library' && !this.folder && !this.query && !this.adding
  }
  private positionGuide(): void {
    if (this.step < 0) {
      if (this.frame) { this.frame = undefined }
      return
    }
    const box = this.guideHere() ? this.targets.frame(this.step) : undefined
    this.frame = box
    const w = 280
    const h = this.guideHeight
    let x = this.areaWidth - w - 24
    let y = this.areaHeight - h - 24
    if (box) {
      const above = (this.step === 6 || this.step === 7) && box.y > h + 12
      const beside = this.step === 4 || this.step === 5
      x = box.x + (this.step === 0 ? (box.w - w) / 2 : this.step >= 6 ? box.w - w : 0)
      if (beside) { x = box.x + box.w + 16 }
      y = beside ? box.y : above ? box.y - h - 12 : box.y + box.h + 12
      if (!beside && y + h + 8 > this.areaHeight && box.y > h + 16) { y = box.y - h - 12 }
    }
    this.guideX = Math.max(12, Math.min(this.areaWidth - w - 12, x))
    this.guideY = Math.max(12, Math.min(this.areaHeight - h - 12, y))
  }
  @State sample: string = ''
  @State guideBusy: boolean = false
  private store: Store = new Store()
  @State updates: Updates = new Updates(this.store)
  @State downloads: PackDownloads = new PackDownloads(this.store)
  @State transcriptions: Transcriptions = new Transcriptions(this.store)
  @State conversation: Conversation = new Conversation()
  @State session: RecordingSession = new RecordingSession(this.store)
  @State kind: string = ''
  @State paging: boolean = false
  @State tag: string = ''
  @State renaming: boolean = false
  @State modelSettings: boolean = false
  @State modelSetup: string = ''
  @State autoTranscribe: boolean = false
  @State compact: boolean = false
  @State narrow: boolean = false
  @State collapsed: string[] = []
  @State gone?: FolderGone = undefined
  @State finding: boolean = false
  @State results?: Recalled[] = undefined
  private findRequest: number = 0
  @State @Watch('positionGuide') adding: boolean = false
  @State checked: string[] = []
  @State parent: string = ''
  @State previousPage: string = 'library'
  @State seek: number = -1
  private searchTimer: number = -1
  private reading: number = 0
  @State shelf: Shelf = { records: [], folders: [], todos: [], pending: [], config: { asr: { url: '', model: '' }, llm: { url: '', model: '' } } }
  @State @Watch('positionGuide') page: string = 'library'
  @State @Watch('positionGuide') folder: string = ''
  @State @Watch('positionGuide') query: string = ''
  @State @Watch('positionGuide') selected: string = ''
  @State busy: boolean = false
  @State locked: boolean = false
  @State error: ResourceStr = ''
  @State creating: boolean = false
  @State name: string = ''
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  aboutToAppear(): void {
    this.store.home = this.ctx().filesDir + '/ActaViva'
    this.targets.changed = (id: number) => { if (id === this.step || id === 9) { this.positionGuide() } }
    this.session.restore()
    this.session.notify = (text: ResourceStr) => { this.getUIContext().getPromptAction().showToast({ message: text }) }
    this.updates.notify = this.session.notify
    this.downloads.onChanged = (next: Models) => this.savedModels(next)
    this.transcriptions.onNotify = this.session.notify
    this.transcriptions.onFinished = () => { this.load() }
    try { this.collapsed = JSON.parse(fs.readTextSync(this.store.home + '/collapsed-folders.json')) as string[] } catch (_) {}
    this.session.done = (id: string) => {
      if (this.page === 'live') { this.go('library', this.folder) }
      if (id) {
        this.session.notify($r('app.string.record_saved'))
        if (this.shelf.config.tinySelected) {
          this.autoTranscribe = !!this.shelf.config.tinyReady
          this.open(id)
        }
      }
      this.load()
    }
    this.getUIContext().getFont().registerFont({ familyName: 'Geist', familySrc: $rawfile('Geist.ttf') })
    this.begin()
  }
  private async begin(): Promise<void> {
    try {
      const guide = await this.store.call<Guide>('guide')
      this.sample = guide.sample
      if (guide.show) { this.step = this.sample ? 1 : 0 }
    } catch (_) { this.session.notify($r('app.string.failed')) }
    this.updates.start()
    await this.load()
  }
  private async restartGuide(): Promise<void> {
    if (this.guideBusy || this.locked) { return }
    this.guideBusy = true
    try {
      const guide = await this.store.call<Guide>('guide', { enabled: true })
      this.sample = guide.sample
      this.go('library')
      this.step = this.sample ? 1 : 0
    } catch (_) { this.session.notify($r('app.string.failed')) }
    finally { this.guideBusy = false }
  }
  private async chooseSample(include: boolean): Promise<void> {
    if (this.guideBusy) { return }
    this.guideBusy = true
    try {
      if (!include) {
        await this.store.call<boolean>('endGuide')
        this.step = 5
        this.go('library')
        return
      }
      this.sample = await this.store.call<string>('addSample')
      await this.load()
      this.go('library')
      this.step = 1
    } catch (_) { this.session.notify(include ? $r('app.string.sample_error') : $r('app.string.failed')); this.step = 5 }
    finally { this.guideBusy = false }
  }
  private async endGuide(enabled?: boolean): Promise<void> {
    if (this.guideBusy) { return }
    this.guideBusy = true
    try {
      if (enabled !== undefined) {
        await this.updates.save(enabled)
        if (!this.updates.answered) { return }
      }
      await this.store.call<boolean>('endGuide')
      if (this.step === 8) { this.go('library') }
      this.step = -1
    } catch (_) { this.session.notify($r('app.string.failed')) }
    finally { this.guideBusy = false }
  }
  private resumeGuide(): void {
    if (this.step === 6 || this.step === 7) { this.models() }
    else if (this.step === 8) { this.go('settings') }
    else if (this.step >= 2 && this.step <= 4) { this.open(this.sample) }
    else { this.go('library') }
  }
  private advance(): void {
    if (this.step === 8) { this.endGuide(); return }
    this.step++
    if (this.step === 2 && !this.shelf.records.find(r => r.id === this.sample)?.audio) { this.step++ }
    if (this.step <= 4 && this.page !== 'detail') { this.open(this.sample) }
    if (this.step === 5) { this.go('library') }
    if (this.step === 6 || this.step === 7) { this.models() }
    if (this.step === 8) { this.go('settings') }
  }
  private guideText(): Resource {
    if (this.step === 6 && this.shelf.config.tinySelected) {
      return this.shelf.config.tinyHasPacks ? $r('app.string.tiny_asr') : $r('app.string.guide_tiny_packs')
    }
    return [$r('app.string.sample_question'), $r('app.string.guide_sample'), $r('app.string.guide_play'),
      $r('app.string.guide_name'), $r('app.string.guide_task'), $r('app.string.guide_record'),
      $r('app.string.local_asr'), $r('app.string.guide_ai'), $r('app.string.update_question')][this.step]
  }
  @Builder
  guideButton(label: Resource | (() => Resource), primary: boolean, click: () => void) {
    Button(typeof label === 'function' ? label() : label, { type: ButtonType.Normal }).constraintSize({ minHeight: 32 }).borderRadius(8).fontSize(14).maxFontScale(1.4)
      .padding({ left: 12, right: 12, top: 6, bottom: 6 }).fontColor(primary ? Color.White : $r('app.color.ink'))
      .backgroundColor(primary ? '#0071E3' : $r('app.color.fill')).onClick(click)
  }
  @Builder
  guide() {
    if (this.step > 0 && this.frame) {
      Row().width(this.frame!.w + 8).height(this.frame!.h + 8).borderRadius(12)
        .border({ width: 2, color: $r('app.color.accent') }).hitTestBehavior(HitTestMode.None)
        .position({ x: this.frame!.x - 4, y: this.frame!.y - 4 })
    }
    Column({ space: 12 }) {
      Text(this.guideText()).fontSize(16).lineHeight(24).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
      if (this.step === 6 && this.guideHere() && this.shelf.config.tinySelected && !this.shelf.config.tinyHasPacks) {
        this.guideButton($r('app.string.download_packs'), false, () => { this.endGuide(); this.openPacks() })
      }
      Row({ space: 8 }) {
        if (this.step > 0) {
          Text(this.sample ? this.step + ' / 8' : (this.step - 4) + ' / 4').fontSize(14).fontColor($r('app.color.dim'))
        }
        Blank()
        if (this.step === 0) {
          this.guideButton($r('app.string.sample_decline'), false, () => this.chooseSample(false))
          this.guideButton($r('app.string.sample_import'), true, () => this.chooseSample(true))
        } else if (!this.guideHere()) {
          this.guideButton($r('app.string.guide_skip'), false, () => this.endGuide())
          this.guideButton($r('app.string.resume'), true, () => this.resumeGuide())
        } else if (this.step === 8 && !this.updates.answered) {
          this.guideButton($r('app.string.updates_off'), false, () => this.endGuide(false))
          this.guideButton($r('app.string.updates_on'), true, () => this.endGuide(true))
        } else {
          if (this.step < 8) { this.guideButton($r('app.string.guide_skip'), false, () => this.endGuide()) }
          this.guideButton(() => this.step === 1 ? $r('app.string.open_record') : this.step === 8 ? $r('app.string.guide_end') : $r('app.string.guide_next'), true, () => this.advance())
        }
      }.width('100%')
    }.alignItems(HorizontalAlign.Start).width(280).padding(16).borderRadius(16).backgroundColor($r('app.color.page'))
      .shadow(ShadowStyle.OUTER_DEFAULT_MD).position({ x: this.guideX, y: this.guideY })
      .onAreaChange((_old: Area, area: Area) => {
        if (this.guideHeight !== Number(area.height)) { this.guideHeight = Number(area.height); this.positionGuide() }
      })
      .enabled(!this.guideBusy && !this.busy && !this.locked && (this.step !== 8 || this.updates.ready))
      .keyboardShortcut(FunctionKey.ESC, [], () => this.endGuide())
  }
  aboutToDisappear(): void {
    clearTimeout(this.searchTimer)
    this.downloads.close()
    this.transcriptions.close()
    this.updates.close()
    this.session.close()
  }
  private async load(): Promise<void> {
    const request = ++this.reading
    try {
      const data = await this.store.call<Shelf>('open', { value: this.query })
      if (request === this.reading) {
        this.shelf = data
        this.people = data.people || []
        this.session.syncConfig(data.config)
        this.session.silence = data.silence
        this.store.liveNotesModel = data.config.liveNotesModel || ''
      }
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
  }
  private go(page: string, folder: string = ''): void {
    this.error = ''
    this.creating = false
    this.renaming = false
    this.adding = false
    clearTimeout(this.searchTimer)
    this.reading++
    if (page !== 'detail' && !(page === 'library' && this.page === 'detail' && this.previousPage === 'library' && this.folder === folder)) {
      this.kind = this.tag = this.query = ''
      this.resetFind()
    }
    if (page === 'library') { this.folder = folder }
    this.profile = ''
    this.modelSettings = false
    this.modelSetup = ''
    if (page !== 'detail') { this.autoTranscribe = false }
    this.page = page
    if (page === 'library' || page === 'ask' || page === 'todos' || page === 'settings' || page === 'voices') { this.load() }
  }
  private resetFind(): void {
    this.findRequest++
    this.finding = false
    this.results = undefined
  }
  private async find(): Promise<void> {
    const model = this.shelf.config.ask || this.shelf.config.llm
    if (!model.consent) { this.models(); return }
    const request = ++this.findRequest
    this.finding = true
    this.error = ''
    try {
      const result = await this.store.call<Results>('find', { value: this.query.trim() })
      if (request === this.findRequest) { this.results = result.recordings || [] }
    } catch (e) { if (request === this.findRequest) { this.error = (e as Error).message || $r('app.string.failed') } }
    finally { if (request === this.findRequest) { this.finding = false } }
  }
  private models(): void { this.go('settings'); this.modelSettings = true }
  private openPacks(): void { this.go('settings'); this.modelSettings = true; this.modelSetup = 'packs' }
  private savedModels(next: Models): void {
    const old = this.shelf.config.ask || this.shelf.config.llm
    const current = next.ask || next.llm
    if (old.url !== current.url || old.model !== current.model || old.destinations !== current.destinations) {
      this.conversation = new Conversation()
    }
    this.reading++
    this.shelf.config = next
    this.session.syncConfig(next)
    this.store.liveNotesModel = next.liveNotesModel || ''
    this.load()
  }
  private showRecording(): void {
    this.go(this.session.preview ? 'live' : 'library', this.folder)
  }
  private startRecording(): void {
    if (this.busy || this.locked || this.session.busy || this.session.active) { return }
    this.session.start(this.ctx(), this.folder).then(() => {
      if (this.session.active) { this.showRecording() }
      else if (this.session.message) { this.session.notify(this.session.message) }
    })
  }
  private open(id: string, time: number = -1): void {
    this.previousPage = this.page
    this.seek = time
    this.selected = id
    this.go('detail')
  }
  private async perform(fn: () => Promise<void>): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.error = ''
    try { await fn() }
    catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false; await this.load() }
  }
  private addFolder(): void {
    if (!this.name.trim()) { this.creating = false; return }
    this.perform(async () => {
      const path = await this.store.call<string>('newFolder', { folder: this.parent, value: this.name })
      this.go('library', path)
    })
  }
  private choose(files?: string[]): void {
    this.perform(async () => {
      const result = await importDocuments(this.ctx(), this.store, this.page === 'library' ? this.folder : '', files)
      const added = result.ids.length - result.known
      if (result.failed) {
        this.session.notify($r('app.string.import_result', String(added), String(result.known), String(result.failed)))
      } else if (!added && result.known) {
        this.session.notify(result.known === 1 ? $r('app.string.already_imported') : $r('app.string.all_known', String(result.known)))
        if (result.known === 1 && this.page === 'library') { this.open(result.ids[0]) }
      } else if (added) {
        this.session.notify(result.known ? $r('app.string.import_some', String(added), String(result.known)) : $r('app.string.imported', String(added)))
      }
    })
  }
  private toggleFolder(path: string): void {
    this.collapsed = this.collapsed.includes(path) ? this.collapsed.filter(f => f !== path) : this.collapsed.concat([path])
    try {
      const f = fs.openSync(this.store.home + '/collapsed-folders.json', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      try { fs.writeSync(f.fd, JSON.stringify(this.collapsed)) } finally { fs.closeSync(f) }
    } catch (_) { this.error = $r('app.string.failed') }
  }
  private section(): string { return this.page === 'detail' ? this.previousPage : this.page }
  private inFolder(): Item[] {
    return this.shelf.records.filter(item => !this.folder || item.folder === this.folder || item.folder.startsWith(this.folder + '/'))
  }
  private list(): Item[] {
    return this.inFolder().filter(item =>
      (!this.kind || item.kind === this.kind) && (!this.tag || item.tags.includes(this.tag)))
  }
  @Builder
  navItem(symbol: Resource, title: ResourceStr | (() => ResourceStr), selected: () => boolean, click: () => void, indent: boolean = false,
    count: () => number = () => -1, badge: () => boolean = () => false, guide: number = -1) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Image(symbol).width(18).height(18).margin({ left: 3, right: 3 })
        Text(typeof title === 'function' ? title() : title).fontFamily('Geist').fontSize(14).fontWeight(selected() ? FontWeight.Medium : FontWeight.Normal)
          .fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).layoutWeight(1)
        if (badge()) {
          Circle().width(8).height(8).fill($r('app.color.error')).accessibilityText($r('app.string.update_available'))
        }
        if (count() > 0) { Text(String(count())).fontSize(14).fontColor($r('app.color.dim')) }
      }.width('100%').padding({ left: indent ? 32 : 12, right: 12 })
    }.width('100%').height(this.compact ? 32 : 40).padding(0).borderRadius(12).onClick(click)
      .backgroundColor(selected() ? $r('app.color.selected') : Color.Transparent)
      .onAreaChange((_, area: Area) => this.targets.set(guide, area))
  }
  @Builder
  sidebar() {
    Column({ space: 4 }) {
      Row({ space: 8 }) {
        Image($r('app.media.app_icon')).width(28).height(28).borderRadius(8)
        heading('ActaViva')
      }.width('100%').padding({ left: 8, bottom: this.compact ? 8 : 20 })
      Row() {
        RecordButton({ session: this.session, start: () => this.startRecording(), show: () => this.showRecording() })
      }.width('100%').margin({ bottom: this.compact ? 8 : 16 })
        .onAreaChange((_, area: Area) => this.targets.set(5, area))
      this.navItem($r('app.media.ic_playlist'), $r('app.string.library'),
        () => this.section() === 'library' && !this.folder,
        () => this.go('library'))
      this.navItem($r('app.media.ic_chatrounddots'), $r('app.string.ask'), () => this.section() === 'ask', () => this.go('ask'))
      this.navItem($r('app.media.ic_checklist'), $r('app.string.todos'), () => this.section() === 'todos', () => this.go('todos'), false,
        () => this.shelf.mine || 0, () => false, 4)
      this.navItem($r('app.media.ic_soundwave'), $r('app.string.voices'), () => this.section() === 'voices', () => this.go('voices'))
      this.navItem($r('app.media.ic_settings2'), $r('app.string.settings'), () => this.page === 'settings', () => this.go('settings'),
        false, () => -1, () => this.updates.enabled && this.updates.result?.state === 'available')
      Row() {
        caption($r('app.string.folders'))
        Blank()
        icon($r('app.media.ic_add'), $r('app.string.new_folder'), () => { this.parent = ''; this.name = ''; this.creating = !this.creating })
      }.width('100%').padding({ left: 12 }).margin({ top: this.compact ? 4 : 20 })
      if (this.creating) {
        Row({ space: 4 }) {
          TextInput({ text: this.name, placeholder: this.parent ? this.parent + '/' : $r('app.string.folder_name') })
            .fontSize(14).layoutWeight(1).height(36).borderRadius(8).backgroundColor($r('app.color.page')).fontColor($r('app.color.ink'))
            .onChange(v => { this.name = v }).onSubmit(() => this.addFolder()).defaultFocus(true)
          icon($r('app.media.ic_checkcircle'), $r('app.string.save'), () => this.addFolder())
        }.width('100%')
      }
      List({ space: 4 }) {
        ForEach(this.shelf.folders.filter(f => !f.parent || !this.collapsed.includes(f.parent)), (folder: Folder) => {
          ListItem() {
            Row() {
              Column() {
                this.navItem($r('app.media.ic_folder'), folder.name, () => this.folder === folder.path && this.section() === 'library',
                  () => this.go('library', folder.path), !!folder.parent, () => folder.count)
              }.layoutWeight(1)
              if (this.shelf.folders.some(f => f.parent === folder.path)) {
                if (this.collapsed.includes(folder.path)) {
                  icon($r('app.media.ic_chevronright'), $r('app.string.folders'), () => this.toggleFolder(folder.path))
                } else {
                  icon($r('app.media.ic_chevrondown'), $r('app.string.folders'), () => this.toggleFolder(folder.path))
                }
              }
            }.width('100%').bindContextMenu(this.folderMenu(folder.path), ResponseType.RightClick)
          }
        }, (folder: Folder) => folder.path + ':' + folder.count)
      }.layoutWeight(1).width('100%')
      if (!this.shelf.config.llm.url) {
        Row() { signal($r('app.string.no_model'), 'info') }
          .width('100%').padding({ left: 12, bottom: 8 }).onClick(() => this.models())
      }
      Row({ space: 12 }) {
        Avatar({ name: this.shelf.config.owner || '', diameter: 32 })
        Text(this.shelf.config.owner || $r('app.string.myself')).fontSize(14).fontColor($r('app.color.ink')).maxLines(1).layoutWeight(1)
      }.height(44).width('100%').padding({ left: 8 }).onClick(() => { this.go('voices'); this.profile = this.shelf.config.owner || '' })
    }.width(240).height('100%').padding({ top: this.compact ? 12 : 28, left: 16, right: 16, bottom: this.compact ? 8 : 16 }).backgroundColor($r('app.color.fill'))
      .enabled(!this.locked && !this.busy && !this.session.busy)
  }
  @Builder
  filters() {
    Menu() {
      ForEach(this.shelf.tags || [], (t: Tag) => {
        MenuItem({ content: t.name, labelInfo: String(t.count) }).selected(this.tag === t.name).onClick(() => { this.tag = this.tag === t.name ? '' : t.name })
      })
    }
  }
  @Builder
  chips() {
    Scroll() {
      Row({ space: 8 }) {
        Button($r('app.string.all'), { type: ButtonType.Normal })
          .height(32).fontSize(14).borderRadius(8).fontColor($r('app.color.ink'))
          .backgroundColor(!this.kind ? $r('app.color.fill') : Color.Transparent).onClick(() => { this.kind = this.tag = '' })
        ForEach((this.shelf.kinds || []).filter(k => k.id === this.kind || this.inFolder().some(item => item.kind === k.id)), (k: Kind) => {
          Button({ type: ButtonType.Normal }) {
            Row({ space: 4 }) {
              Image(symbol(k.icon || '')).width(16).height(16).supportSvg2(true).colorFilter(hue(k.color || '').ink)
              Text(k.name).fontSize(14).fontColor($r('app.color.ink'))
            }
          }.height(32).borderRadius(8).padding({ left: 10, right: 10 })
            .backgroundColor(this.kind === k.id ? hue(k.color || '').fill : Color.Transparent).onClick(() => { this.kind = this.kind === k.id ? '' : k.id })
        })
        if (this.shelf.tags?.length || this.tag) {
          Row({ space: 6 }) {
            Image($r('app.media.ic_tag')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.dim'))
            Text(this.tag || $r('app.string.tags')).fontSize(14).fontColor($r('app.color.ink'))
            Image($r('app.media.ic_chevrondown')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.dim'))
          }.height(32).padding({ left: 10, right: 10 }).borderRadius(8)
            .backgroundColor(this.tag ? $r('app.color.fill') : Color.Transparent).bindMenu(this.filters)
        }
      }
    }.width('100%').height(32).scrollable(ScrollDirection.Horizontal).align(Alignment.Start).scrollBar(BarState.Off)
  }
  private async moreHits(item: Item): Promise<void> {
    const hit = item.hit
    if (!hit || this.paging) { return }
    const revision = this.reading
    this.paging = true
    try {
      const page = await this.store.call<Results>('moreHits', { value: this.query, id: item.id,
        index: Math.max(hit.lines.length, hit.notes?.length || 0) })
      if (revision !== this.reading || !page.recordings.length) { return }
      const next = page.recordings[0]
      item.hit = { lines: hit.lines.concat(next.lines), notes: (hit.notes || []).concat(next.notes || []),
        total: next.total, note_total: next.note_total }
      this.shelf.records = this.shelf.records.slice()
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.paging = false }
  }
  @Builder
  folderMenu(path: string) {
    Menu() {
      MenuItem({ content: $r('app.string.open_record') }).onClick(() => this.go('library', path))
      MenuItem({ content: $r('app.string.add_records') }).onClick(() => {
        this.go('library', path); this.checked = []; this.adding = true
      })
      if (!path.includes('/')) {
        MenuItem({ content: $r('app.string.subfolder') }).onClick(() => {
          this.go('library', path); this.name = ''; this.parent = path; this.creating = true
          if (this.collapsed.includes(path)) { this.toggleFolder(path) }
        })
      }
      MenuItem({ content: $r('app.string.rename') }).onClick(() => {
        this.go('library', path); this.name = path.split('/').pop() || ''; this.renaming = true
      })
      if (!this.shelf.folders.some(f => f.parent === path) && (path.includes('/') || this.shelf.folders.some(f => !f.parent && f.path !== path))) {
        MenuItem({ content: $r('app.string.move'), builder: () => { this.moveFolderMenu(path) } })
      }
      MenuItem({ content: $r('app.string.remove') }).onClick(() => this.perform(async () => {
        this.gone = await this.store.call<FolderGone>('deleteFolder', { folder: path })
        this.go('library')
      }))
    }
  }
  @Builder
  moveFolderMenu(path: string) {
    Menu() {
      if (path.includes('/')) {
        MenuItem({ content: $r('app.string.root_folder') }).onClick(() => this.moveFolder(path, ''))
      }
      ForEach(this.shelf.folders.filter(f => !f.parent && f.path !== path && !path.startsWith(f.path + '/')), (folder: Folder) => {
        MenuItem({ content: folder.name }).onClick(() => this.moveFolder(path, folder.path + '/'))
      })
    }
  }
  private moveFolder(path: string, prefix: string): void {
    this.perform(async () => {
      this.go('library', await this.store.call<string>('moveFolder', { folder: path, value: prefix + path.split('/').pop() }))
    })
  }
  @Builder
  filing(item: Item) {
    Menu() {
      MenuItem({ content: $r('app.string.open_record') }).onClick(() => this.open(item.id))
      if (item.folder) { MenuItem({ content: $r('app.string.unfiled') }).onClick(() => this.move(item.id, '')) }
      ForEach(this.shelf.folders, (f: Folder) => {
        MenuItem({ content: f.path }).selected(f.path === item.folder).onClick(() => this.move(item.id, f.path))
      })
    }
  }
  private move(id: string, path: string): void {
    this.perform(async () => { await this.store.call<boolean>('move', { id: id, folder: path }) })
  }
  @Builder
  addRecords() {
    Row({ space: 8 }) {
      heading($r('app.string.add_records'))
      Blank()
      action($r('app.string.cancel'), () => { this.adding = false })
      action($r('app.string.add'), () => this.perform(async () => {
        await this.store.call<boolean>('addRecords', { folder: this.folder, values: this.checked })
        this.adding = false
      }), true, () => this.checked.length > 0)
    }.width('100%')
    List({ space: 8 }) {
      ForEach(this.shelf.records.filter(r => r.folder !== this.folder), (item: Item) => {
        ListItem() {
          Row({ space: 8 }) {
            Checkbox().select(this.checked.includes(item.id)).onChange((yes: boolean) => {
              if (yes !== this.checked.includes(item.id)) {
                this.checked = yes ? this.checked.concat([item.id]) : this.checked.filter(id => id !== item.id)
              }
            })
            Text(item.title).fontColor($r('app.color.ink')).fontSize(16).layoutWeight(1)
            caption(item.folder)
          }.width('100%')
        }
      })
    }.layoutWeight(1).width('100%')
  }
  @Builder
  library() {
    Row({ space: 8 }) {
      if (this.folder.includes('/')) {
        Button(this.folder.split('/')[0]).fontColor($r('app.color.dim')).fontSize(16).backgroundColor(Color.Transparent)
          .constraintSize({ maxWidth: '32%' }).onClick(() => this.go('library', this.folder.split('/')[0]))
        Image($r('app.media.ic_chevronright')).width(18).height(18)
      }
      Text(this.folder.split('/').pop() || $r('app.string.library')).fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold)
        .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink')).layoutWeight(1)
      if (this.folder) {
        Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_more')).width(18).height(18) }
          .width(36).height(36).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.more'))
          .bindMenu(this.folderMenu(this.folder))
      }
      Button({ type: ButtonType.Normal }) {
        Row({ space: 8 }) {
          Image($r('app.media.ic_add')).width(18).height(18)
          Text($r('app.string.import_file')).fontSize(14).fontColor($r('app.color.ink'))
        }
      }.height(40).padding({ left: 16, right: 16 }).borderRadius(12).backgroundColor($r('app.color.fill')).onClick(() => this.choose())
    }.width('100%')
      .onAreaChange((_, area: Area) => this.targets.set(0, area))
    if (this.gone) {
      Row({ space: 8 }) {
        caption($r('app.string.folder_removed'))
        action($r('app.string.undo'), () => this.perform(async () => {
          await this.store.call<boolean>('restoreFolder', { gone: this.gone }); this.gone = undefined
        }))
        icon($r('app.media.ic_x'), $r('app.string.close'), () => { this.gone = undefined })
      }
    }
    if (this.renaming) {
      Row({ space: 8 }) {
        TextInput({ text: this.name }).layoutWeight(1).height(36).fontSize(14).borderRadius(8).onChange(v => { this.name = v })
        action($r('app.string.cancel'), () => { this.renaming = false })
        action($r('app.string.save'), () => this.perform(async () => {
          const path = await this.store.call<string>('renameFolder', { folder: this.folder, value: this.name }); this.go('library', path)
        }), true, () => !!this.name.trim())
      }.width('100%')
    }
    if (this.session.active && !this.busy && !this.locked) { LiveCard({ session: this.session, show: () => this.showRecording() }) }
    if (this.session.message) { signal(this.session.message, 'error') }
    if (this.query || this.kind || this.tag || this.list().length > 0) {
      Row({ space: 12 }) {
      Search({ value: this.query, placeholder: $r('app.string.search') }).layoutWeight(1)
        .height(40).fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).borderRadius(12)
        .onChange(s => {
          this.query = s
          this.resetFind()
          this.reading++
          clearTimeout(this.searchTimer)
          this.searchTimer = setTimeout(() => this.load(), 200)
        })
      if (this.query.trim() && this.shelf.config.ask?.url && !this.folder && !this.tag && !this.kind) {
        if (this.finding) { LoadingProgress().width(24).height(24) }
        else { action($r('app.string.find_ai'), () => this.find()) }
      }
      }.width('100%')
      if (this.query.trim() && this.shelf.config.ask?.url && !this.folder && !this.tag && !this.kind) {
        destination(this.shelf.config.ask?.privacy)
      }
      if (!this.query.trim() || this.kind || this.tag) { this.chips() }
      else if (this.list().length) {
        Row({ space: 8 }) {
          Text($r('app.string.results_heading', this.query)).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
            .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).constraintSize({ maxWidth: '70%' })
          caption(this.list().length === 1 ? $r('app.string.voice_rec_one') : $r('app.string.voice_recs', String(this.list().length)))
        }
      }
    }
    if (!this.session.active && !this.session.busy && this.shelf.pending.length > 0) {
      action($r('app.string.recover'), () => this.perform(async () => {
        const id = await this.store.call<string>('finish', { value: this.shelf.pending[0] }); this.open(id)
      }))
    }
    if (!this.list().length && !this.results?.length && !this.session.active) {
      Column({ space: 8 }) {
        if (this.query.trim()) { caption(() => $r('app.string.no_result', this.query)) }
        else if (this.kind || this.tag) { caption($r('app.string.no_match')) }
        else { Text($r('app.string.empty')).fontSize(16).lineHeight(24).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink')) }
        if (!this.query && !this.kind && !this.tag) {
          caption($r('app.string.no_records_hint'))
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Start).padding({ top: this.compact ? 64 : 104 })
    } else {
      List({ space: 4 }) {
        ForEach(this.results || [], (rec: Recalled) => {
          ListItem() {
            Column({ space: 8 }) {
              Text(rec.title).fontSize(16).fontColor($r('app.color.ink')).onClick(() => this.open(rec.id))
              caption(rec.why || '')
              ForEach(rec.lines || [], (hit: Hit) => { this.hit(rec.id, hit.text, hit.start, hit.who || '', false, hit.spans) })
            }.width('100%').alignItems(HorizontalAlign.Start).padding(16)
          }
        })
        ForEach(this.list(), (item: Item, index: number) => {
          ListItem() {
            Column({ space: 4 }) {
              if (!this.query && (index === 0 || this.list()[index - 1]?.date.substring(0, 7) !== item.date.substring(0, 7))) {
                Row() { heading(displayDate(item.date, true)) }.padding({ top: index ? 32 : 0, left: 16, bottom: 8 })
              }
              Button({ type: ButtonType.Normal }) {
                Row({ space: 16 }) {
                  Column({ space: 4 }) {
                    Text(String(new Date(item.date).getDate())).fontSize(18).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
                    Text(new Date(item.date).toLocaleDateString(language(), { weekday: 'short' })).fontSize(14).fontColor($r('app.color.dim'))
                  }.width(44)
                  Column({ space: 8 }) {
                    Row({ space: 16 }) {
                      Text() { marked(item.title, item.hit?.notes?.find(n => n.field === 'title' && n.text === item.title)?.spans) }.fontFamily('Geist').fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                        .maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis }).layoutWeight(1)
                      if (item.open) {
                        Image($r('app.media.ic_checklist')).width(18).height(18)
                        caption(String(item.open))
                      }
                    }.width('100%')
                    Facets({ item: item, kinds: this.shelf.kinds || [], tags: this.shelf.tags || [], folder: this.folder })
                    if (this.transcriptions.revision >= 0 && this.transcriptions.isActive(item.id)) {
                      Row({ space: 6 }) {
                        LoadingProgress().width(14).height(14).color($r('app.color.accent'))
                        Text($r('app.string.transcribing')).fontSize(14).fontColor($r('app.color.accent'))
                        if (this.transcriptions.progressOf(item.id) >= 0) {
                          Text(String(this.transcriptions.progressOf(item.id)) + '%').fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
                        }
                      }
                    }
                    if (item.summary && !this.query) {
                      Text(item.summary).fontSize(14).lineHeight(20).fontColor($r('app.color.dim')).maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis })
                    }
                  }.layoutWeight(1).alignItems(HorizontalAlign.Start)
                }.width('100%').alignItems(VerticalAlign.Top)
              }.width('100%').padding(16).backgroundColor(Color.Transparent).borderRadius(16).onClick(() => this.open(item.id))
                .bindContextMenu(this.filing(item), ResponseType.RightClick)
                .onAreaChange((_, area: Area) => { if (item.id === this.sample) { this.targets.set(1, area) } })
              ForEach((item.hit?.notes || []).filter(n => n.field !== 'title' || n.text !== item.title), (note: Point) => { this.hit(item.id, note.text, note.t ?? -1, '', true, note.spans) })
              ForEach(item.hit?.lines || [], (hit: Hit) => { this.hit(item.id, hit.text, hit.start, hit.who || '', false, hit.spans) })
              if ((item.hit?.total || 0) > (item.hit?.lines.length || 0) || (item.hit?.note_total || 0) > (item.hit?.notes?.length || 0)) {
                action($r('app.string.more_hits'), () => this.moreHits(item), false, () => !this.paging)
              }
            }.width('100%').alignItems(HorizontalAlign.Start)
          }
        }, (item: Item, index: number) => index + ':' + JSON.stringify(item))
      }.layoutWeight(1).width('100%')
    }
  }
  @Builder
  hit(id: string, text: string, time: number, who: string, note: boolean, spans?: number[][]) {
    Row({ space: 8 }) {
      if (note) { Image($r('app.media.ic_note')).height(18).width(56).objectFit(ImageFit.Contain).supportSvg2(true).colorFilter($r('app.color.dim')) }
      else { Text(clock(time)).fontFeature('"tnum" 1').width(56).fontColor($r('app.color.accent')).fontSize(14) }
      if (who) {
        Avatar({ name: who })
        Text(who).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ maxWidth: '22%' }).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
      }
      Text() { marked(text, spans) }.fontColor($r('app.color.ink')).layoutWeight(1).fontSize(16).lineHeight(28)
    }.width('100%').padding({ left: 16, right: 16 }).onClick(() => this.open(id, time))
  }
  @Builder
  application() {
    Row() {
      if (this.page !== 'live') { this.sidebar() }
      Column() {
        // The user must still be able to stop capture while an import or
        // transcription disables navigation and the page's controls.
        if (this.session.active && this.session.remaining > 0) {
          Row({ space: 8 }) {
            Text($r('app.string.silence_stop', String(this.session.remaining))).fontSize(14).fontColor($r('app.color.ink')).layoutWeight(1)
            action($r('app.string.keep_recording'), () => this.session.keepRecording(), true)
          }.width('100%').constraintSize({ maxWidth: 1120 }).margin({ bottom: 12 })
        }
        if (this.session.active && (this.locked || this.busy)) {
          RecordingControls({ session: this.session })
            .constraintSize({ maxWidth: 1120 }).margin({ bottom: 20 })
        }
        Column({ space: 20 }) {
          if (this.error) { signal(this.error, 'error') }
          if (this.busy) { LoadingProgress().width(24).height(24).color($r('app.color.accent')) }
          if (this.page === 'live') {
            Meeting({ session: this.session, book: this.session.book, model: this.shelf.config.liveModel || '',
              back: () => this.go('library', this.folder), settings: () => this.models() })
          } else if (this.page === 'ask') {
            heading($r('app.string.ask'))
            Questions({ chat: this.conversation, store: this.store, model: this.shelf.config.ask || this.shelf.config.llm, empty: this.shelf.records.length === 0,
              settings: () => this.models(), open: (id: string, t: number) => this.open(id, t) })
          } else if (this.page === 'detail') {
            Recording({ guideStep: this.step, tags: this.shelf.tags || [], previous: this.previousPage, from: this.folder,
              profile: (name: string) => { this.go('voices'); this.profile = name }, store: this.store, transcriptions: this.transcriptions, recID: this.selected, config: this.shelf.config, kinds: this.shelf.kinds || [], folders: this.shelf.folders,
              initialTime: this.seek, autoTranscribe: this.autoTranscribe, back: () => this.go(this.previousPage, this.folder), settings: () => this.models(),
              openPacks: () => this.openPacks(), lock: (v: boolean) => { this.locked = v } })
          } else if (this.page === 'voices') {
            Voices({ initial: this.profile, store: this.store, records: this.shelf.records, open: (id: string) => this.open(id), reload: () => this.load() })
          } else if (this.page === 'settings') {
            Settings({ guideStep: this.step, restartGuide: () => this.restartGuide(), store: this.store, updates: this.updates, downloads: this.downloads, models: this.modelSettings, setup: this.modelSetup, config: this.shelf.config,
              recording: this.session.active || this.session.busy || this.session.saving, pending: this.shelf.pending.length > 0,
              lock: (v: boolean) => { this.locked = v }, saved: (v: Models) => this.savedModels(v) })
          } else if (this.page === 'todos') {
            Todos({ tasks: this.shelf.todos, owner: this.shelf.config.owner || '', mine: this.shelf.mine || 0, store: this.store,
              reload: () => this.load(), open: (id: string, n: number) => this.open(id, n) })
          } else if (this.adding) { this.addRecords() }
          else { this.library() }
        }.layoutWeight(1).width('100%').constraintSize({ maxWidth: ['settings', 'todos', 'ask'].includes(this.page) ? 760 : this.page === 'live' ? 2020 : 1120 })
          .alignItems(HorizontalAlign.Start).enabled(!this.busy)
      }.height('100%').layoutWeight(1).padding(this.page === 'live' ? (this.narrow ? 12 : 20) :
        { left: this.narrow ? 24 : 48, right: this.narrow ? 24 : 48, top: this.compact ? 16 : 24, bottom: this.compact ? 16 : 24 })
    }.backgroundColor($r('app.color.page')).width('100%').height('100%')
  }
  build() {
    Stack({ alignContent: Alignment.TopStart }) {
      this.application()
      if (this.step >= 0 && this.page !== 'live') { this.guide() }
    }.width('100%').height('100%')
      .onDrop((event: DragEvent) => {
        if (this.busy || this.locked || this.session.busy) { return }
        try {
          const files = droppedFiles(event.getData())
          if (files.length) { this.choose(files); return }
        } catch (_) {}
        this.session.notify($r('app.string.format_error'))
      })
      .onAreaChange((_, area) => {
        this.areaWidth = Number(area.width); this.areaHeight = Number(area.height)
        this.compact = this.areaHeight < 600; this.narrow = this.areaWidth < 960
        this.targets.set(9, area)
      })
  }
}

import { LengthMetrics, SegmentButtonV2Items } from '@kit.ArkUI'
import { segments, splitMobilePage, touchIcon, PageBack } from './Controls'
import { GuideTargets } from './Guide'
import { language } from './Theme'
import { Avatar, Facets } from './Looks'
import { Tag } from './Store'
import { KeyCode } from '@kit.InputKit'
import { TaskRow } from './Todos'
import { pasteboard } from '@kit.BasicServicesKit'
import { TopicTree } from './Meeting'
import { splitNames } from './Words'
import { EditPart, Kind, LivePoint, Insight, Reference } from './Store'
import { common } from '@kit.AbilityKit'
import { Conversation, Questions } from './Questions'
import { Player } from './Audio'
import { LocalSpeech } from './Speech'
import { Transcriptions } from './Transfers'
import { Store, Models, Detail, Folder, Line, Topic, Point, Term, Cause, Todo, Hit, displayDate, clock } from './Store'
import { exportDocument } from './Documents'
import { marked, signal, destination, action, caption, heading, icon } from './Controls'

interface Corrections { lines: number; recordings: number; corrections: number[] }
@Component
export struct Recording {
  mobile: boolean = false
  pageBack: PageBack = new PageBack()
  private previousTab: number = 1
  private leave(): boolean {
    if (this.busy) { return true }
    if (this.editing >= 0) { this.cancelEdit() }
    else if (this.fixing) { this.fixing = '' }
    else if (this.renaming) { this.renaming = false }
    else if (this.classifying) { this.classifying = false }
    else if (this.renameID >= 0) { this.renameID = -1 }
    else if (this.searching) { this.toggleSearch(false) }
    else if (this.tab === 2 || this.tab === 4) { this.tab = this.previousTab }
    else { return false }
    return true
  }
  private panel(tab: number): void {
    if (this.tab !== 2 && this.tab !== 4) { this.previousTab = this.tab }
    this.tab = tab
  }
  @Consume targets: GuideTargets
  store: Store = new Store()
  @ObjectLink @Watch('onTranscriptionChange') transcriptions: Transcriptions
  recID: string = ''
  initialTime: number = -1
  config: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  kinds: Kind[] = []
  tags: Tag[] = []
  from: string = ''
  previous: string = ''
  profile: (name: string) => void = () => {}
  @State filing: boolean = false
  @State newFolder: string = ''
  @State renameID: number = -1
  @State speakerName: string = ''
  @State selection: string = ''
  @State selectionLine: number = -1
  @State fixing: string = ''
  @State spelling: string = ''
  @State learn: boolean = true
  @State everywhere: boolean = false
  @State fixed?: Corrections = undefined
  @State classifying: boolean = false
  @State kind: string = ''
  @State tagsText: string = ''
  folders: Folder[] = []
  back: () => void = () => {}
  lock: (active: boolean) => void = () => {}
  settings: () => void = () => {}
  openPacks: () => void = () => {}
  autoTranscribe: boolean = false
  private transcriptScroll: Scroller = new Scroller()
  private player: Player = new Player()
  private gone: boolean = false
  private wasTranscribing: boolean = false
  @State detail?: Detail = undefined
  @Prop @Watch('guideTab') guideStep: number = -1
  private guideTab(): void {
    if (this.guideStep === 2) { this.tab = 1 }
    else if (this.guideStep === 3) { this.tab = 0 }
  }
  @State tab: number = 0
  @State seconds: number = 0
  @State state: string = ''
  @State busy: boolean = false
  @State error: ResourceStr = ''
  @State conversation: Conversation = new Conversation()
  @State wide: boolean = false
  @State speed: number = 1
  @State showSkip: boolean = true
  @State searching: boolean = false
  @State query: string = ''
  @State matches: Hit[] = []
  @State match: number = 0
  @State highlighted: number = -1
  @State removed?: Todo = undefined
  private findTimer: number = -1
  private findVersion: number = 0
  private insightScroll: Scroller = new Scroller()
  @State editing: number = -1
  @State draft: string = ''
  @State parts: EditPart[] = []
  @State naming: number = -1
  private speakers: number[] = []
  @State renaming: boolean = false
  @State title: string = ''
  private transcribing(): boolean {
    return this.transcriptions.revision >= 0 && this.transcriptions.isActive(this.recID)
  }
  private onTranscriptionChange(): void {
    const active = this.transcriptions.isActive(this.recID)
    if (this.wasTranscribing && !active && !this.gone) {
      this.refresh().catch(() => {})
    }
    this.wasTranscribing = active
  }
  aboutToAppear(): void {
    if (this.mobile) { this.tab = 1; this.pageBack.handle = () => this.leave() }
    this.wasTranscribing = this.transcriptions.isActive(this.recID)
    this.guideTab()
    this.work(async () => {
      await this.refresh()
      if (!this.gone && this.initialTime >= 0) { this.locate(this.initialTime) }
      if (!this.gone && this.detail?.audio) {
        await this.player.open(this.detail.audio, (n: number) => this.playbackTime(n), (s: string) => {
          this.state = s
          if (s === 'prepared' && this.initialTime >= 0 && !this.gone) {
            this.play(this.initialTime)
            this.initialTime = -1
          }
          if (s === 'error') { this.error = $r('app.string.play_failed') }
        })
      }
    }).then(() => {
      if (!this.gone && this.autoTranscribe && !this.detail?.lines.length && this.detail?.item.pcm && this.config.tinySelected && this.config.tinyReady && !this.transcriptions.isActive(this.recID)) {
        this.request('transcribe')
      }
    })
  }
  // Leaving the recording must NOT cancel an in-flight transcription.
  aboutToDisappear(): void {
    this.pageBack.handle = () => false
    this.gone = true
    clearTimeout(this.findTimer)
    this.player.close()
  }
  private async refresh(): Promise<void> {
    this.detail = await this.store.call<Detail>('detail', { id: this.recID })
    if (this.query) { this.search(this.query) }
  }
  private async work(fn: () => Promise<void>): Promise<void> {
    if (this.busy) { return }
    this.error = ''
    this.busy = true
    this.lock(true)
    try { await fn() }
    catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false; this.lock(false) }
  }
  private jumpTo(index: number): void {
    if (index < 0) { return }
    if (!this.wide || (this.mobile && (this.tab === 2 || this.tab === 4))) { this.tab = 0 }
    this.highlighted = index
    setTimeout(() => {
      if (!this.gone && (this.wide || this.tab === 0) && this.highlighted === index) {
        this.transcriptScroll.scrollToIndex(index, false, ScrollAlign.CENTER)
      }
    }, 40)
  }
  private locate(seconds: number): void {
    const lines = this.detail?.lines || []
    const next = lines.findIndex(line => line.end > seconds)
    this.jumpTo(next >= 0 ? next : lines.length - 1)
  }
  private search(value: string): void {
    this.query = value
    this.matches = []
    this.match = 0
    this.highlighted = -1
    const version = ++this.findVersion
    clearTimeout(this.findTimer)
    if (!value.trim()) { return }
    this.findTimer = setTimeout(() => {
      this.store.call<Hit[]>('findIn', { id: this.recID, value: value.trim() }).then((hits: Hit[]) => {
        if (!this.gone && version === this.findVersion) {
          this.matches = hits
          if (hits.length) { this.jumpTo(hits[0].idx) }
        }
      }).catch(() => { if (version === this.findVersion) { this.error = $r('app.string.failed') } })
    }, 180)
  }
  private step(by: number): void {
    if (!this.matches.length) { return }
    this.match = (this.match + by + this.matches.length) % this.matches.length
    this.jumpTo(this.matches[this.match].idx)
  }
  private toggleSearch(active: boolean): void {
    if (this.editing >= 0 || this.busy || !this.detail?.lines.length) { return }
    if (active && (!this.wide || (this.mobile && (this.tab === 2 || this.tab === 4)))) { this.tab = 0 }
    this.searching = active
    if (active) { setTimeout(() => { if (!this.gone) { this.getUIContext().getFocusController().requestFocus('recording-find') } }, 40) }
    else { this.search('') }
  }
  @Builder
  findBar() {
    Row({ space: 4 }) {
      Search({ value: this.query, placeholder: $r('app.string.find_text') }).id('recording-find').height(36).layoutWeight(1)
        .fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).onChange(v => this.search(v)).onSubmit(() => this.step(1))
      if (this.query) { caption(() => $r('app.string.match_count', String(this.matches.length ? this.match + 1 : 0), String(this.matches.length))) }
      icon($r('app.media.ic_chevronup'), $r('app.string.previous'), () => this.step(-1))
      icon($r('app.media.ic_chevrondown'), $r('app.string.next'), () => this.step(1))
      icon($r('app.media.ic_x'), $r('app.string.close'), () => this.toggleSearch(false))
    }.width('100%').keyboardShortcut(FunctionKey.ESC, [], () => this.toggleSearch(false))
  }
  private firstLine: number = 0
  private follow: boolean = true
  private playingLine: number = -1
  private playbackTime(seconds: number): void {
    this.seconds = seconds
    if (!this.mobile || !this.follow || this.editingActive() || this.searching || this.state !== 'playing') { return }
    const lines = this.detail?.lines || []
    const current = lines[this.playingLine]
    if (current && seconds >= current.start && seconds < current.end) { return }
    const next = lines[this.playingLine + 1]
    this.playingLine = next && seconds >= next.start && seconds < next.end ? this.playingLine + 1 :
      lines.findIndex(l => seconds >= l.start && seconds < l.end)
    if (this.playingLine >= 0 && (this.wide || this.tab === 0)) {
      this.transcriptScroll.scrollToIndex(this.playingLine, true, ScrollAlign.CENTER)
    }
  }
  private skip(seconds: number): void {
    this.follow = true
    if (!this.detail?.audio || this.editing >= 0 || !['playing', 'prepared', 'paused', 'completed'].includes(this.state)) { return }
    this.seconds = Math.min(this.detail.item.duration, Math.max(0, this.seconds + seconds))
    this.player.seek(this.seconds)
    this.locate(this.seconds)
  }
  private play(seconds?: number): void {
    if (seconds !== undefined) { this.follow = true; this.locate(seconds) }
    if (!this.detail?.audio) { return }
    try {
      if (seconds !== undefined) {
        this.player.seek(seconds)
        if (this.state === 'playing') { return }
      }
      this.player.toggle().catch(() => { this.error = $r('app.string.play_failed') })
    } catch (_) { this.error = $r('app.string.play_failed') }
  }
  private recognize(): void {
    if (this.transcriptions.isActive(this.recID)) { return }
    this.error = ''
    this.transcriptions.clearError(this.recID)
    this.wasTranscribing = true
    this.transcriptions.startLocal(this.recID, this.config.language)
  }
  private speakerLabel(id: number): string {
    const saved = this.detail?.speakers?.[String(id)]
    if (saved) { return saved }
    const rm = this.getUIContext().getHostContext()!.resourceManager
    return id < 0 ? rm.getStringSync($r('app.string.unknown').id) : rm.getStringSync($r('app.string.speaker_label').id, String(id + 1))
  }
  private cancelEdit(next: () => void = () => {}): void {
    const line = this.detail?.lines[this.editing]
    const close = (): void => { this.editing = -1; this.draft = ''; next() }
    if (this.editing < 0 || (this.draft === (line?.text || '') && (!line ||
      (this.parts.length === 1 && this.parts[0].speaker === line.speaker && !this.parts[0].name)))) { close(); return }
    this.getUIContext().showAlertDialog({ message: $r('app.string.discard'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.discard_action'), action: close } })
  }
  private editLine(line: Line): void {
    if (this.editing >= 0) { this.cancelEdit(() => this.editLine(line)); return }
    const ids = new Set<number>()
    this.detail!.lines.forEach((l: Line) => { if (l.speaker >= 0) { ids.add(l.speaker) } })
    this.speakers = Array.from(ids).sort((a: number, b: number) => a - b)
    this.parts = []
    this.naming = -1
    this.changeText(line.text, line)
    this.editing = line.idx
    this.revealEdit(line.idx)
  }
  private revealEdit(index: number): void {
    setTimeout(() => {
      if (!this.gone && this.editing === index && (this.wide || this.tab === 0)) {
        this.transcriptScroll.scrollToIndex(index, false, ScrollAlign.CENTER)
      }
    }, 40)
  }
  private changeText(value: string, line?: Line): void {
    this.draft = value
    if (!line) { return }
    const rows = value.split('\n').map(s => s.trim()).filter(s => !!s)
    const previous = this.parts
    // Insertions before an assigned paragraph must not move its name to a
    // different sentence. Keep the common suffix anchored from the end.
    let tail = 0
    while (tail < Math.min(rows.length, previous.length) &&
      rows[rows.length - tail - 1] === previous[previous.length - tail - 1].text) { tail++ }
    this.parts = rows.map((s: string, index: number): EditPart => {
      let before: EditPart | undefined = undefined
      if (index >= rows.length - tail) { before = previous[previous.length - rows.length + index] }
      else if (index < previous.length - tail) { before = previous[index] }
      return { text: s, speaker: before ? before.speaker : line.speaker, name: before?.name || '' }
    })
    if (rows.length !== previous.length) {
      this.naming = -1
      if (this.editing === line.idx) { this.revealEdit(line.idx) }
    }
  }
  private assign(index: number, id: number, name: string = ''): void {
    const parts = this.parts.slice()
    if (!parts[index]) { return }
    parts[index] = { text: parts[index].text, speaker: id, name: name }
    this.parts = parts
  }
  private async apply(line?: Line): Promise<void> {
    const value = this.draft.trim()
    if (!value) { return }
    if (line) {
      if (!this.parts.length) { return }
      await this.store.call<Object>('edit', { id: this.recID, index: line.idx, parts: this.parts, was: line.text })
    } else {
      const lines: Line[] = [{ idx: 0, start: 0, end: this.detail!.item.duration, speaker: -1, text: value }]
      await this.store.call<boolean>('lines', { id: this.recID, lines: lines })
    }
    this.editing = -1
    this.draft = ''
    await this.refresh()
    this.getUIContext().getPromptAction().showToast({ message: $r('app.string.saved') })
  }
  private confirmDelete(): void {
    this.getUIContext().showAlertDialog({
      message: $r('app.string.confirm_delete'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.delete_item'), action: () => {
        this.work(async () => {
          await this.transcriptions.stop(this.recID)
          await this.player.close()
          await this.store.call<boolean>('delete', { id: this.recID })
          this.back()
        })
      } }
    })
  }
  private async exportFile(): Promise<void> {
    const ctx = this.getUIContext().getHostContext() as common.UIAbilityContext
    if (await exportDocument(ctx, this.store, this.recID, this.detail!.item.title)) {
      this.getUIContext().getPromptAction().showToast({ message: $r('app.string.exported') })
    }
  }
  private async copy(text: string): Promise<void> {
    const data = pasteboard.createData(pasteboard.MIMETYPE_TEXT_PLAIN, text)
    const props = data.getProperty()
    props.shareOption = pasteboard.ShareOption.LOCALDEVICE
    data.setProperty(props)
    await pasteboard.getSystemPasteboard().setData(data)
    this.getUIContext().getPromptAction().showToast({ message: $r('app.string.copied') })
  }
  private request(method: string, confirmed: boolean = false, retry: boolean = false): void {
    const asr = method === 'transcribe'
    const tiny = asr && !!this.config.tinySelected
    const service = asr ? this.config.asr : this.config.llm
    if (!tiny && (!service.url || !service.consent)) { this.settings(); return }
    if (asr && this.detail?.lines.length && !confirmed) {
      this.getUIContext().showAlertDialog({ title: $r('app.string.retranscribe_confirm'), message: $r('app.string.replace_transcript'),
        primaryButton: { value: $r('app.string.cancel'), action: () => {} },
        secondaryButton: { value: $r('app.string.retranscribe'), action: () => this.request(method, true, true) } })
      return
    }
    if (!asr && this.detail?.notes && !confirmed) {
      this.getUIContext().showAlertDialog({ title: $r('app.string.again_notes'), message: $r('app.string.replace_notes'),
        primaryButton: { value: $r('app.string.cancel'), action: () => {} },
        secondaryButton: { value: $r('app.string.regenerate'), action: () => this.request(method, true) } })
      return
    }
    if (asr) {
      if (this.transcriptions.isActive(this.recID)) { return }
      this.error = ''
      this.transcriptions.clearError(this.recID)
      this.wasTranscribing = true
      this.transcriptions.startService(this.recID, this.config.language, retry)
      return
    }
    this.work(async () => {
      await this.store.call<boolean>(method, { id: this.recID })
      if (!this.gone) { await this.refresh() }
    })
  }
  private undo(): void {
    this.work(async () => {
      await this.store.call<number>('undo', { id: this.recID }); this.editing = -1; await this.refresh()
    })
  }
  @Builder
  exportMenu() {
    Menu() {
      if (this.detail?.notes) {
        MenuItem({ content: $r('app.string.copy_notes') }).onClick(() => this.work(async () => {
          await this.copy(await this.store.call<string>('copyNotes', { id: this.recID }))
        }))
      }
      MenuItem({ content: $r('app.string.markdown') }).onClick(() => this.work(() => this.exportFile()))
    }
  }
  @Builder
  menu() {
    Menu() {
      if (this.mobile && this.detail?.lines.length) {
        MenuItem({ content: $r('app.string.ask_recording') }).onClick(() => this.panel(2))
        MenuItem({ content: $r('app.string.insight') }).onClick(() => this.panel(4))
      }
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.title = this.detail!.item.title; this.renaming = true })
      MenuItem({ content: this.mobile ? $r('app.string.mobile_categories') : $r('app.string.kinds') }).onClick(() => {
        this.kind = this.detail!.item.kind; this.tagsText = this.detail!.item.tags.join(', '); this.classifying = true
      })
      if (this.folders.length > 0) {
        MenuItem({ content: $r('app.string.move'), builder: () => { this.moveMenu() } })
      }
      if (this.detail?.undo) {
        MenuItem({ content: $r('app.string.undo_edit') }).onClick(() => this.undo())
      }
      if (this.detail?.item.pcm && this.detail?.lines.length && !this.transcribing() && ((this.config.tinySelected && this.config.tinyReady) || (this.config.asr.url && this.config.asr.consent))) {
        MenuItem({ content: $r('app.string.retranscribe') }).onClick(() => this.request('transcribe', false, true))
      }
      if (this.mobile) {
        if (this.detail?.notes) {
          MenuItem({ content: $r('app.string.copy_notes') }).onClick(() => this.work(async () => {
            await this.copy(await this.store.call<string>('copyNotes', { id: this.recID }))
          }))
        }
        MenuItem({ content: $r('app.string.markdown') }).onClick(() => this.work(() => this.exportFile()))
      } else { MenuItem({ content: $r('app.string.export_file'), builder: () => { this.exportMenu() } }) }
      MenuItem({ content: $r('app.string.delete_item') }).onClick(() => this.confirmDelete())
    }
  }
  @Builder
  moveMenu() {
    Menu() {
      MenuItem({ content: $r('app.string.unfiled') }).onClick(() => this.move(''))
      ForEach(this.folders, (folder: Folder) => {
        MenuItem({ content: folder.path }).onClick(() => this.move(folder.path))
      }, (folder: Folder) => folder.path)
    }
  }
  private move(path: string): void {
    this.work(async () => {
      await this.store.call<boolean>('move', { id: this.recID, folder: path })
      await this.refresh()
    })
  }
  private recorded(): string {
    const date = new Date(this.detail!.item.date)
    if (Number.isNaN(date.getTime())) { return this.detail!.item.date }
    return date.toLocaleString(language(), { year: 'numeric', month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit', hour12: false })
  }
  private backLabel(): ResourceStr {
    if (this.previous === 'todos') { return $r('app.string.todos') }
    if (this.previous === 'ask') { return $r('app.string.ask') }
    if (this.previous === 'voices') { return $r('app.string.voices') }
    return this.from || $r('app.string.library')
  }
  @Builder
  header() {
    Row({ space: 4 }) {
      Image($r('app.media.ic_chevronleft')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.dim'))
      Text(this.backLabel()).fontColor($r('app.color.dim')).fontSize(14).maxLines(1)
    }.height(28).margin({ bottom: this.wide ? 4 : 0 }).onClick(() => this.cancelEdit(this.back))
    Row({ space: 8 }) {
      if (this.renaming) {
        TextInput({ text: this.title }).layoutWeight(1).height(36).borderRadius(8).onChange(s => { this.title = s })
        action($r('app.string.save'), () => this.work(async () => {
          await this.store.call<boolean>('rename', { id: this.recID, value: this.title }); this.renaming = false; await this.refresh()
        }), true, () => !!this.title.trim())
        action($r('app.string.cancel'), () => { this.renaming = false })
      } else {
        Text(this.detail!.item.title).layoutWeight(1).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
          .fontSize(18).fontFamily('Geist').fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
          .onClick(() => { this.title = this.detail!.item.title; this.renaming = true })
        if (this.detail!.undo) { icon($r('app.media.ic_undo'), $r('app.string.undo_edit'), () => this.undo()) }
        if (this.detail!.lines.length) {
          icon($r('app.media.ic_search'), $r('app.string.find_text'), () => this.toggleSearch(!this.searching))
        }
        Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_documentdownload')).width(18).height(18) }
          .width(36).height(36).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.export_file')).bindMenu(this.exportMenu)
        Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_more')).width(18).height(18) }
          .width(36).height(36).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.more')).bindMenu(this.menu)
      }
    }.width('100%').enabled(!this.busy)
  }
  private speakerOptions(): SelectOption[] {
    const options = this.speakers.map((id: number): SelectOption => ({ value: this.speakerLabel(id) }))
    options.push({ value: $r('app.string.unknown') })
    options.push({ value: $r('app.string.other_name') })
    return options
  }
  @Builder
  speakerChoice(index: number) {
    Row({ space: 8 }) {
      if (this.parts.length > 1) {
        Text(this.parts[index]?.text || '').fontSize(14).fontColor($r('app.color.dim')).layoutWeight(1)
          .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
      } else { caption($r('app.string.speaker')); Blank() }
      if (this.naming === index) {
        TextInput({ text: this.parts[index]?.name, placeholder: $r('app.string.owner') }).width('50%').height(36)
          .fontSize(14).borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
          .onChange((v: string) => this.assign(index, -1, v)).onSubmit(() => { this.naming = -1 })
        icon($r('app.media.ic_checkcircle'), $r('app.string.save'), () => { this.naming = -1 })
      } else {
        Select(this.speakerOptions()).width('54%').height(36).borderRadius(8).font({ size: 14 }).optionFont({ size: 14 })
          .value(this.parts[index]?.name || this.speakerLabel(this.parts[index]?.speaker ?? -1))
          .fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill'))
          .onSelect((i: number) => {
            if (i > this.speakers.length) { this.naming = index }
            else { this.assign(index, this.speakers[i] ?? -1) }
          })
      }
    }.width('100%').constraintSize({ minHeight: 36 })
  }
  @Builder
  editor(line?: Line) {
    Column({ space: 12 }) {
      TextArea({ text: this.draft, placeholder: $r('app.string.manual') }).height(116).borderRadius(8)
        .fontSize(16).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(s => this.changeText(s, line))
        .onKeyPreIme((event: KeyEvent): boolean => {
          if (event.type !== KeyType.Down) { return false }
          if (event.keyCode === KeyCode.KEYCODE_ESCAPE) { this.cancelEdit(); return true }
          if (event.keyCode === KeyCode.KEYCODE_ENTER && event.getModifierKeyState?.(['Ctrl'])) {
            this.work(() => this.apply(line)); return true
          }
          return false
        })
      if (line) {
        ForEach(this.parts, (_: EditPart, index: number) => {
          this.speakerChoice(index)
        }, (_: EditPart, index: number) => String(index))
        if (this.parts.length === 1) { caption($r('app.string.split_hint')) }
      }
      Row({ space: 8 }) {
        action($r('app.string.save'), () => this.work(() => this.apply(line)), true, () => !!this.draft.trim())
        action($r('app.string.cancel'), () => this.cancelEdit())
      }
    }.width('100%').alignItems(HorizontalAlign.End)
  }
  private renamePerson(id: number, name: string): void {
    this.work(async () => {
      await this.store.call<Object>('renameSpeaker', { id: this.recID, index: id, value: name.trim() })
      this.renameID = -1
      await this.refresh()
    })
  }
  private editingActive(): boolean { return this.editing >= 0 || !!this.fixing }
  private participants(): number[] {
    return Array.from(new Set(this.detail!.lines.map(l => l.speaker).filter(n => n >= 0)))
  }
  @Builder
  speakerMenu(id: number) {
    Menu() {
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.speakerName = this.detail!.speakers[String(id)] || ''; this.renameID = id })
      if (this.config.owner && this.config.owner !== this.speakerLabel(id)) {
        MenuItem({ content: $r('app.string.as_me') }).onClick(() => this.renamePerson(id, this.config.owner!))
      }
      ForEach(this.participants().filter(n => n !== id), (other: number) => {
        MenuItem({ content: $r('app.string.merge_speaker'), labelInfo: this.speakerLabel(other) })
          .onClick(() => this.renamePerson(id, this.speakerLabel(other)))
      })
    }
  }
  @Builder
  participantsBar() {
    if (this.renameID >= 0) {
      Row({ space: 6 }) {
        TextInput({ text: this.speakerName, placeholder: $r('app.string.name') }).constraintSize({ minHeight: 40 }).layoutWeight(1)
          .onChange(s => { this.speakerName = s }).onSubmit(() => { if (this.speakerName.trim()) { this.renamePerson(this.renameID, this.speakerName) } })
        action($r('app.string.cancel'), () => { this.renameID = -1 })
        action($r('app.string.save'), () => this.renamePerson(this.renameID, this.speakerName), true, () => !!this.speakerName.trim())
      }.width('100%')
    } else if (this.participants().length) {
      Scroll() {
        Row({ space: 12 }) {
          ForEach(this.participants(), (id: number, i: number) => {
            Row({ space: 6 }) {
              Avatar({ name: this.speakerLabel(id) })
              Text(this.speakerLabel(id)).fontSize(14).maxFontScale(1.35).fontColor($r('app.color.ink')).maxLines(1)
            }.constraintSize({ minHeight: this.mobile ? 44 : 32 }).padding({ left: 8, right: 8, top: 4, bottom: 4 }).borderRadius(8).backgroundColor($r('app.color.fill'))
              .onClick(() => { this.speakerName = this.detail!.speakers[String(id)] || ''; this.renameID = id })
              .bindContextMenu(this.speakerMenu(id), this.mobile ? ResponseType.LongPress : ResponseType.RightClick)
              .onAreaChange((_, area: Area) => { if (i === 1) { this.targets.set(3, area) } })
          }, (id: number) => id + ':' + this.speakerLabel(id))
        }
      }.scrollable(ScrollDirection.Horizontal).width('100%').align(Alignment.Start).constraintSize({ minHeight: this.mobile ? 44 : 36 })
    } else if (this.wide) { heading($r('app.string.transcript')) }
  }
  private beginFix(): void {
    this.fixing = this.selection
    this.spelling = ''
    this.learn = true
    this.everywhere = false
  }
  private applyFix(): void {
    const apply = (): void => {
      this.work(async () => {
        const result = await this.store.call<Corrections>(this.everywhere ? 'correctLibrary' : 'correctSelected', {
          id: this.recID, index: this.selectionLine, was: this.fixing, value: this.spelling.trim(), enabled: this.learn
        })
        this.fixed = result
        this.selection = this.fixing = ''
        await this.refresh()
      })
    }
    if (this.everywhere) {
      this.getUIContext().showAlertDialog({ message: $r('app.string.fix_ask', this.fixing),
        primaryButton: { value: $r('app.string.cancel'), action: () => {} },
        secondaryButton: { value: $r('app.string.fix_all'), action: apply } })
    } else { apply() }
  }
  @Builder
  corrections() {
    if (this.fixing) {
      Column({ space: 8 }) {
        Text($r('app.string.fix_title', this.fixing)).fontSize(16).fontColor($r('app.color.ink'))
        Row({ space: 8 }) {
          TextInput({ text: this.spelling, placeholder: $r('app.string.word') }).layoutWeight(1).constraintSize({ minHeight: 40 }).onChange(s => { this.spelling = s })
          Select([{ value: $r('app.string.fix_recording') }, { value: $r('app.string.library') }]).selected(this.everywhere ? 1 : 0)
            .value(this.everywhere ? $r('app.string.library') : $r('app.string.fix_recording')).constraintSize({ minHeight: 40 }).onSelect(i => { this.everywhere = i === 1 })
        }.width('100%')
        Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
          Row({ space: 6 }) {
            Checkbox().select(this.learn).onChange(v => { this.learn = v })
            Text($r('app.string.learn_word')).fontSize(14).fontColor($r('app.color.ink'))
          }
          action($r('app.string.cancel'), () => { this.fixing = this.selection = '' })
          action($r('app.string.fix_all'), () => this.applyFix(), true, () => !!this.spelling.trim() && this.spelling.trim() !== this.fixing)
        }.width('100%')
      }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
    } else if (this.selection) {
      Row({ space: 8 }) {
        if (this.selection.length <= 24) { action($r('app.string.fix_selection'), () => this.beginFix()) }
        action($r('app.string.learn_word'), () => this.work(async () => {
          await this.store.call<Object>('addWord', { value: this.selection }); this.selection = ''
        }))
        icon($r('app.media.ic_x'), $r('app.string.close'), () => { this.selection = '' })
      }
    } else if (this.fixed) {
      Row({ space: 8 }) {
        caption(() => this.fixed?.corrections ? $r('app.string.fix_count', String(this.fixed!.lines), String(this.fixed!.recordings)) : $r('app.string.word_count', String(this.fixed?.lines || 0)))
        action($r('app.string.undo'), () => this.work(async () => {
          await this.store.call<Object>('undoWords', { corrections: this.fixed!.corrections })
          this.fixed = undefined
          await this.refresh()
        }))
        icon($r('app.media.ic_x'), $r('app.string.close'), () => { this.fixed = undefined })
      }
    }
  }
  @Builder
  transcript() {
    if ((!this.mobile || ((this.smallHeight || this.searching) && this.renameID >= 0)) && !this.editingActive()) { this.participantsBar() }
    this.corrections()
    if (this.searching) { this.findBar() }
    if (this.detail?.gapNotice && !this.busy && !this.transcribing()) {
      Column({ space: 8 }) {
        signal(this.detail.gapNotice, 'info')
        Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
          action($r('app.string.download_packs'), () => this.openPacks(), true)
          action($r('app.string.retranscribe'), () => this.request('transcribe', false, true))
        }.width('100%')
      }.width('100%').alignItems(HorizontalAlign.Start)
    }
    if (!this.detail!.lines.length) {
      Column({ space: 16 }) {
        if (this.editing === 0) {
          this.editor()
        } else if (!this.busy && !this.transcribing()) {
          if (this.detail!.item.pcm && this.config.tinySelected) {
            if (this.config.languageSupport?.note) {
              signal(this.config.languageSupport.note, 'info')
              action($r('app.string.asr_service'), () => this.settings(), true)
            } else if (this.config.tinyReady) {
              action($r('app.string.tiny_transcription'), () => this.request('transcribe'), true)
              if (LocalSpeech.supported() && LocalSpeech.allows(this.config.language)) {
                action($r('app.string.local_asr'), () => this.recognize())
              }
            } else {
              signal(this.config.tinyHasPacks ? $r('app.string.tiny_pack_missing') : $r('app.string.tiny_no_packs_prompt'), 'info')
              action($r('app.string.download_packs'), () => this.openPacks(), true)
              if (LocalSpeech.supported() && LocalSpeech.allows(this.config.language) && !this.config.disableSystem) {
                action($r('app.string.local_asr'), () => this.recognize())
              }
            }
          } else {
            if (this.detail!.item.pcm && !LocalSpeech.allows(this.config.language) && !this.config.asr.url) {
              signal($r('app.string.mandarin_unsupported'), 'info')
              action($r('app.string.asr_service'), () => this.settings(), true)
            }
            if (this.detail!.item.pcm && this.config.asr.url && this.config.languageSupport?.note) {
              signal(this.config.languageSupport.note, 'info')
            }
            if (LocalSpeech.supported() && LocalSpeech.allows(this.config.language) && this.detail!.item.pcm) {
              action($r('app.string.local_asr'), () => this.recognize(), true)
            }
            if (this.detail!.item.pcm && this.config.asr.url) {
              action(this.config.asr.consent ? this.config.asr.model || $r('app.string.transcribe') : $r('app.string.model_review_action'), () => this.request('transcribe'), !LocalSpeech.allows(this.config.language))
            }
          }
          action($r('app.string.manual'), () => { this.draft = ''; this.editing = 0 })
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Start).padding({ top: this.editing === 0 ? 0 : 48 })
    } else {
      List({ scroller: this.transcriptScroll, space: 16, initialIndex: this.mobile ? this.firstLine : 0 }) {
        ForEach(this.detail!.lines, (line: Line) => {
          ListItem() {
            Column({ space: 6 }) {
              if (this.editing === line.idx) {
                this.editor(line)
              } else {
                Row({ space: 8 }) {
                  if (line.speaker >= 0) {
                    Avatar({ name: this.speakerLabel(line.speaker), diameter: 24 })
                    Text(this.speakerLabel(line.speaker)).fontSize(14).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                      .onClick(() => this.editLine(line))
                  }
                  Text(clock(line.start)).maxFontScale(1.4).fontSize(14).fontFamily(this.mobile ? 'Geist Mono' : 'Geist').fontFeature('"tnum" 1')
                    .fontColor(this.state === 'playing' && this.seconds >= line.start && this.seconds < line.end ? $r('app.color.accent') : $r('app.color.dim'))
                    .lineHeight(24).onClick(() => this.play(line.start))
                }
                  Text() {
                    if (this.matches.length) { marked(line.text, this.matches.find(m => m.idx === line.idx)?.spans) }
                    else { Span(line.text) }
                  }.fontColor(this.mobile && this.state === 'playing' && this.seconds >= line.start && this.seconds < line.end ? $r('app.color.accent') : $r('app.color.ink')).fontSize(16).lineHeight(28).copyOption(CopyOptions.LocalDevice)
                    .onTextSelectionChange((start: number, end: number) => {
                      if (this.fixing || end <= start) { return }
                      const text = line.text.slice(start, end).trim()
                      this.selection = text.length <= 40 && !text.includes('\n') ? text : ''
                      this.selectionLine = line.idx
                    })
                    .priorityGesture(GestureGroup(GestureMode.Exclusive,
                      TapGesture({ count: 2 }).onAction(() => this.editLine(line)),
                      TapGesture().onAction(() => this.play(line.start))))
                    .bindContextMenu(this.editMenu(line), this.mobile ? ResponseType.LongPress : ResponseType.RightClick)
              }
            }.alignItems(HorizontalAlign.Start).width('100%').padding({ top: 6, bottom: 6, right: 16 }).borderRadius(8)
              .backgroundColor(this.highlighted === line.idx ? $r('app.color.tint') : Color.Transparent)
          }
        }, (line: Line) => line.idx + ':' + line.speaker + ':' + line.text)
      }.layoutWeight(1).width('100%').enabled(!this.busy)
        .onScrollIndex((first: number) => { if (this.mobile && first >= 0) { this.firstLine = first } })
        .onTouch(event => { if (this.mobile && event.type === TouchType.Move) { this.follow = false } })
    }
  }
  @Builder
  editMenu(line: Line) {
    Menu() {
      if (this.selection && this.selectionLine === line.idx && this.selection.length <= 24) {
        MenuItem({ content: $r('app.string.fix_selection') }).onClick(() => this.beginFix())
      }
      MenuItem({ content: $r('app.string.edit_line') }).onClick(() => this.editLine(line))
      if (this.mobile && line.speaker >= 0) {
        MenuItem({ content: $r('app.string.speaker') }).onClick(() => {
          this.speakerName = this.detail!.speakers[String(line.speaker)] || ''; this.renameID = line.speaker
        })
      }
      MenuItem({ content: $r('app.string.copy') }).onClick(() => this.work(() => this.copy(line.text)))
      if (this.detail?.undo) { MenuItem({ content: $r('app.string.undo_edit') }).onClick(() => this.undo()) }
    }
  }
  @Builder
  points(title: ResourceStr, values: Point[], numbered: boolean = false) {
    if (values && values.length > 0) {
      if (title) { Row() { heading(title) }.margin({ top: 24 }) }
      ForEach(values, (p: Point, i: number) => {
        Row({ space: 8 }) {
          if (!this.mobile || numbered) { Text(numbered ? (i + 1) + '.' : '•').fontSize(16).lineHeight(28).fontColor($r('app.color.dim')) }
          Text() {
            Span(p.text)
            if (!this.mobile && typeof p.t === 'number') {
              Span('  ' + clock(p.t)).fontSize(14).fontFamily('monospace').fontColor($r('app.color.dim')).onClick(() => this.play(p.t))
            }
          }.layoutWeight(1).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
          if (this.mobile && typeof p.t === 'number') { this.timeLink(p.t) }
        }.width('100%').alignItems(VerticalAlign.Top)
      })
    }
  }
  private taskStatus(t: Todo, status: string): void {
    this.work(async () => {
      await this.store.call<boolean>('todo', { index: t.id, value: status })
      this.removed = status === 'dismissed' ? t : undefined
      await this.refresh()
    })
  }
  @Builder
  notes() {
    Scroll() {
      Column({ space: 24 }) {
        if (this.detail?.notes) {
          Text(this.detail!.notes!.summary).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
          if (this.detail!.notes!.polished) {
            Row() { heading($r('app.string.polished')) }.margin({ top: 24 })
            Text(this.detail!.notes!.polished).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
          }
          if (this.detail!.notes!.topics?.length) { Row() { heading($r('app.string.topics')) }.margin({ top: 24 }) }
          ForEach(this.detail!.notes!.topics || [], (topic: Topic, index: number) => {
            Column({ space: 8 }) {
              Row({ space: 12 }) {
                if (!this.mobile) { Text(clock(topic.start)).fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.accent'))
                  .onAreaChange((_, area: Area) => { if (!index) { this.targets.set(2, area) } }) }
                Text(topic.title).layoutWeight(1).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                if (this.mobile) { this.timeLink(topic.start) }
              }.width('100%').onClick(() => this.play(topic.start))
              if (topic.summary) { Text(topic.summary).fontSize(16).lineHeight(28).fontColor($r('app.color.dim')).copyOption(CopyOptions.LocalDevice) }
              this.points('', topic.points)
              if (topic.fishbone) {
                caption($r('app.string.analysis'))
                Text(topic.fishbone.question).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
                ForEach(topic.fishbone.branches || [], (cause: Cause) => {
                  Row({ space: 8 }) {
                    if (typeof cause.t === 'number') { Text(clock(cause.t)).fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.accent')).onClick(() => this.play(cause.t)) }
                    Text([cause.label, cause.detail].join('  ')).fontSize(16).lineHeight(28).layoutWeight(1).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
                  }.width('100%')
                })
              }
            }.alignItems(HorizontalAlign.Start).width('100%')
          })
          this.points(this.detail!.conclusions, this.detail!.notes!.conclusions, true)
          if (this.detail!.todos.length) { Row() { heading($r('app.string.todos')) }.margin({ top: 24 }) }
          ForEach(this.detail!.todos, (task: Todo) => {
            TaskRow({ mobile: this.mobile, task: task, owner: this.config.owner || '', change: (v: string) => this.taskStatus(task, v), open: (n: number) => {
              if (n >= 0) { this.play(n) }
            } })
          })
          if (this.removed) {
            Row({ space: 8 }) {
              caption($r('app.string.dismissed'))
              action($r('app.string.undo'), () => this.taskStatus(this.removed!, this.removed!.status))
            }
          }
          this.points(this.detail!.questions, this.detail!.notes!.questions)
          if (this.detail!.notes!.terms?.length) { Row() { heading($r('app.string.terms')) }.margin({ top: 24 }) }
          ForEach(this.detail!.notes!.terms || [], (term: Term) => {
            Column({ space: 4 }) {
              Text(term.name).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
              if (term.note) { caption(term.note) }
              if (term.heard?.length) {
                caption($r('app.string.misheard', term.heard.join(' · ')))
                action($r('app.string.correct'), () => this.work(async () => {
                  for (const heard of term.heard) { await this.store.call<Object>('correct', { id: this.recID, was: heard, value: term.name }) }
                  await this.refresh()
                }))
              }
            }.alignItems(HorizontalAlign.Start)
          })
        } else {
          if (this.config.llm.url) { caption($r('app.string.no_notes')) }
          else { signal($r('app.string.no_model'), 'info') }
        }
        if (this.detail!.lines.length) {
          destination(this.config.llm.privacy)
          action(!this.config.llm.url ? $r('app.string.go_settings') : this.config.llm.consent ? (this.detail?.notes ? $r('app.string.regenerate') : $r('app.string.generate')) : $r('app.string.model_review_action'), () => this.request('notes'), true, () => !this.busy)
        } else if (!this.wide) {
          action($r('app.string.transcribe'), () => { this.tab = 0 })
        }
      }.alignItems(this.detail?.notes ? HorizontalAlign.Start : HorizontalAlign.Center).width('100%')
        .padding({ top: this.detail?.notes ? 0 : 48, bottom: 24, right: this.mobile && !this.wide ? 8 : 16 })
    }.layoutWeight(1).width('100%').align(Alignment.TopStart)
  }
  private insightLabel(kind: string): Resource {
    if (kind === 'sprout') { return $r('app.string.sprout') }
    if (kind === 'critique') { return $r('app.string.critique') }
    return kind === 'polish' ? $r('app.string.polish') : $r('app.string.interrogate')
  }
  private generate(kind: string, confirmed: boolean = false): void {
    const model = this.config.insight || this.config.llm
    if (!model.url || !model.consent) { this.settings(); return }
    const previous = this.detail?.insights.find(i => i.kind === kind)
    if (previous && !confirmed) {
      this.getUIContext().showAlertDialog({ title: this.insightLabel(kind), message: $r('app.string.again_insight'),
        primaryButton: { value: $r('app.string.previous_insight'), action: () => this.insightScroll.scrollTo({
          xOffset: 0, yOffset: this.insightScroll.currentOffset().yOffset + this.getUIContext().px2vp(
            this.getUIContext().getComponentUtils().getRectangleById('insight-' + previous.id).windowOffset.y -
            this.getUIContext().getComponentUtils().getRectangleById('insights').windowOffset.y)
        }) }, secondaryButton: { value: $r('app.string.regenerate'), action: () => this.generate(kind, true) } })
      return
    }
    this.work(async () => {
      await this.store.call<Insight>('insight', { id: this.recID, value: kind })
      await this.refresh()
    })
  }
  private removeInsight(item: Insight): void {
    this.getUIContext().showAlertDialog({ title: this.insightLabel(item.kind), message: $r('app.string.remove'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.remove'), action: () => this.work(async () => {
        await this.store.call<boolean>('dropInsight', { id: this.recID, index: item.id })
        await this.refresh()
      }) } })
  }
  @Builder
  insights() {
    Scroll(this.insightScroll) {
      Column({ space: 16 }) {
        if (this.config.insight?.url && !this.config.insight.consent) {
          action($r('app.string.model_review_action'), this.settings)
        } else if (this.config.insight?.url) {
          destination(this.config.insight.privacy)
          Flex({ wrap: FlexWrap.Wrap }) {
            ForEach(['sprout', 'critique', 'interrogate', 'polish'], (kind: string) => {
              Button(this.insightLabel(kind), { type: ButtonType.Normal }).constraintSize({ minHeight: this.mobile ? 44 : 36 }).fontSize(14).maxFontScale(1.5).borderRadius(8)
                .padding({ left: 12, right: 12, top: 6, bottom: 6 }).fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).margin({ right: 8, bottom: 8 })
                .onClick(() => this.generate(kind))
            })
          }.width('100%')
        } else {
          Column({ space: 16 }) {
            signal($r('app.string.no_model'), 'info')
            action($r('app.string.go_settings'), this.settings)
          }.width('100%').padding({ top: 48 })
        }
        ForEach(this.detail!.insights, (item: Insight) => {
          Row() {
            heading(this.insightLabel(item.kind))
            Blank()
            icon($r('app.media.ic_copy'), $r('app.string.copy'), () => this.work(() => this.copy(item.content)))
            action($r('app.string.remove'), () => this.removeInsight(item))
          }.width('100%').id('insight-' + item.id)
          caption([displayDate(item.created_at), item.model].join(' · '))
          Text(item.content.replace(/\[\[cite:[^\]]+\]\]/g, '').replace(/^#+ /gm, '').replace(/\*\*/g, ''))
            .fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
          ForEach(Object.keys(item.refs || {} as Record<string, Reference>).map((key: string) => item.refs[key]), (ref: Reference) => {
            if ((!ref.rec_id || ref.rec_id === this.recID) && typeof ref.t === 'number') {
              Text(clock(ref.t) + '  ' + (ref.text || '')).fontFeature('"tnum" 1').fontColor($r('app.color.accent')).fontSize(14).onClick(() => this.play(ref.t))
            } else if (ref.title || ref.text) { caption(ref.title || ref.text || '') }
          })
        })
      }.alignItems(HorizontalAlign.Start).width('100%')
    }.id('insights').align(Alignment.TopStart).width('100%').layoutWeight(1).enabled(!this.busy)
  }
  @Builder
  tabsRow() {
    Scroll() {
      Row({ space: 4 }) {
        this.choice($r('app.string.notes'), 1)
        if (this.detail!.topics?.length) { this.choice($r('app.string.mind_map'), 3) }
        if (this.detail!.lines.length) {
          this.choice($r('app.string.insight'), 4)
          this.choice($r('app.string.ask'), 2)
        }
        if (!this.wide) { this.choice($r('app.string.transcript'), 0) }
      }
    }.width('100%').scrollable(ScrollDirection.Horizontal).align(Alignment.Start).constraintSize({ minHeight: 36 }).enabled(!this.busy)
  }
  @Builder
  notesPane() {
    if (this.tab === 4) { this.insights() }
    else if (this.tab === 3 && this.detail?.topics?.length) {
      TopicTree({ mobile: this.mobile, topics: this.detail!.topics!, jump: (point: LivePoint) => this.play(point.start) })
    } else if (this.tab === 2 && this.detail!.lines.length) {
      Questions({ mobile: this.mobile, chat: this.conversation, store: this.store, model: this.config.ask || this.config.llm, recording: this.recID,
        settings: this.settings, open: (_id: string, t: number) => { if (t >= 0) { this.play(t) } } })
    } else { this.notes() }
  }
  @Builder
  choice(title: Resource, value: number) {
    Button(title, { type: ButtonType.Normal }).fontSize(14).maxFontScale(1.4).constraintSize({ minHeight: 32 }).padding({ left: 12, right: 12, top: 6, bottom: 6 }).borderRadius(8).fontColor($r('app.color.ink'))
      .backgroundColor(value === (this.wide && this.tab === 0 ? 1 : this.tab) ? $r('app.color.fill') : Color.Transparent).onClick(() => { this.tab = value })
  }
  @State smallHeight: boolean = false
  private pages: SegmentButtonV2Items = new SegmentButtonV2Items([{ text: $r('app.string.notes') }, { text: $r('app.string.transcript') }])
  private withMap: SegmentButtonV2Items = new SegmentButtonV2Items([{ text: $r('app.string.notes') }, { text: $r('app.string.transcript') }, { text: $r('app.string.mind_map') }])
  private summaryPages: SegmentButtonV2Items = new SegmentButtonV2Items([{ text: $r('app.string.notes') }, { text: $r('app.string.mind_map') }])
  @Builder
  timeLink(value: number) {
    Text(clock(value)).fontSize(14).maxFontScale(1.4).fontFamily('Geist Mono').lineHeight(28).fontColor($r('app.color.accent'))
      .responseRegion({ x: -4, y: -8, width: '120%', height: 44 }).onClick(() => this.play(value))
  }
  @Builder
  gaps() {
    if (this.detail?.interruptions?.length) {
      Button($r('app.string.gap_count', String(this.detail!.interruptions!.length))).constraintSize({ minHeight: 44 }).fontSize(14)
        .maxFontScale(1.5).fontColor($r('app.color.accent')).backgroundColor(Color.Transparent).padding(0)
        .onClick(() => {
          const ctx = this.getUIContext().getHostContext()!
          const message = this.detail!.interruptions!.map(gap => {
            const start = new Date(1000 * gap.interrupted).toLocaleString(language())
            const time = clock(gap.frame / 16000)
            return gap.resumed === undefined ? ctx.resourceManager.getStringSync($r('app.string.gap_open').id, time, start) :
              ctx.resourceManager.getStringSync($r('app.string.gap_range').id, time, start, new Date(1000 * gap.resumed).toLocaleString(language()))
          }).join('\n')
          this.getUIContext().showAlertDialog({ message: message, confirm: { value: $r('app.string.guide_end'), action: () => {} } })
        })
    }
  }
  @Builder
  mobileHeader() {
    Row() {
      touchIcon($r('app.media.ic_chevronleft'), $r('app.string.back'), () => { if (!this.leave()) { this.back() } })
      if (this.smallHeight) {
        Text(this.detail!.item.title).maxFontScale(1.35).fontWeight(FontWeight.Medium).fontSize(16).maxLines(1).layoutWeight(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink'))
        if (this.detail!.item.silent_sample) { Text($r('app.string.silent_sample')).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.dim')) }
      } else { Blank() }
      if (this.detail?.undo && !this.editingActive()) {
        touchIcon($r('app.media.ic_undo'), $r('app.string.undo_edit'), () => this.undo())
      }
      if (this.detail!.lines.length && !this.editingActive()) {
        touchIcon($r('app.media.ic_search'), $r('app.string.find_text'), () => this.toggleSearch(!this.searching))
      }
      Button({ type: ButtonType.Circle }) { Image($r('app.media.ic_more')).width(22).height(22) }
        .width(44).height(44).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.more')).bindMenu(this.menu)
        .enabled(!this.editingActive() && !this.busy)
    }.width('100%')
    if (this.renaming) {
      Column({ space: 8 }) {
        TextInput({ text: this.title }).width('100%').constraintSize({ minHeight: 44 }).onChange(s => { this.title = s })
        Row({ space: 8 }) {
          action($r('app.string.cancel'), () => { this.renaming = false })
          action($r('app.string.save'), () => this.work(async () => {
            await this.store.call<boolean>('rename', { id: this.recID, value: this.title }); this.renaming = false; await this.refresh()
          }), true, () => !!this.title.trim())
        }
      }.width('100%').alignItems(HorizontalAlign.End)
    } else if (this.classifying) {
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        Select(this.kinds.map((k: Kind): SelectOption => ({ value: k.name })))
          .value(this.kinds.find(k => k.id === this.kind)?.name || $r('app.string.kind')).constraintSize({ minHeight: 44 }).onSelect(i => { this.kind = this.kinds[i].id })
        TextInput({ text: this.tagsText, placeholder: $r('app.string.tag_hint') }).constraintSize({ minHeight: 44, minWidth: 160 }).flexGrow(1).fontSize(16)
          .fontColor($r('app.color.ink')).onChange(v => { this.tagsText = v })
      }.width('100%')
      Row({ space: 12 }) {
        action($r('app.string.cancel'), () => { this.classifying = false })
        action($r('app.string.save'), () => this.work(async () => {
          await this.store.call<boolean>('classify', { id: this.recID, value: this.kind, values: splitNames(this.tagsText) })
          this.classifying = false; await this.refresh()
        }), true)
      }
    } else if (!this.smallHeight && !this.editingActive() && !this.searching) {
      Column({ space: 8 }) {
        Text(this.detail!.item.title).fontSize(20).maxFontScale(1.6).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
          .maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis })
        if (this.detail!.item.silent_sample) { Text($r('app.string.silent_sample')).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.dim')) }
        Text([displayDate(this.detail!.item.date), this.detail!.item.minutes].join(' · ')).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.dim'))
        this.gaps()
        if (this.participants().length) { this.participantsBar() }
      }.alignItems(HorizontalAlign.Start).width('100%')
    }
  }
  @Builder
  seekBar() {
    Slider({ min: 0, max: this.detail!.item.duration, value: this.seconds, step: 0.1 })
      .selectedColor($r('app.color.accent')).trackColor($r('app.color.selected')).width('100%')
      .onChange((v: number, mode: SliderChangeMode) => {
        this.seconds = v
        if (mode === SliderChangeMode.End || mode === SliderChangeMode.Click) {
          this.follow = true; this.playingLine = -1; this.player.seek(v)
          if (this.wide || this.tab === 0) { this.locate(v) }
        }
      })
  }
  @Builder
  mobilePlayer() {
    Column() {
      if (!this.smallHeight) { this.seekBar() }
      Row({ space: 4 }) {
        Text(clock(this.seconds)).fontFamily('Geist Mono').fontSize(14).maxFontScale(1.3).fontColor($r('app.color.ink'))
        if (this.smallHeight) { Column() { this.seekBar() }.layoutWeight(1) } else { Blank() }
        touchIcon($r('app.media.ic_backward15seconds'), $r('app.string.rewind'), () => this.skip(-15))
        Button({ type: ButtonType.Circle }) {
          Image(this.state === 'playing' ? $r('app.media.ic_pause_solid') : $r('app.media.ic_play_solid')).width(20).height(20)
            .supportSvg2(true).colorFilter(Color.White)
        }.width(48).height(48).padding(0).backgroundColor('#0071E3').onClick(() => this.play())
          .accessibilityText(this.state === 'playing' ? $r('app.string.pause') : $r('app.string.play'))
        touchIcon($r('app.media.ic_forward15seconds'), $r('app.string.forward'), () => this.skip(15))
        Blank()
        Text(clock(this.detail!.item.duration)).fontFamily('Geist Mono').fontSize(14).maxFontScale(1.3).fontColor($r('app.color.ink'))
      }.width('100%')
    }.width('100%').constraintSize({ maxWidth: 720 }).padding({ left: 8, right: 8, bottom: 8 })
      .enabled(['prepared', 'playing', 'paused', 'completed'].includes(this.state))
  }
  private playbackKey(event: KeyEvent): boolean {
    if (event.type !== KeyType.Down || this.editingActive() || this.renaming || this.renameID >= 0 || this.searching || !this.detail?.audio) { return false }
    if (event.keyCode === KeyCode.KEYCODE_SPACE) { this.play() }
    else if (event.keyCode === KeyCode.KEYCODE_DPAD_LEFT) { this.skip(-15) }
    else if (event.keyCode === KeyCode.KEYCODE_DPAD_RIGHT) { this.skip(15) }
    else { return false }
    return true
  }
  @Builder
  handheld() {
    Column({ space: this.smallHeight ? 4 : 16 }) {
      if (this.detail) { this.mobileHeader() }
      if (this.busy) { LoadingProgress().width(24).height(24) }
      if (this.transcribing()) {
        Row({ space: 12 }) {
          if (this.transcriptions.progressOf(this.recID) >= 0) {
            Progress({ value: this.transcriptions.progressOf(this.recID), total: 100, type: ProgressType.Linear })
              .color($r('app.color.accent')).backgroundColor($r('app.color.selected')).layoutWeight(1)
            Text(String(this.transcriptions.progressOf(this.recID)) + '%').fontSize(14).maxFontScale(1.4).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
          } else {
            LoadingProgress().height(20).width(20).color($r('app.color.accent'))
            Text(this.transcriptions.textOf(this.recID) || $r('app.string.transcribing')).layoutWeight(1).maxLines(2).fontSize(14).fontColor($r('app.color.dim'))
          }
          action($r('app.string.cancel'), () => this.transcriptions.cancel(this.recID))
        }.width('100%')
      }
      if (this.error || (this.transcriptions.revision >= 0 && this.transcriptions.errorOf(this.recID))) {
        signal(this.error || this.transcriptions.errorOf(this.recID), 'error')
      }
      if (this.detail) {
        if (this.tab === 2 || this.tab === 4) {
          heading(this.tab === 2 ? $r('app.string.ask_recording') : $r('app.string.insight'))
          this.notesPane()
        } else if (this.wide && !this.editingActive()) {
          Row({ space: 32 }) {
            Column({ space: 16 }) {
              if (this.detail!.topics?.length) {
                segments(this.summaryPages, () => this.tab === 3 ? 1 : 0, i => { this.tab = i ? 3 : 1 })
              } else { heading($r('app.string.notes')) }
              this.notesPane()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
            Column({ space: 16 }) {
              heading($r('app.string.transcript'))
              this.transcript()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
          }.layoutWeight(1).width('100%')
        } else {
          if (!this.editingActive()) {
            segments(this.detail!.topics?.length ? this.withMap : this.pages, () => this.tab === 3 ? 2 : this.tab === 0 ? 1 : 0,
              i => { this.tab = [1, 0, 3][i] })
          }
          if (this.tab === 0 || this.editingActive()) { this.transcript() } else { this.notesPane() }
        }
        if (this.detail!.audio && !this.editingActive()) { this.mobilePlayer() }
      }
    }.width('100%').height('100%').padding({ left: 24, right: 24, top: 8, bottom: 8 })
      .focusable(true).defaultFocus(true).onKeyEventDispatch(event => this.playbackKey(event))
      .keyboardShortcut('F', [ModifierKey.CTRL], () => this.toggleSearch(true))
      .onAreaChange((_, area) => {
        this.wide = splitMobilePage(area)
        this.smallHeight = Number(area.height) < 540
      })
  }
  build() {
    if (this.mobile) { this.handheld() } else { this.desktop() }
  }
  @Builder
  desktop() {
    Column({ space: this.wide ? 32 : 16 }) {
      if (this.detail) {
        Column({ space: this.wide ? 12 : 8 }) {
          this.header()
          if (!this.renaming && (this.wide || !this.editingActive())) {
            Row({ space: 4 }) {
              if (this.detail!.item.silent_sample) {
                Text($r('app.string.silent_sample')).fontSize(14).fontColor($r('app.color.dim'))
                Text('·').fontSize(14).fontColor($r('app.color.dim'))
              }
              Text([this.recorded(), this.detail!.item.minutes].join(' · ')).fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
              if (!this.detail!.audio) { Text($r('app.string.no_audio')).fontSize(14).fontColor($r('app.color.dim')) }
            }
            if (!this.classifying) {
              Facets({ item: this.detail!.item, kinds: this.kinds, tags: this.tags, detail: true, profile: this.profile, moveMenu: () => { this.filing = !this.filing },
                edit: () => { this.kind = this.detail!.item.kind; this.tagsText = this.detail!.item.tags.join(', '); this.classifying = true } })
            }
          }
        }.alignItems(HorizontalAlign.Start).width('100%')
        if (this.filing) {
          Row({ space: 8 }) {
            if (this.folders.length) {
              Select(this.folders.map((f: Folder): SelectOption => ({ value: f.path })).concat([{ value: $r('app.string.unfiled') }]))
                .value(this.detail!.item.folder || $r('app.string.unfiled')).constraintSize({ maxWidth: '32%' })
                .onSelect(i => { this.filing = false; this.move(this.folders[i]?.path || '') })
            }
            TextInput({ text: this.newFolder, placeholder: $r('app.string.new_folder') }).height(40).layoutWeight(1)
              .onChange(s => { this.newFolder = s })
            action($r('app.string.cancel'), () => { this.filing = false })
            action($r('app.string.add'), () => this.work(async () => {
              const path = await this.store.call<string>('newFolder', { value: this.newFolder })
              await this.store.call<boolean>('move', { id: this.recID, folder: path })
              this.newFolder = ''; this.filing = false; await this.refresh()
            }), true, () => !!this.newFolder.trim())
          }.width('100%')
        }
        if (this.detail!.stale && !this.busy) {
          Row({ space: 8 }) {
            caption($r('app.string.changed'))
            action($r('app.string.regenerate'), () => this.request('notes'))
          }
        }
        if (this.classifying) {
          Row({ space: 8 }) {
            Select(this.kinds.map((k: Kind): SelectOption => ({ value: k.name })))
              .value(this.kinds.find(k => k.id === this.kind)?.name || $r('app.string.kind')).onSelect(i => { this.kind = this.kinds[i].id })
            TextInput({ text: this.tagsText, placeholder: $r('app.string.tag_hint') }).height(40).layoutWeight(1).fontSize(14)
              .borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.tagsText = v })
            action($r('app.string.cancel'), () => { this.classifying = false })
            action($r('app.string.save'), () => this.work(async () => {
              await this.store.call<boolean>('classify', { id: this.recID, value: this.kind, values: splitNames(this.tagsText) })
              this.classifying = false; await this.refresh()
            }), true)
          }.width('100%')
        }
        if (!this.wide && !this.editingActive()) {
          this.tabsRow()
        }
      }
      if (this.busy) {
        Row({ space: 12 }) {
          LoadingProgress().height(20).width(20).color($r('app.color.accent'))
          Text($r('app.string.loading')).layoutWeight(1).maxLines(2).fontSize(14).fontColor($r('app.color.dim'))
        }.width('100%')
      }
      if (this.transcribing()) {
        Row({ space: 12 }) {
          if (this.transcriptions.progressOf(this.recID) >= 0) {
            Progress({ value: this.transcriptions.progressOf(this.recID), total: 100, type: ProgressType.Linear })
              .color($r('app.color.accent')).backgroundColor($r('app.color.selected')).layoutWeight(1)
            Text(String(this.transcriptions.progressOf(this.recID)) + '%').fontSize(14).maxFontScale(1.4).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
          } else {
            LoadingProgress().height(20).width(20).color($r('app.color.accent'))
            Text(this.transcriptions.textOf(this.recID) || $r('app.string.transcribing')).layoutWeight(1).maxLines(2).fontSize(14).fontColor($r('app.color.dim'))
          }
          action($r('app.string.cancel'), () => this.transcriptions.cancel(this.recID))
        }.width('100%')
      }
      if (this.error || (this.transcriptions.revision >= 0 && this.transcriptions.errorOf(this.recID))) {
        signal(this.error || this.transcriptions.errorOf(this.recID), 'error')
      }
      if (this.detail) {
        if (this.wide) {
          Row({ space: 48 }) {
            Column({ space: 32 }) {
              this.tabsRow()
              this.notesPane()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
            Column({ space: 32 }) {
              this.transcript()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
          }.layoutWeight(1).width('100%')
        } else if (this.tab === 0) { this.transcript() }
        else { this.notesPane() }
        if (this.detail!.audio && !this.editingActive()) {
          Row({ space: 12 }) {
            if (this.showSkip) { icon($r('app.media.ic_backward15seconds'), $r('app.string.rewind'), () => this.skip(-15)) }
            Button({ type: ButtonType.Circle }) {
              Image(this.state === 'playing' ? $r('app.media.ic_pause_solid') : $r('app.media.ic_play_solid')).width(18).height(18).supportSvg2(true).colorFilter(Color.White)
            }.width(40).height(40).padding(0).backgroundColor('#0071E3').onClick(() => this.play())
              .accessibilityText(this.state === 'playing' ? $r('app.string.pause') : $r('app.string.play'))
            if (this.showSkip) { icon($r('app.media.ic_forward15seconds'), $r('app.string.forward'), () => this.skip(15)) }
            Text(clock(this.seconds) + ' / ' + clock(this.detail!.item.duration)).fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.dim'))
            Slider({ min: 0, max: this.detail!.item.duration, value: this.seconds, step: 0.1 }).layoutWeight(1)
              .blockColor($r('app.color.accent')).selectedColor($r('app.color.accent')).trackColor($r('app.color.selected'))
              .blockSize({ width: 12, height: 12 })
              .onChange((value: number, mode: SliderChangeMode) => {
                this.seconds = value
                if (mode === SliderChangeMode.End || mode === SliderChangeMode.Click) { this.player.seek(value) }
              })
            Button(String(this.speed) + '×', { type: ButtonType.Normal }).fontSize(14).height(36).width(56).borderRadius(8).padding(0)
              .backgroundColor(Color.Transparent).fontColor($r('app.color.dim')).onClick(() => {
                const rates = [1, 1.25, 1.5, 2]
                const next = rates[(rates.indexOf(this.speed) + 1) % rates.length]
                try { this.player.speed(next); this.speed = next } catch (_) { this.error = $r('app.string.play_failed') }
              })
          }.width('100%').height(64).backgroundColor($r('app.color.fill')).borderRadius(24).padding({ left: 8, right: 16 })
            .enabled(['prepared', 'playing', 'paused', 'completed'].includes(this.state))
        }
      }
    }.height('100%').width('100%').alignItems(HorizontalAlign.Start)
      .keyboardShortcut('F', [ModifierKey.CTRL], () => this.toggleSearch(true))
      .keyboardShortcut(FunctionKey.DPAD_LEFT, [ModifierKey.ALT], () => this.skip(-15))
      .keyboardShortcut(FunctionKey.DPAD_RIGHT, [ModifierKey.ALT], () => this.skip(15))
      .onAreaChange((_, area) => { this.wide = Number(area.width) >= 684; this.showSkip = Number(area.width) >= 524 })
  }
}

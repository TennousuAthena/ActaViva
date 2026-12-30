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
import { LocalSpeech, transcribeWithFallback } from './Speech'
import { Store, Models, Detail, Folder, Line, Topic, Point, Term, Cause, Todo, Hit, displayDate, clock } from './Store'
import { exportDocument } from './Documents'
import { marked, signal, destination, action, caption, heading, icon } from './Controls'

interface Corrections { lines: number; recordings: number; corrections: number[] }
@Component
export struct Recording {
  @Consume targets: GuideTargets
  store: Store = new Store()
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
  private transcriptScroll: Scroller = new Scroller()
  private player: Player = new Player()
  private gone: boolean = false
  private local?: LocalSpeech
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
  @State progress: string = ''
  @State recognizing: boolean = false
  aboutToAppear(): void {
    this.guideTab()
    this.work(async () => {
      await this.refresh()
      if (!this.gone && this.initialTime >= 0) { this.locate(this.initialTime) }
      if (!this.gone && this.detail?.audio) {
        await this.player.open(this.detail.audio, (n: number) => { this.seconds = n }, (s: string) => {
          this.state = s
          if (s === 'prepared' && this.initialTime >= 0 && !this.gone) {
            this.play(this.initialTime)
            this.initialTime = -1
          }
          if (s === 'error') { this.error = $r('app.string.play_failed') }
        })
      }
    })
  }
  aboutToDisappear(): void {
    this.gone = true
    clearTimeout(this.findTimer)
    this.local?.close()
    this.local = undefined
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
    if (!this.wide) { this.tab = 0 }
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
    if (active && !this.wide) { this.tab = 0 }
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
  private skip(seconds: number): void {
    if (!this.detail?.audio || this.editing >= 0 || !['playing', 'prepared', 'paused', 'completed'].includes(this.state)) { return }
    this.seconds = Math.min(this.detail.item.duration, Math.max(0, this.seconds + seconds))
    this.player.seek(this.seconds)
    this.locate(this.seconds)
  }
  private play(seconds?: number): void {
    if (seconds !== undefined) { this.locate(seconds) }
    if (!this.detail?.audio) { return }
    try {
      if (seconds !== undefined) {
        this.player.seek(seconds)
        if (this.state === 'playing') { return }
      }
      this.player.toggle().catch(() => { this.error = $r('app.string.play_failed') })
    } catch (_) { this.error = $r('app.string.play_failed') }
  }
  private async recognize(): Promise<void> {
    if (!LocalSpeech.allows(this.config.language)) { this.error = $r('app.string.mandarin_unsupported'); return }
    const local = new LocalSpeech((text: string) => { this.progress = text })
    this.local = local
    this.recognizing = true
    try {
      const lines = await local.file(this.detail!.audio)
      if (!this.gone && this.local === local && lines.length > 0) {
        await this.store.call<boolean>('lines', { id: this.recID, lines: lines })
        await this.refresh()
      } else if (this.local) { this.error = $r('app.string.asr_failed') }
    } catch (_) { if (this.local) { this.error = $r('app.string.asr_failed') } }
    finally { this.local = undefined; this.recognizing = false; this.progress = '' }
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
  private request(method: string, confirmed: boolean = false): void {
    const asr = method === 'transcribe'
    const service = asr ? this.config.asr : this.config.llm
    if (!service.url || !service.consent) { this.settings(); return }
    if (!asr && this.detail?.notes && !confirmed) {
      this.getUIContext().showAlertDialog({ title: $r('app.string.again_notes'), message: $r('app.string.replace_notes'),
        primaryButton: { value: $r('app.string.cancel'), action: () => {} },
        secondaryButton: { value: $r('app.string.regenerate'), action: () => this.request(method, true) } })
      return
    }
    this.work(async () => {
      if (asr) {
        await transcribeWithFallback(this.store, this.recID, async () => {
          if (this.gone) { return }
          this.getUIContext().getPromptAction().showToast({ message: $r('app.string.using_system') })
          await this.recognize()
        })
      } else {
        await this.store.call<boolean>(method, { id: this.recID })
      }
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
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.title = this.detail!.item.title; this.renaming = true })
      MenuItem({ content: $r('app.string.kinds') }).onClick(() => {
        this.kind = this.detail!.item.kind; this.tagsText = this.detail!.item.tags.join(', '); this.classifying = true
      })
      if (this.folders.length > 0) {
        MenuItem({ content: $r('app.string.move'), builder: () => { this.moveMenu() } })
      }
      if (this.detail?.undo) {
        MenuItem({ content: $r('app.string.undo_edit') }).onClick(() => this.undo())
      }
      MenuItem({ content: $r('app.string.export_file'), builder: () => { this.exportMenu() } })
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
    }.width('100%').height(36)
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
        TextInput({ text: this.speakerName, placeholder: $r('app.string.name') }).height(36).layoutWeight(1)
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
              Text(this.speakerLabel(id)).fontSize(14).fontColor($r('app.color.ink')).maxLines(1)
            }.height(32).padding({ left: 8, right: 8 }).borderRadius(8).backgroundColor($r('app.color.fill'))
              .onClick(() => { this.speakerName = this.detail!.speakers[String(id)] || ''; this.renameID = id })
              .bindContextMenu(this.speakerMenu(id), ResponseType.RightClick)
              .onAreaChange((_, area: Area) => { if (i === 1) { this.targets.set(3, area) } })
          }, (id: number) => id + ':' + this.speakerLabel(id))
        }
      }.scrollable(ScrollDirection.Horizontal).width('100%').align(Alignment.Start).height(36)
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
          TextInput({ text: this.spelling, placeholder: $r('app.string.word') }).layoutWeight(1).height(40).onChange(s => { this.spelling = s })
          Select([{ value: $r('app.string.fix_recording') }, { value: $r('app.string.library') }]).selected(this.everywhere ? 1 : 0)
            .value(this.everywhere ? $r('app.string.library') : $r('app.string.fix_recording')).onSelect(i => { this.everywhere = i === 1 })
        }.width('100%')
        Row({ space: 6 }) {
          Checkbox().select(this.learn).onChange(v => { this.learn = v })
          Text($r('app.string.learn_word')).fontSize(14).fontColor($r('app.color.ink')).layoutWeight(1)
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
    if (!this.editingActive()) { this.participantsBar() }
    this.corrections()
    if (this.searching) { this.findBar() }
    if (!this.detail!.lines.length) {
      Column({ space: 16 }) {
        if (this.editing === 0) {
          this.editor()
        } else if (!this.busy) {
          if (this.detail!.item.pcm && !LocalSpeech.allows(this.config.language) && !this.config.asr.url) {
            signal($r('app.string.mandarin_unsupported'), 'info')
            action($r('app.string.asr_service'), () => this.settings(), true)
          }
          if (this.detail!.item.pcm && this.config.asr.url && this.config.languageSupport?.note) {
            signal(this.config.languageSupport.note, 'info')
          }
          if (LocalSpeech.supported() && LocalSpeech.allows(this.config.language) && this.detail!.item.pcm) {
            action($r('app.string.local_asr'), () => this.work(() => this.recognize()), true)
          }
          if (this.detail!.item.pcm && this.config.asr.url) {
            action(this.config.asr.consent ? this.config.asr.model || $r('app.string.transcribe') : $r('app.string.model_review_action'), () => this.request('transcribe'), !LocalSpeech.allows(this.config.language))
          }
          action($r('app.string.manual'), () => { this.draft = ''; this.editing = 0 })
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Start).padding({ top: this.editing === 0 ? 0 : 48 })
    } else {
      List({ scroller: this.transcriptScroll, space: 16 }) {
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
                  Text(clock(line.start)).fontSize(14).fontFamily('Geist').fontFeature('"tnum" 1')
                    .fontColor(this.state === 'playing' && this.seconds >= line.start && this.seconds < line.end ? $r('app.color.accent') : $r('app.color.dim'))
                    .lineHeight(24).onClick(() => this.play(line.start))
                }
                  Text() {
                    if (this.matches.length) { marked(line.text, this.matches.find(m => m.idx === line.idx)?.spans) }
                    else { Span(line.text) }
                  }.fontColor($r('app.color.ink')).fontSize(16).lineHeight(28).copyOption(CopyOptions.LocalDevice)
                    .onTextSelectionChange((start: number, end: number) => {
                      if (this.fixing || end <= start) { return }
                      const text = line.text.slice(start, end).trim()
                      this.selection = text.length <= 40 && !text.includes('\n') ? text : ''
                      this.selectionLine = line.idx
                    })
                    .priorityGesture(GestureGroup(GestureMode.Exclusive,
                      TapGesture({ count: 2 }).onAction(() => this.editLine(line)),
                      TapGesture().onAction(() => this.play(line.start))))
                    .bindContextMenu(this.editMenu(line), ResponseType.RightClick)
              }
            }.alignItems(HorizontalAlign.Start).width('100%').padding({ top: 6, bottom: 6, right: 16 }).borderRadius(8)
              .backgroundColor(this.highlighted === line.idx ? $r('app.color.tint') : Color.Transparent)
          }
        }, (line: Line) => line.idx + ':' + line.speaker + ':' + line.text)
      }.layoutWeight(1).width('100%').enabled(!this.busy)
    }
  }
  @Builder
  editMenu(line: Line) {
    Menu() {
      if (this.selection && this.selectionLine === line.idx && this.selection.length <= 24) {
        MenuItem({ content: $r('app.string.fix_selection') }).onClick(() => this.beginFix())
      }
      MenuItem({ content: $r('app.string.edit_line') }).onClick(() => this.editLine(line))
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
          Text(numbered ? (i + 1) + '.' : '•').fontSize(16).lineHeight(28).fontColor($r('app.color.dim'))
          Text() {
            Span(p.text)
            if (typeof p.t === 'number') {
              Span('  ' + clock(p.t)).fontSize(14).fontFamily('monospace').fontColor($r('app.color.dim')).onClick(() => this.play(p.t))
            }
          }.layoutWeight(1).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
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
                Text(clock(topic.start)).fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.accent'))
                  .onAreaChange((_, area: Area) => { if (!index) { this.targets.set(2, area) } })
                Text(topic.title).layoutWeight(1).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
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
            TaskRow({ task: task, owner: this.config.owner || '', change: (v: string) => this.taskStatus(task, v), open: (n: number) => {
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
        .padding({ top: this.detail?.notes ? 0 : 48, bottom: 24, right: 16 })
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
              Button(this.insightLabel(kind), { type: ButtonType.Normal }).height(36).fontSize(14).borderRadius(8)
                .fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).margin({ right: 8, bottom: 8 })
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
    }.width('100%').scrollable(ScrollDirection.Horizontal).align(Alignment.Start).height(36).enabled(!this.busy)
  }
  @Builder
  notesPane() {
    if (this.tab === 4) { this.insights() }
    else if (this.tab === 3 && this.detail?.topics?.length) {
      TopicTree({ topics: this.detail!.topics!, jump: (point: LivePoint) => this.play(point.start) })
    } else if (this.tab === 2 && this.detail!.lines.length) {
      Questions({ chat: this.conversation, store: this.store, model: this.config.ask || this.config.llm, recording: this.recID,
        settings: this.settings, open: (_id: string, t: number) => { if (t >= 0) { this.play(t) } } })
    } else { this.notes() }
  }
  @Builder
  choice(title: Resource, value: number) {
    Button(title, { type: ButtonType.Normal }).fontSize(14).height(32).borderRadius(8).fontColor($r('app.color.ink'))
      .backgroundColor(value === (this.wide && this.tab === 0 ? 1 : this.tab) ? $r('app.color.fill') : Color.Transparent).onClick(() => { this.tab = value })
  }
  build() {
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
          Text(this.progress || $r('app.string.loading')).layoutWeight(1).maxLines(2).fontSize(14).fontColor($r('app.color.dim'))
          if (this.recognizing) { action($r('app.string.cancel'), () => { this.local?.close(); this.local = undefined }) }
        }.width('100%')
      }
      if (this.error) { signal(this.error, 'error') }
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

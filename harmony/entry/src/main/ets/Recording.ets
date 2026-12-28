import { TopicTree } from './Meeting'
import { splitNames } from './Words'
import { EditPart, Kind, LivePoint, Insight, Reference } from './Store'
import { common } from '@kit.AbilityKit'
import { Conversation, Questions } from './Questions'
import { Player } from './Audio'
import { LocalSpeech, transcribeWithFallback } from './Speech'
import { Store, Models, Detail, Folder, Line, Topic, Point, clock } from './Store'
import { exportDocument } from './Documents'
import { signal, destination, action, caption, heading, icon } from './Controls'

@Component
export struct Recording {
  store: Store = new Store()
  recID: string = ''
  initialTime: number = -1
  config: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  kinds: Kind[] = []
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
  @State tab: number = 0
  @State seconds: number = 0
  @State state: string = ''
  @State busy: boolean = false
  @State error: ResourceStr = ''
  @State conversation: Conversation = new Conversation()
  @State wide: boolean = false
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
    this.work(async () => {
      await this.refresh()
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
    this.local?.close()
    this.local = undefined
    this.player.close()
  }
  private async refresh(): Promise<void> {
    this.detail = await this.store.call<Detail>('detail', { id: this.recID })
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
  private play(seconds?: number): void {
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
    return id < 0 ? rm.getStringSync($r('app.string.unknown').id) : rm.getStringSync($r('app.string.speaker').id) + (id + 1)
  }
  private editLine(line: Line): void {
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
  private request(method: string): void {
    const asr = method === 'transcribe'
    const service = asr ? this.config.asr : this.config.llm
    if (!service.url || !service.consent) { this.settings(); return }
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
  @Builder
  menu() {
    Menu() {
      MenuItem({ content: $r('app.string.kinds') }).onClick(() => {
        this.kind = this.detail!.item.kind; this.tagsText = this.detail!.item.tags.join(', '); this.classifying = true
      })
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.title = this.detail!.item.title; this.renaming = true })
      if (this.folders.length > 0) {
        MenuItem({ content: $r('app.string.move'), builder: () => { this.moveMenu() } })
      }
      if (this.detail?.undo) {
        MenuItem({ content: $r('app.string.undo') }).onClick(() => this.work(async () => {
          await this.store.call<number>('undo', { id: this.recID }); this.editing = -1; await this.refresh()
        }))
      }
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
  @Builder
  header() {
    Row({ space: 8 }) {
      icon($r('app.media.ic_arrowleft'), $r('app.string.back'), () => this.back())
      if (this.renaming) {
        TextInput({ text: this.title }).layoutWeight(1).height(36).borderRadius(8).onChange(s => { this.title = s })
        action($r('app.string.save'), () => this.work(async () => {
          await this.store.call<boolean>('rename', { id: this.recID, value: this.title }); this.renaming = false; await this.refresh()
        }), true, () => !!this.title.trim())
        action($r('app.string.cancel'), () => { this.renaming = false })
      } else {
        Text(this.detail!.item.title).layoutWeight(1).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
          .fontSize(18).fontFamily('Geist').fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
        icon($r('app.media.ic_documentdownload'), $r('app.string.export_file'), () => this.work(() => this.exportFile()))
        Button('•••', { type: ButtonType.Normal }).width(40).height(36).padding(0).backgroundColor(Color.Transparent)
          .fontColor($r('app.color.ink')).bindMenu(this.menu)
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
      if (line) {
        ForEach(this.parts, (_: EditPart, index: number) => {
          this.speakerChoice(index)
        }, (_: EditPart, index: number) => String(index))
        if (this.parts.length === 1) { caption($r('app.string.split_hint')) }
      }
      Row({ space: 8 }) {
        action($r('app.string.save'), () => this.work(() => this.apply(line)), true, () => !!this.draft.trim())
        action($r('app.string.cancel'), () => { this.editing = -1 })
      }
    }.width('100%').alignItems(HorizontalAlign.End)
  }
  @Builder
  transcript() {
    if (!this.detail!.lines.length) {
      Column({ space: 16 }) {
        if (this.editing === 0) {
          this.editor()
        } else if (!this.busy) {
          if (LocalSpeech.supported() && this.detail!.audio) {
            action($r('app.string.local_asr'), () => this.work(() => this.recognize()), true)
          }
          if (this.detail!.audio && this.config.asr.url) {
            action(this.config.asr.consent ? this.config.asr.model : $r('app.string.model_review_action'), () => this.request('transcribe'))
          }
          action($r('app.string.manual'), () => { this.draft = ''; this.editing = 0 })
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Center)
    } else {
      List({ scroller: this.transcriptScroll, space: 16 }) {
        ForEach(this.detail!.lines, (line: Line) => {
          ListItem() {
            Row({ space: 16 }) {
              Text(clock(line.start)).fontSize(14).fontFamily('Geist').fontColor(this.seconds >= line.start && this.seconds < line.end ? $r('app.color.accent') : $r('app.color.dim'))
                .lineHeight(26).onClick(() => this.play(line.start))
              Column({ space: 4 }) {
                if (this.editing === line.idx) {
                  this.editor(line)
                } else {
                  if (line.speaker >= 0) {
                    Text(this.speakerLabel(line.speaker)).fontSize(14).lineHeight(22).fontColor($r('app.color.dim'))
                      .onClick(() => this.editLine(line))
                  }
                  Text(line.text).fontColor($r('app.color.ink')).fontSize(16).lineHeight(26).copyOption(CopyOptions.InApp)
                    .gesture(TapGesture({ count: 2 }).onAction(() => this.editLine(line)))
                    .bindContextMenu(() => { this.editMenu(line) }, ResponseType.RightClick)
                }
              }.layoutWeight(1).alignItems(HorizontalAlign.Start)
            }.alignItems(VerticalAlign.Top).width('100%')
          }
        }, (line: Line) => line.idx + ':' + line.speaker + ':' + line.text)
      }.layoutWeight(1).width('100%').enabled(!this.busy)
    }
  }
  @Builder
  editMenu(line: Line) {
    Menu() {
      MenuItem({ content: $r('app.string.edit') }).onClick(() => this.editLine(line))
    }
  }
  @Builder
  points(title: Resource, values: Point[]) {
    if (values && values.length > 0) {
      heading(title)
      ForEach(values, (p: Point) => {
        Row({ space: 16 }) {
          if (typeof p.t === 'number' && this.detail!.audio) {
            Text(clock(p.t)).fontSize(14).fontColor($r('app.color.accent')).onClick(() => this.play(p.t))
          }
          Text(p.text).layoutWeight(1).fontSize(16).lineHeight(26).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
        }.width('100%')
      })
    }
  }
  @Builder
  notes() {
    Scroll() {
      Column({ space: 20 }) {
        if (this.detail?.notes) {
          Text(this.detail!.notes!.summary).fontSize(16).lineHeight(26).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
          ForEach(this.detail!.notes!.topics || [], (topic: Topic) => {
            Column({ space: 8 }) {
              Text(topic.title).fontSize(16).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink')).onClick(() => this.play(topic.start))
              Text(topic.summary).fontSize(16).lineHeight(26).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
            }.alignItems(HorizontalAlign.Start)
          })
          this.points($r('app.string.reasons'), this.detail!.notes!.conclusions)
          this.points($r('app.string.todos'), this.detail!.notes!.todos)
          this.points($r('app.string.questions'), this.detail!.notes!.questions)
        } else {
          if (this.config.llm.url) { caption($r('app.string.no_notes')) }
          else { signal($r('app.string.no_model'), 'info') }
        }
        if (this.detail!.lines.length) {
          destination(this.config.llm.privacy)
          action(!this.config.llm.url ? $r('app.string.go_settings') : this.config.llm.consent ? $r('app.string.generate') : $r('app.string.model_review_action'), () => this.request('notes'), true, () => !this.busy)
        } else if (!this.wide) {
          action($r('app.string.transcribe'), () => { this.tab = 0 })
        }
      }.alignItems(HorizontalAlign.Start).width('100%').padding({ bottom: 24 })
    }.layoutWeight(1).width('100%').align(Alignment.TopStart)
  }
  private insightLabel(kind: string): Resource {
    if (kind === 'sprout') { return $r('app.string.sprout') }
    if (kind === 'critique') { return $r('app.string.critique') }
    return kind === 'polish' ? $r('app.string.polish') : $r('app.string.interrogate')
  }
  private generate(kind: string): void {
    const model = this.config.insight || this.config.llm
    if (!model.url || !model.consent) { this.settings(); return }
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
    Scroll() {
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
          signal($r('app.string.no_model'), 'info')
          action($r('app.string.go_settings'), this.settings)
        }
        ForEach(this.detail!.insights, (item: Insight) => {
          Row() {
            heading(this.insightLabel(item.kind))
            Blank()
            action($r('app.string.remove'), () => this.removeInsight(item))
          }.width('100%')
          caption(item.model)
          Text(item.content.replace(/\[\[cite:[^\]]+\]\]/g, '').replace(/^#+ /gm, '').replace(/\*\*/g, ''))
            .fontSize(16).lineHeight(26).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
          ForEach(Object.keys(item.refs || {}).map((key: string) => item.refs[key]), (ref: Reference) => {
            if ((!ref.rec_id || ref.rec_id === this.recID) && typeof ref.t === 'number') {
              Text(clock(ref.t) + '  ' + (ref.text || '')).fontColor($r('app.color.accent')).fontSize(14).onClick(() => this.play(ref.t))
            } else if (ref.title || ref.text) { caption(ref.title || ref.text || '') }
          })
        })
      }.alignItems(HorizontalAlign.Start).width('100%')
    }.align(Alignment.TopStart).width('100%').layoutWeight(1).enabled(!this.busy)
  }
  @Builder
  tabsRow() {
    Scroll() {
      Row({ space: 4 }) {
        if (!this.wide) { this.choice($r('app.string.transcript'), 0) }
        this.choice($r('app.string.notes'), 1)
        if (this.detail!.topics?.length) { this.choice($r('app.string.mind_map'), 3) }
        if (this.detail!.lines.length) {
          this.choice($r('app.string.insight'), 4)
          this.choice($r('app.string.ask'), 2)
        }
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
    Column({ space: 20 }) {
      if (this.detail) {
        this.header()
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
        if (!this.wide) {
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
            Column({ space: 16 }) {
              this.tabsRow()
              this.notesPane()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
            Column({ space: 16 }) {
              Row() {
                heading($r('app.string.transcript'))
                Blank()
                caption(this.detail!.item.date.substring(0, 10))
              }.width('100%').height(32)
              this.transcript()
            }.layoutWeight(1).height('100%').alignItems(HorizontalAlign.Start)
          }.layoutWeight(1).width('100%')
        } else if (this.tab === 0) { this.transcript() }
        else { this.notesPane() }
        if (this.detail!.audio) {
          Row({ space: 12 }) {
            if (this.state === 'playing') {
              icon($r('app.media.ic_pause'), $r('app.string.pause'), () => this.play())
            } else {
              icon($r('app.media.ic_play'), $r('app.string.play'), () => this.play())
            }
            Text(clock(this.seconds)).fontSize(14).fontColor($r('app.color.dim'))
            Slider({ min: 0, max: this.detail!.item.duration, value: this.seconds, step: 0.1 }).layoutWeight(1)
              .blockColor($r('app.color.accent')).selectedColor($r('app.color.accent')).trackColor($r('app.color.selected'))
              .blockSize({ width: 12, height: 12 })
              .onChange((value: number, mode: SliderChangeMode) => {
                this.seconds = value
                if (mode === SliderChangeMode.End || mode === SliderChangeMode.Click) { this.player.seek(value) }
              })
            caption(clock(this.detail!.item.duration))
          }.width('100%').height(56).backgroundColor($r('app.color.fill')).borderRadius(12).padding({ left: 8, right: 16 })
            .enabled(['prepared', 'playing', 'paused', 'completed'].includes(this.state))
        }
      }
    }.height('100%').width('100%').alignItems(HorizontalAlign.Start)
      .onAreaChange((_, area) => { this.wide = Number(area.width) >= 700 })
  }
}

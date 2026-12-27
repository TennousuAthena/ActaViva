import { common } from '@kit.AbilityKit'
import { Player } from './Audio'
import { LocalSpeech, transcribeWithFallback } from './Speech'
import { Store, Models, Detail, Folder, Line, Topic, Point, Answer, Reference, clock } from './Store'
import { exportDocument } from './Documents'
import { action, caption, heading, icon } from './Controls'

@Component
export struct Recording {
  store: Store = new Store()
  recID: string = ''
  config: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  folders: Folder[] = []
  back: () => void = () => {}
  lock: (active: boolean) => void = () => {}
  settings: () => void = () => {}
  private player: Player = new Player()
  private gone: boolean = false
  private local?: LocalSpeech
  @State detail?: Detail = undefined
  @State tab: number = 0
  @State seconds: number = 0
  @State state: string = ''
  @State busy: boolean = false
  @State error: ResourceStr = ''
  @State question: string = ''
  @State answer: string = ''
  @State sources: Reference[] = []
  @State editing: number = -1
  @State draft: string = ''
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
  private async apply(line?: Line): Promise<void> {
    const value = this.draft.trim()
    if (!value) { return }
    if (line) {
      await this.store.call<Object>('edit', { id: this.recID, index: line.idx, value: value, was: line.text })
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
    if (!service.url) { this.settings(); return }
    this.getUIContext().showAlertDialog({
      title: service.reach?.host || service.url,
      message: asr ? $r('app.string.warn_asr') : $r('app.string.warn_llm'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: asr ? $r('app.string.transcribe') : (method === 'ask' ? $r('app.string.send') : $r('app.string.generate')),
        action: () => this.work(async () => {
          if (method === 'ask') {
            const result = await this.store.call<Answer>('ask', { id: this.recID, value: this.question.trim() })
            this.sources = Object.keys(result.refs).map((k: string) => result.refs[k])
            this.answer = result.answer.replace(/\[\[cite:[^\]]+\]\]/g, '').trim()
          } else if (asr) {
            await transcribeWithFallback(this.store, this.recID, async () => {
              if (this.gone) { return }
              this.getUIContext().getPromptAction().showToast({ message: $r('app.string.using_system') })
              await this.recognize()
            })
            if (!this.gone) { await this.refresh() }
          } else {
            await this.store.call<boolean>(method, { id: this.recID })
            await this.refresh()
          }
        }) }
    })
  }
  @Builder
  menu() {
    Menu() {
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
  @Builder
  editor(line?: Line) {
    Column({ space: 12 }) {
      TextArea({ text: this.draft, placeholder: $r('app.string.manual') }).height(116).borderRadius(8)
        .fontSize(16).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(s => { this.draft = s })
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
            action(this.config.asr.model, () => this.request('transcribe'))
          }
          action($r('app.string.manual'), () => { this.draft = ''; this.editing = 0 })
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Center)
    } else {
      List({ space: 16 }) {
        ForEach(this.detail!.lines, (line: Line) => {
          ListItem() {
            Row({ space: 16 }) {
              Text(clock(line.start)).fontSize(14).fontFamily('Geist').fontColor(this.seconds >= line.start && this.seconds < line.end ? $r('app.color.accent') : $r('app.color.dim'))
                .lineHeight(26).onClick(() => this.play(line.start))
              Column({ space: 4 }) {
                if (this.detail?.speakers?.[String(line.speaker)]) { caption(this.detail!.speakers[String(line.speaker)]) }
                if (this.editing === line.idx) {
                  this.editor(line)
                } else {
                  Text(line.text).fontColor($r('app.color.ink')).fontSize(16).lineHeight(26).copyOption(CopyOptions.InApp)
                    .gesture(TapGesture({ count: 2 }).onAction(() => { this.draft = line.text; this.editing = line.idx }))
                    .bindContextMenu(() => { this.editMenu(line) }, ResponseType.RightClick)
                }
              }.layoutWeight(1).alignItems(HorizontalAlign.Start)
            }.alignItems(VerticalAlign.Top).width('100%')
          }
        }, (line: Line) => line.idx + ':' + line.text)
      }.layoutWeight(1).width('100%').enabled(!this.busy)
    }
  }
  @Builder
  editMenu(line: Line) {
    Menu() {
      MenuItem({ content: $r('app.string.edit') }).onClick(() => { this.draft = line.text; this.editing = line.idx })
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
          caption($r('app.string.no_notes'))
        }
        if (this.detail!.lines.length) {
          action(this.config.llm.url ? $r('app.string.generate') : $r('app.string.settings'), () => this.request('notes'), true, () => !this.busy)
        } else {
          action($r('app.string.transcribe'), () => { this.tab = 0 })
        }
      }.alignItems(HorizontalAlign.Start).width('100%').padding({ bottom: 24 })
    }.layoutWeight(1).width('100%').align(Alignment.TopStart)
  }
  @Builder
  ask() {
    Scroll() {
      Column({ space: 16 }) {
        Text(this.answer).width('100%').fontSize(16).fontColor($r('app.color.ink')).lineHeight(26).copyOption(CopyOptions.InApp)
        ForEach(this.sources, (source: Reference) => {
          Row({ space: 12 }) {
            Text(clock(source.t)).fontSize(14).fontColor($r('app.color.accent'))
            Text(source.text).fontSize(14).fontColor($r('app.color.dim')).lineHeight(22).layoutWeight(1)
          }.width('100%').onClick(() => this.play(source.t))
        })
      }.width('100%').alignItems(HorizontalAlign.Start)
    }.layoutWeight(1).width('100%').align(Alignment.TopStart)
    Row({ space: 12 }) {
      if (this.config.llm.url) {
        TextInput({ text: this.question, placeholder: $r('app.string.question') }).layoutWeight(1)
          .height(40).fontSize(14).borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
          .onChange(s => { this.question = s }).onSubmit(() => { if (this.question.trim()) { this.request('ask') } })
        action($r('app.string.send'), () => this.request('ask'), true, () => !!this.question.trim())
      } else {
        action($r('app.string.settings'), () => this.settings())
      }
    }.width('100%').enabled(!this.busy)
  }
  @Builder
  choice(title: Resource, value: number) {
    Button(title, { type: ButtonType.Normal }).fontSize(14).height(32).borderRadius(8).fontColor($r('app.color.ink'))
      .backgroundColor(value === this.tab ? $r('app.color.fill') : Color.Transparent).onClick(() => { this.tab = value })
  }
  build() {
    Column({ space: 20 }) {
      if (this.detail) {
        this.header()
        Row({ space: 4 }) {
          this.choice($r('app.string.transcript'), 0)
          this.choice($r('app.string.notes'), 1)
          if (this.detail!.lines.length) { this.choice($r('app.string.ask'), 2) }
          Blank()
          caption(this.detail!.item.date.substring(0, 10))
        }.width('100%').enabled(!this.busy)
      }
      if (this.busy) {
        Row({ space: 12 }) {
          LoadingProgress().height(20).width(20).color($r('app.color.accent'))
          Text(this.progress || $r('app.string.loading')).layoutWeight(1).maxLines(2).fontSize(14).fontColor($r('app.color.dim'))
          if (this.recognizing) { action($r('app.string.cancel'), () => { this.local?.close(); this.local = undefined }) }
        }.width('100%')
      }
      if (this.error) { Text(this.error).fontSize(14).fontColor($r('app.color.dim')) }
      if (this.detail) {
        if (this.tab === 0) { this.transcript() }
        else if (this.tab === 1) { this.notes() }
        else { this.ask() }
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
  }
}

import { SegmentButtonV2Items } from '@kit.ArkUI'
import { segments, splitMobilePage, touchIcon } from './Controls'
import { Avatar } from './Looks'
import { signal, action, caption, heading, icon } from './Controls'
import { Branch, clock, LiveLine, LivePoint } from './Store'
import { Notebook } from './Notebook'
import { RecordingSession } from './Recorder'

@Component
export struct TopicTree {
  mobile: boolean = false
  @Prop topics: Branch[] = []
  jump: (p: LivePoint) => void = () => {}
  @State folded: string[] = []
  private fold(id: string): void {
    this.folded = this.folded.includes(id) ? this.folded.filter(n => n !== id) : this.folded.concat([id])
  }
  @State zoom: number = 1
  @State viewport: number = 320
  private initialZoom: number = 1
  private horizontal: Scroller = new Scroller()
  private vertical: Scroller = new Scroller()
  private resize(value: number): void { this.zoom = Math.max(0.75, Math.min(2.5, value)) }
  private restore(): void {
    this.zoom = 1
    this.horizontal.scrollTo({ xOffset: 0, yOffset: 0 })
    this.vertical.scrollEdge(Edge.Top)
  }
  @Builder
  branches() {
    Column({ space: 12 }) {
      ForEach(this.topics, (branch: Branch) => {
        Column() {
          Row({ space: 8 }) {
            Divider().width(16).color($r('app.color.accent'))
            Image($r('app.media.ic_chevrondown')).width(16).height(16)
              .rotate({ angle: this.folded.includes(branch.points[0].index + ':' + branch.title) ? -90 : 0 })
            Text(branch.title).fontSize(16 * this.zoom).fontWeight(FontWeight.Medium).fontColor($r('app.color.accent')).layoutWeight(1)
          }.width('100%').constraintSize({ minHeight: this.mobile ? Math.max(44, 36 * this.zoom) : 36 * this.zoom }).onClick(() => this.fold(branch.points[0].index + ':' + branch.title))
          if (!this.folded.includes(branch.points[0].index + ':' + branch.title)) {
            Column() {
              ForEach(branch.points, (point: LivePoint) => {
                Row({ space: 8 }) {
                  Divider().width(16).color($r('app.color.selected'))
                  Text(point.text).fontSize(14 * this.zoom).lineHeight(20 * this.zoom).fontColor($r('app.color.ink')).layoutWeight(1)
                  Text(clock(point.start)).fontFamily(this.mobile ? 'Geist Mono' : 'HarmonyOS Sans').maxFontScale(1.4).fontFeature('"tnum" 1').fontSize(14 * this.zoom).fontColor($r('app.color.dim'))
                }.width('100%').constraintSize({ minHeight: this.mobile ? Math.max(44, 36 * this.zoom) : 36 * this.zoom }).padding({ top: 4, bottom: 4 }).onClick(() => this.jump(point))
              })
            }.margin({ left: 32 }).borderWidth({ left: 1 }).borderColor($r('app.color.selected'))
          }
        }.alignItems(HorizontalAlign.Start).width('100%').borderWidth({ left: 1 }).borderColor($r('app.color.selected'))
      }, (branch: Branch) => JSON.stringify(branch))
    }.width(this.viewport * this.zoom).padding({ left: 20, right: 24, top: 8, bottom: 16 })
  }
  build() {
    Column() {
      // Native scroll containers keep both axes reachable with a mouse or
      // trackpad. Resize actual content so hit targets follow the scaled text.
      Scroll(this.horizontal) {
        Scroll(this.vertical) { this.branches() }
          .width(this.viewport * this.zoom).height('100%').align(Alignment.TopStart)
      }.scrollable(ScrollDirection.Horizontal).align(Alignment.TopStart).width('100%').layoutWeight(1)
        .onAreaChange((_, area) => { this.viewport = Number(area.width) })
        .parallelGesture(PinchGesture().onActionStart(() => { this.initialZoom = this.zoom })
          .onActionUpdate((event: GestureEvent) => this.resize(this.initialZoom * event.scale)))
      Row() {
        if (this.mobile) { touchIcon($r('app.media.ic_minus'), $r('app.string.zoom_out'), () => this.resize(this.zoom - 0.25)) }
        else { icon($r('app.media.ic_minus'), $r('app.string.zoom_out'), () => this.resize(this.zoom - 0.25)) }
        Button(Math.round(this.zoom * 100) + '%', { type: ButtonType.Normal }).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.ink'))
          .backgroundColor(Color.Transparent).borderRadius(8).constraintSize({ minHeight: this.mobile ? 44 : 32 }).padding({ left: 8, right: 8 })
          .accessibilityText($r('app.string.restore_layout')).onClick(() => this.restore())
        if (this.mobile) { touchIcon($r('app.media.ic_add'), $r('app.string.zoom_in'), () => this.resize(this.zoom + 0.25)) }
        else { icon($r('app.media.ic_add'), $r('app.string.zoom_in'), () => this.resize(this.zoom + 0.25)) }
      }.padding(4).borderRadius(12).backgroundColor($r('app.color.fill')).margin(12)
    }.width('100%').layoutWeight(1).alignItems(HorizontalAlign.End)
  }
}

@Component
export struct Meeting {
  mobile: boolean = false
  @ObjectLink session: RecordingSession
  @ObjectLink @Watch('updated') book: Notebook
  @Prop model: string = ''
  back: () => void = () => {}
  settings: () => void = () => {}
  @State wide: boolean = true
  @State expanded: boolean = false
  @State map: boolean = false
  @State points: boolean = false
  @State query: string = ''
  @State searching: boolean = false
  @State timeline: boolean = false
  @State speaker: number = -2
  @State title: string = ''
  @State editing: boolean = false
  @State follow: boolean = true
  @State selected: number = -1
  private firstTurn: number = 0
  private scroller: Scroller = new Scroller()
  private timer: number = -1
  private last: number = -1
  aboutToAppear(): void { this.title = this.book.title; this.updated() }
  private rename(): void {
    if (!this.editing) { return }
    this.editing = false
    this.book.rename(this.title).catch(() => this.session.notify($r('app.string.failed')))
  }
  private name(line: LiveLine): ResourceStr {
    return line.name || (line.speaker < 0 ? $r('app.string.unknown') : $r('app.string.speaker_label', String(line.speaker + 1)))
  }
  private visibleTurns(): LiveLine[] {
    return this.book.turns.filter(l => (this.speaker === -2 || this.speaker === l.speaker) &&
      (!this.query || l.text.toLowerCase().includes(this.query.toLowerCase())))
  }
  private showSearch(): void {
    this.expanded = false; this.map = false; this.searching = true
    setTimeout(() => { this.getUIContext().getFocusController().requestFocus('live-find') }, 40)
  }
  aboutToDisappear(): void { clearTimeout(this.timer) }
  private updated(): void {
    if (this.last === this.book.revision) { return }
    this.last = this.book.revision
    if (this.follow) { this.latest() }
  }
  private latest(): void {
    clearTimeout(this.timer)
    this.timer = setTimeout(() => {
      if (this.follow && (this.wide || !this.map)) { this.scroller.scrollEdge(Edge.Bottom) }
    }, 24)
  }
  private jump(point: LivePoint): void {
    this.follow = false
    this.map = false
    this.expanded = false
    this.speaker = -2
    this.query = ''
    this.selected = point.index
    clearTimeout(this.timer)
    this.timer = setTimeout((): void => { this.scroller.scrollToIndex(point.index, false, ScrollAlign.CENTER) }, 24)
  }
  private toggle(): void {
    if (this.book.ai) { this.book.select(''); return }
    const model = this.model
    if (!model) { this.settings(); return }
    this.getUIContext().showAlertDialog({ title: $r('app.string.ai_question'),
      message: this.getUIContext().getHostContext()!.resourceManager.getStringSync($r('app.string.ai_warning').id) + '\n' + model,
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.turn_on'), action: () => this.book.select(model) } })
  }
  @Builder
  speakers() {
    Scroll() {
      Row({ space: 8 }) {
        action($r('app.string.all'), () => { this.speaker = -2 })
        ForEach(this.book.turns.filter((line: LiveLine, i: number) => this.book.turns.findIndex(t => t.speaker === line.speaker) === i), (line: LiveLine) => {
          action(this.name(line), () => { this.speaker = this.speaker === line.speaker ? -2 : line.speaker }, () => this.speaker === line.speaker)
        })
      }
    }.width('100%').constraintSize({ minHeight: 40 }).scrollable(ScrollDirection.Horizontal).align(Alignment.Start)
    Scroll() {
      Row({ space: 4 }) {
        ForEach(this.book.turns.filter(t => this.speaker === -2 || t.speaker === this.speaker), (line: LiveLine) => {
          Button({ type: ButtonType.Normal }) {
            Text(clock(line.start)).fontFeature('"tnum" 1').fontSize(14).maxFontScale(1.4).fontColor($r('app.color.accent'))
          }.constraintSize({ minHeight: 28 }).padding({ left: 8, right: 8, top: 4, bottom: 4 })
            .backgroundColor($r('app.color.tint')).fontColor($r('app.color.accent')).borderRadius(8).onClick(() => this.jump({ start: line.start, index: line.index, text: line.text }))
        })
      }
    }.width('100%').constraintSize({ minHeight: 28 }).scrollable(ScrollDirection.Horizontal).align(Alignment.Start)
  }
  @Builder
  meter(symbol: Resource, label: Resource, system: boolean) {
    Row({ space: 8 }) {
      Image(symbol).width(20).height(20).supportSvg2(true).colorFilter($r('app.color.dim'))
      Row() {
        ForEach(this.bars, (i: number) => {
          Row().width(2).height(this.session.paused ? 3 : 3 + 17 * ((system ? this.session.systemHistory : this.session.micHistory)[i] || 0))
            .borderRadius(1).backgroundColor(this.session.paused ? $r('app.color.dim') : $r('app.color.accent'))
        })
      }.layoutWeight(1).height(24).justifyContent(FlexAlign.SpaceBetween)
    }.layoutWeight(1).accessibilityGroup(true).accessibilityText(label)
  }
  private bars: number[] = Array.from(new Array<number>(20).keys())
  @Builder
  controls() {
    Column({ space: 12 }) {
      Row({ space: 20 }) {
        if (this.session.mic) { this.meter($r('app.media.ic_microphone'), $r('app.string.mic'), false) }
        if (this.session.system) { this.meter($r('app.media.ic_volumehigh'), $r('app.string.system_audio'), true) }
      }.width('100%').height(28)
      Row() {
        Text(clock(this.session.elapsed)).fontFamily('Geist').fontFeature('"tnum" 1').fontSize(18).fontWeight(FontWeight.Medium)
          .fontColor($r('app.color.ink')).layoutWeight(1)
        Button({ type: ButtonType.Capsule }) {
          Image(this.session.paused ? $r('app.media.ic_play_solid') : $r('app.media.ic_pause_solid')).width(20).height(20)
        }.width(88).height(44).backgroundColor('#0071E3').onClick(() => this.session.pause())
          .accessibilityText(this.session.paused ? $r('app.string.resume') : $r('app.string.pause'))
        Row() {
          Button($r('app.string.live_finish'), { type: ButtonType.Capsule }).constraintSize({ minHeight: 44 }).fontSize(14).maxFontScale(1.4)
            .padding({ left: 12, right: 12, top: 8, bottom: 8 }).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
            .onClick(() => this.session.finish())
        }.layoutWeight(1).justifyContent(FlexAlign.End)
      }.width('100%').enabled(!this.session.busy)
    }.width('100%').constraintSize({ maxWidth: 680 }).padding({ left: 20, right: 16, top: 12, bottom: 12 })
  }
  @Builder
  transcript() {
    Column({ space: 8 }) {
      if (!this.mobile) {
        Row() {
          if (this.wide) { icon($r('app.media.ic_chevronleft'), $r('app.string.back'), this.back) }
          TextInput({ text: this.title, placeholder: $r('app.string.new_recording') }).fontSize(18).fontWeight(FontWeight.Bold)
            .fontColor($r('app.color.ink')).placeholderColor($r('app.color.ink')).backgroundColor(Color.Transparent)
            .height(36).padding(0).maxLength(160).layoutWeight(1)
            .onChange(v => { this.title = v; this.editing = true }).onSubmit(() => this.rename()).onBlur(() => this.rename())
        }.width('100%').padding({ left: 8, right: 20 })
        Row() {
          if (this.session.message) {
            Row() { signal(this.session.message, 'error') }.layoutWeight(1)
            if (!this.session.paused) { action($r('app.string.retry'), () => this.session.retry()) }
          } else {
            Row() {
              signal(this.session.previewMode === 'tiny' ? $r('app.string.tiny_transcription') : $r('app.string.system_transcription'), 'good')
            }.layoutWeight(1)
          }
          icon($r('app.media.ic_search'), $r('app.string.find_text'), () => this.showSearch())
          if (this.book.turns.length) {
            icon($r('app.media.ic_soundwave'), $r('app.string.speaker_timeline'), () => {
              this.timeline = !this.timeline; this.speaker = -2
            })
          }
          if (!this.follow) {
            action($r('app.string.follow'), () => { this.follow = true; this.selected = -1; this.latest() })
          }
        }.width('100%').padding({ left: 20, right: 8 }).constraintSize({ minHeight: 36 })
      }
      if (this.searching) {
        Row() {
          Search({ value: this.query, placeholder: $r('app.string.find_text') }).id('live-find').layoutWeight(1).height(36)
            .fontColor($r('app.color.ink')).onChange(v => { this.query = v; this.follow = !v })
          icon($r('app.media.ic_x'), $r('app.string.close'), () => { this.query = ''; this.searching = false })
        }.width('100%').keyboardShortcut(FunctionKey.ESC, [], () => { this.query = ''; this.searching = false })
        if (this.query && !this.visibleTurns().length) { caption(() => $r('app.string.no_result', this.query)) }
      }
      if (this.timeline) { this.speakers() }
      List({ scroller: this.scroller, space: 12, initialIndex: this.mobile ? this.firstTurn : 0 }) {
        ForEach(this.visibleTurns(), (line: LiveLine) => {
          ListItem() {
            Column({ space: 4 }) {
              Row({ space: 8 }) {
                if (line.speaker >= 0) { Avatar({ name: line.name || this.getUIContext().getHostContext()!.resourceManager.getStringSync($r('app.string.speaker_label').id, String(line.speaker + 1)), diameter: 24 }) }
                Text(this.name(line)).maxFontScale(1.5)
                  .fontSize(14).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                if (this.mobile) { Blank() }
                Text(clock(line.start)).maxFontScale(1.4).fontFamily(this.mobile ? 'Geist Mono' : 'HarmonyOS Sans').fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.dim'))
              }.width(this.mobile ? '100%' : 'auto')
              Text(line.text).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
            }.width('100%').alignItems(HorizontalAlign.Start).padding(8).borderRadius(8)
              .backgroundColor(this.selected === line.index ? $r('app.color.tint') : Color.Transparent)
          }
        }, (line: LiveLine) => String(line.index) + ':' + line.speaker + ':' + line.name)
        if ((this.book.draft || !this.book.turns.length) && !this.query && this.speaker === -2) {
          ListItem() {
            Column({ space: 8 }) {
              Row({ space: 8 }) {
                Stack() {
                  Image($r('app.media.ic_soundwave')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.accent'))
                }.width(24).height(24).borderRadius(12).backgroundColor($r('app.color.tint'))
                caption(() => this.session.paused ? $r('app.string.paused') : $r('app.string.transcribing'))
              }
              Text(this.book.draft || $r('app.string.waiting')).fontSize(16).lineHeight(28).fontColor($r('app.color.dim'))
            }.alignItems(HorizontalAlign.Start).padding(8)
          }
        }
      }.layoutWeight(1).width('100%').padding({ left: this.mobile ? 0 : 12, right: this.mobile ? 0 : 8 })
        .onScrollIndex((first: number) => { if (this.mobile && first >= 0) { this.firstTurn = first } }).onWillScroll((offset: number) => {
        if (offset < -1) { this.follow = false }
      }).onReachEnd(() => { if (this.selected < 0) { this.follow = true } })
      if (this.wide && !this.mobile) { this.controls() }
    }.height('100%').width(this.wide && !this.mobile ? '35%' : '100%').constraintSize({ minWidth: this.wide && !this.mobile ? 360 : 0, maxWidth: this.wide && !this.mobile ? 620 : '100%' })
      .padding({ top: this.wide ? 12 : 0 }).alignItems(HorizontalAlign.Start)
  }
  @Builder
  pointGroup(label: Resource, kind: string) {
    if (this.book.topics.some(b => b.points.some(p => this.inGroup(p, kind)))) {
      heading(label)
      ForEach(this.book.topics, (branch: Branch) => {
        ForEach(branch.points.filter(p => this.inGroup(p, kind)), (point: LivePoint) => {
          Column({ space: 4 }) {
            Text(point.text).fontSize(16).lineHeight(28).fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
            Row({ space: 8 }) {
              if (this.book.turns[point.index]) { caption(() => this.name(this.book.turns[point.index])) }
              Text(branch.title).fontSize(14).fontColor($r('app.color.dim')).maxLines(1).layoutWeight(1)
              Text(clock(point.start)).fontFamily(this.mobile ? 'Geist Mono' : 'HarmonyOS Sans').maxFontScale(1.4).fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.accent'))
            }.width('100%')
          }.alignItems(HorizontalAlign.Start).width('100%').onClick(() => this.jump(point))
        })
      })
    }
  }
  private inGroup(point: LivePoint, kind: string): boolean {
    return kind ? point.kind === kind : !['action', 'decision', 'question'].includes(point.kind || '')
  }
  @Builder
  switchView(points: boolean, image: Resource, label: Resource) {
    Button({ type: ButtonType.Normal }) {
      Image(image).width(18).height(18).supportSvg2(true)
        .colorFilter(this.points === points ? $r('app.color.accent') : $r('app.color.dim'))
    }.width(36).height(28).borderRadius(8).padding(0).accessibilityText(label)
      .backgroundColor(this.points === points ? $r('app.color.page') : Color.Transparent).onClick(() => { this.points = points })
  }
  // Draw once per canvas resize, independently of audio meter updates.
  private paper: CanvasRenderingContext2D = new CanvasRenderingContext2D(new RenderingContextSettings(true))
  private grid(): void {
    const ctx = this.paper
    const ink = this.getUIContext().getHostContext()!.resourceManager.getColorSync($r('app.color.selected').id)
    ctx.clearRect(0, 0, ctx.width, ctx.height)
    ctx.fillStyle = '#' + (ink >>> 0).toString(16).slice(-6)
    ctx.beginPath()
    for (let y = 10; y < ctx.height; y += 20) {
      for (let x = 10; x < ctx.width; x += 20) {
        ctx.moveTo(x + 0.8, y)
        ctx.arc(x, y, 0.8, 0, 2 * Math.PI)
      }
    }
    ctx.fill()
  }
  @Builder
  mindMap() {
    Column() {
      Row({ space: 8 }) {
        Image($r('app.media.ic_documenttext')).width(20).height(20).supportSvg2(true).colorFilter($r('app.color.accent'))
        Text($r('app.string.summary')).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.accent')).layoutWeight(1)
        if (this.book.updating) { LoadingProgress().width(18).height(18).color($r('app.color.accent')) }
        Button({ type: ButtonType.Normal }) {
          if (this.book.ai) { signal($r('app.string.ai_local'), 'good') }
          else { signal($r('app.string.live_extract'), 'good') }
        }.height(36).backgroundColor(Color.Transparent).padding(0).borderRadius(8).onClick(() => this.toggle())
          .accessibilityText(this.book.ai ? $r('app.string.live_extract') : this.model ? $r('app.string.ai_action') : $r('app.string.ai_config'))
        if (this.wide) {
          Row() {
            this.switchView(false, $r('app.media.ic_hierarchy2'), $r('app.string.mind_map'))
            this.switchView(true, $r('app.media.ic_checklist'), $r('app.string.points'))
          }.backgroundColor($r('app.color.fill')).padding(4).borderRadius(12)
          if (this.expanded) { icon($r('app.media.ic_exitfullscreen'), $r('app.string.restore_layout'), () => { this.expanded = false }) }
          else { icon($r('app.media.ic_maximize'), $r('app.string.expand_map'), () => { this.expanded = true }) }
        }
      }.width('100%').padding({ left: 20, right: 16, top: 16, bottom: 16 })
      if (this.book.failed) { signal($r('app.string.ai_failed'), 'error') }
      Stack() {
        Canvas(this.paper).width('100%').height('100%').hitTestBehavior(HitTestMode.None).onReady(() => this.grid())
        if (this.points && this.book.topics.length) {
          Scroll() {
            Column({ space: 16 }) {
              this.pointGroup($r('app.string.decision'), 'decision')
              this.pointGroup($r('app.string.todos'), 'action')
              this.pointGroup($r('app.string.question_group'), 'question')
              this.pointGroup($r('app.string.points'), '')
            }.width('100%').alignItems(HorizontalAlign.Start)
          }.width('100%').height('100%').align(Alignment.TopStart).padding({ left: 20, right: 24, bottom: 16 })
        } else if (this.book.topics.length) {
          Column() { TopicTree({ topics: this.book.topics, jump: (p: LivePoint) => this.jump(p) }) }.width('100%').height('100%')
        } else {
          Column({ space: 12 }) {
            Stack() {
              Image($r('app.media.ic_hierarchy2')).width(20).height(20).supportSvg2(true).colorFilter($r('app.color.dim'))
            }.width(44).height(44).borderRadius(22).backgroundColor($r('app.color.fill'))
            caption($r('app.string.empty_map'))
          }.width('100%').height('100%').padding({ top: '29%' })
        }
      }.width('100%').layoutWeight(1)
    }.height('100%').layoutWeight(1).border({ width: 1, color: $r('app.color.hover'), radius: 20 }).clip(true)
  }
  @State shortWindow: boolean = false
  private pages: SegmentButtonV2Items = new SegmentButtonV2Items([{ text: $r('app.string.transcript') },
    { text: $r('app.string.mind_map') }, { text: $r('app.string.points') }])
  private summaries: SegmentButtonV2Items = new SegmentButtonV2Items([{ text: $r('app.string.mind_map') }, { text: $r('app.string.points') }])
  @Builder
  summaryPane() {
    if (this.book.failed) { signal($r('app.string.ai_failed'), 'error') }
    if (!this.book.topics.length) {
      Column() { caption($r('app.string.empty_map')) }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Center)
    } else if (this.points) {
      Scroll() {
        Column({ space: 16 }) {
          this.pointGroup($r('app.string.decision'), 'decision')
          this.pointGroup($r('app.string.todos'), 'action')
          this.pointGroup($r('app.string.question_group'), 'question')
          this.pointGroup($r('app.string.points'), '')
        }.width('100%').alignItems(HorizontalAlign.Start).padding(8)
      }.width('100%').layoutWeight(1).align(Alignment.TopStart)
    } else { TopicTree({ mobile: true, topics: this.book.topics, jump: (p: LivePoint) => this.jump(p) }) }
  }
  @Builder
  level() {
    Row({ space: 12 }) {
      Image($r('app.media.ic_microphone')).width(18).height(18).supportSvg2(true).colorFilter($r('app.color.dim'))
      Progress({ value: this.session.paused ? 0 : this.session.micLevel * 100, total: 100, type: ProgressType.Linear })
        .color($r('app.color.accent')).backgroundColor($r('app.color.selected')).layoutWeight(1)
    }.width('100%').constraintSize({ maxWidth: 280 }).height(24).accessibilityText($r('app.string.mic'))
  }
  @Builder
  timerLabel() {
    Text(clock(this.session.elapsed)).fontFamily('Geist Mono').fontSize(this.shortWindow ? 22 : 34)
      .fontWeight(FontWeight.Bold).fontColor($r('app.color.ink')).maxFontScale(1.35)
  }
  @Builder
  handheld() {
    Column({ space: this.shortWindow ? 4 : 12 }) {
      Row() {
        touchIcon($r('app.media.ic_chevronleft'), $r('app.string.back'), this.back)
        if (!this.shortWindow && (this.wide || !this.map)) { Blank().width(44) }
        Blank()
        if (this.shortWindow) {
          this.timerLabel()
          Column() { this.level() }.width('36%').margin({ left: 16 })
        } else {
          Text(this.session.interrupted ? $r('app.string.audio_lost') : this.session.paused ? $r('app.string.paused') : $r('app.string.recording')).fontSize(18).fontWeight(FontWeight.Medium).maxFontScale(1.4)
            .fontColor($r('app.color.ink')).maxLines(1)
        }
        Blank()
        if (this.wide || !this.map) {
          touchIcon($r('app.media.ic_search'), $r('app.string.find_text'), () => { this.showSearch() })
          touchIcon($r('app.media.ic_filter'), $r('app.string.speaker_timeline'), () => { this.timeline = !this.timeline; this.speaker = -2 })
        } else {
          touchIcon($r('app.media.ic_documenttext'), this.book.ai ? $r('app.string.live_extract') : $r('app.string.ai_action'), () => this.toggle())
        }
      }.width('100%')
      if (!this.shortWindow) { this.timerLabel(); this.level() }
      if (this.session.live && !this.session.preview) { caption(this.session.previewHint()) }
      if (this.session.message) {
        Row() {
          Row() { signal(this.session.message, 'error') }.layoutWeight(1)
          if (this.session.preview && !this.session.paused) { action($r('app.string.retry'), () => this.session.retry()) }
        }.width('100%')
      }
      if (this.wide) {
        Row({ space: 32 }) {
          Column() { this.transcript() }.layoutWeight(1).height('100%')
          Column({ space: 16 }) {
            Row({ space: 8 }) {
              Column() { segments(this.summaries, () => this.points ? 1 : 0, i => { this.points = i === 1 }) }.layoutWeight(1)
              touchIcon($r('app.media.ic_documenttext'), this.book.ai ? $r('app.string.live_extract') : $r('app.string.ai_action'), () => this.toggle())
            }.width('100%')
            this.summaryPane()
          }.layoutWeight(1).height('100%')
        }.layoutWeight(1).width('100%')
      } else {
        segments(this.pages, () => !this.map ? 0 : this.points ? 2 : 1, i => {
          this.map = i !== 0; this.points = i === 2
          if (!i) { this.latest() }
        })
        if (this.map) { this.summaryPane() }
        else { Column() { this.transcript() }.layoutWeight(1).width('100%') }
      }
      Row({ space: 16 }) {
        Button({ type: ButtonType.Capsule }) {
          Row({ space: 8 }) {
            Image(this.session.paused ? $r('app.media.ic_play_solid') : $r('app.media.ic_pause_solid')).width(18).height(18)
              .supportSvg2(true).colorFilter($r('app.color.accent'))
            Text(this.session.paused ? $r('app.string.resume') : $r('app.string.pause')).fontSize(16).fontWeight(FontWeight.Medium)
              .fontColor($r('app.color.accent')).maxLines(1).maxFontScale(1.4)
          }
        }.constraintSize({ minHeight: 48 }).layoutWeight(1).padding({ left: 12, right: 12, top: 8, bottom: 8 }).backgroundColor($r('app.color.fill')).onClick(() => this.session.pause())
        Button({ type: ButtonType.Capsule }) {
          Row({ space: 8 }) {
            Row().width(16).height(16).borderRadius(4).backgroundColor(Color.White)
            Text($r('app.string.finish')).fontSize(16).fontWeight(FontWeight.Medium).fontColor(Color.White).maxLines(1).maxFontScale(1.4)
          }
        }.constraintSize({ minHeight: 48 }).layoutWeight(1).padding({ left: 12, right: 12, top: 8, bottom: 8 }).backgroundColor('#0071E3').onClick(() => this.session.finish())
      }.width('100%').constraintSize({ maxWidth: 656 }).enabled(!this.session.busy)
    }.width('100%').height('100%').padding({ left: 16, right: 16, top: 8, bottom: 12 })
      .onAreaChange((_, area) => {
        this.wide = splitMobilePage(area)
        this.shortWindow = Number(area.height) < 540
      })
  }
  build() {
    if (this.mobile) { this.handheld() } else { this.desktop() }
  }
  @Builder
  desktop() {
    Column({ space: 8 }) {
      if (!this.wide) {
        Row({ space: 8 }) {
          icon($r('app.media.ic_chevronleft'), $r('app.string.back'), this.back)
          action($r('app.string.transcript'), () => { this.map = false; this.latest() }, () => !this.map)
          action($r('app.string.mind_map'), () => { this.map = true; this.points = false }, () => this.map && !this.points)
          action($r('app.string.points'), () => { this.map = true; this.points = true }, () => this.map && this.points)
        }
      }
      Row({ space: 20 }) {
        if (this.wide ? !this.expanded : !this.map) { this.transcript() }
        if (this.wide || this.map) { this.mindMap() }
      }.layoutWeight(1).width('100%')
      if (!this.wide || this.expanded) { this.controls() }
    }.width('100%').height('100%')
      .keyboardShortcut('F', [ModifierKey.CTRL], () => this.showSearch())
      .onAreaChange((_, area: Area) => { this.wide = Number(area.width) > 864 })
  }
}

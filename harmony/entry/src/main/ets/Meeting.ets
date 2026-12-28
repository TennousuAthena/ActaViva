import { signal, action, caption, heading, icon } from './Controls'
import { Branch, clock, LiveLine, LivePoint } from './Store'
import { Notebook } from './Notebook'
import { LiveCard, RecordingSession } from './Recorder'

@Component
export struct TopicTree {
  @Prop topics: Branch[] = []
  jump: (p: LivePoint) => void = () => {}
  @State folded: string[] = []
  private fold(id: string): void {
    this.folded = this.folded.includes(id) ? this.folded.filter(n => n !== id) : this.folded.concat([id])
  }
  build() {
    List({ space: 12 }) {
      ForEach(this.topics, (branch: Branch) => {
        ListItem() {
          Column() {
            Row({ space: 8 }) {
              Divider().width(16).color($r('app.color.accent'))
              Image($r('app.media.ic_chevrondown')).width(16).height(16)
                .rotate({ angle: this.folded.includes(branch.points[0].index + ':' + branch.title) ? -90 : 0 })
              Text(branch.title).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.accent')).layoutWeight(1)
            }.width('100%').constraintSize({ minHeight: 36 }).onClick(() => this.fold(branch.points[0].index + ':' + branch.title))
            if (!this.folded.includes(branch.points[0].index + ':' + branch.title)) {
              Column() {
                ForEach(branch.points, (point: LivePoint) => {
                  Row({ space: 8 }) {
                    Divider().width(14).color($r('app.color.selected'))
                    Text(point.text).fontSize(14).lineHeight(21).fontColor($r('app.color.ink')).layoutWeight(1)
                    caption(clock(point.start))
                  }.width('100%').constraintSize({ minHeight: 36 }).padding({ top: 4, bottom: 4 }).onClick(() => this.jump(point))
                })
              }.margin({ left: 30 }).borderWidth({ left: 1 }).borderColor($r('app.color.selected'))
            }
          }.alignItems(HorizontalAlign.Start).width('100%').borderWidth({ left: 1 }).borderColor($r('app.color.selected'))
        }
      }, (branch: Branch) => JSON.stringify(branch))
    }.width('100%').layoutWeight(1)
  }
}

@Component
export struct Meeting {
  @ObjectLink session: RecordingSession
  @ObjectLink @Watch('updated') book: Notebook
  @Prop model: string = ''
  back: () => void = () => {}
  settings: () => void = () => {}
  @State wide: boolean = true
  @State map: boolean = false
  @State follow: boolean = true
  @State selected: number = -1
  private scroller: Scroller = new Scroller()
  private timer: number = -1
  private last: number = -1
  aboutToAppear(): void { this.updated() }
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
  transcript() {
    Column({ space: 12 }) {
      Row() {
        heading($r('app.string.transcript'))
        Blank()
        if (!this.follow) {
          action($r('app.string.follow'), () => { this.follow = true; this.selected = -1; this.latest() })
        }
      }.width('100%').height(36)
      List({ scroller: this.scroller, space: 12 }) {
        ForEach(this.book.turns, (line: LiveLine) => {
          ListItem() {
            Column({ space: 6 }) {
              Row({ space: 8 }) {
                Text(line.name || (line.speaker < 0 ? $r('app.string.unknown') :
                  this.getUIContext().getHostContext()!.resourceManager.getStringSync($r('app.string.speaker').id) + (line.speaker + 1)))
                  .fontSize(14).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                caption(clock(line.start))
              }
              Text(line.text).fontSize(16).lineHeight(24).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
            }.width('100%').alignItems(HorizontalAlign.Start).padding(8).borderRadius(8)
              .backgroundColor(this.selected === line.index ? $r('app.color.tint') : Color.Transparent)
          }
        }, (line: LiveLine) => String(line.index) + ':' + line.speaker + ':' + line.name)
        if (this.book.draft) { ListItem() { caption(this.book.draft) } }
        else if (!this.book.turns.length) { ListItem() { caption(this.session.paused ? $r('app.string.paused') : $r('app.string.waiting')) } }
      }.layoutWeight(1).width('100%').onWillScroll((offset: number) => {
        if (offset < -1) { this.follow = false }
      }).onReachEnd(() => { if (this.selected < 0) { this.follow = true } })
    }.height('100%').layoutWeight(1).alignItems(HorizontalAlign.Start)
  }
  @Builder
  mindMap() {
    Column({ space: 12 }) {
      Row() {
        heading($r('app.string.mind_map'))
        Blank()
        if (this.book.updating) { LoadingProgress().width(18).height(18).color($r('app.color.accent')) }
        action(this.book.ai ? $r('app.string.ai_local') : this.model ? $r('app.string.ai_action') : $r('app.string.ai_config'), () => this.toggle())
      }.width('100%').height(36)
      if (this.book.failed) { signal($r('app.string.ai_failed'), 'error') }
      if (this.book.topics.length) { TopicTree({ topics: this.book.topics, jump: (p: LivePoint) => this.jump(p) }) }
      else { caption($r('app.string.empty_map')) }
    }.height('100%').layoutWeight(1).alignItems(HorizontalAlign.Start)
  }
  build() {
    Column({ space: 16 }) {
      Row({ space: 8 }) {
        icon($r('app.media.ic_arrowleft'), $r('app.string.back'), this.back)
        heading($r('app.string.preview'))
        Blank()
        if (this.session.message) {
          Row() { signal(this.session.message, 'error') }.layoutWeight(1)
          if (!this.session.paused) { action($r('app.string.retry'), () => this.session.retry()) }
        } else { signal($r('app.string.local_asr'), 'good') }
      }.width('100%')
      LiveCard({ session: this.session, full: true })
      if (!this.wide) {
        Row({ space: 8 }) {
          action($r('app.string.transcript'), () => { this.map = false; this.latest() }, !this.map)
          action($r('app.string.mind_map'), () => { this.map = true }, this.map)
        }
      }
      Row({ space: 40 }) {
        if (this.wide || !this.map) { this.transcript() }
        if (this.wide || this.map) { this.mindMap() }
      }.layoutWeight(1).width('100%')
    }.width('100%').height('100%').alignItems(HorizontalAlign.Start)
      .onAreaChange((_old: Area, area: Area) => { this.wide = Number(area.width) >= 740 })
  }
}

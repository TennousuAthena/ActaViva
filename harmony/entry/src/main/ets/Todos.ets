import { LengthMetrics, SegmentButtonV2Items } from '@kit.ArkUI'
import { formatDue } from './portrait'
import { language } from './Theme'
import { Avatar, Faces } from './Looks'
import { Todo, Store, clock, displayDate } from './Store'
import { action, caption, heading, icon, signal, segments, pageTitle } from './Controls'

@Component
export struct TaskRow {
  mobile: boolean = false
  @Prop task: Todo
  @Prop owner: string = ''
  change: (next: string) => void = () => {}
  open: (time: number) => void = () => {}
  @Builder
  menu() {
    Menu() {
      MenuItem({ content: $r('app.string.dismiss') }).onClick(() => this.change('dismissed'))
    }
  }
  build() {
    Row({ space: 12 }) {
      Checkbox().select(this.task.status === 'done').selectedColor($r('app.color.accent')).onChange((v: boolean) => {
        if (v !== (this.task.status === 'done')) { this.change(v ? 'done' : 'open') }
      })
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(4) } }) {
        Text(this.task.text.replace(/[。.]$/, '')).fontSize(16).lineHeight(28).fontColor($r('app.color.ink'))
          .decoration({ type: this.task.status === 'done' ? TextDecorationType.LineThrough : TextDecorationType.None })
          .onClick(() => this.open(-1))
        if (this.task.owner) {
          Row({ space: 6 }) {
            if (this.task.owners?.length) { Faces({ names: this.task.owners! }) }
            Text(this.task.owner).fontSize(14).fontColor(this.task.owner === this.owner ? $r('app.color.accent') : $r('app.color.dim'))
              .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).flexShrink(1)
          }
        }
        if (this.task.due) {
          caption(formatDue(this.task.due, language(), (iso: string) => displayDate(iso, false, true)).text)
        }
        if (typeof this.task.t === 'number') {
          Row({ space: 4 }) {
            Image($r('app.media.ic_play')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.dim'))
            Text(clock(this.task.t)).fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
          }.height(this.mobile ? 44 : 28).onClick(() => this.open(this.task.t!))
        }
      }.layoutWeight(1)
    }.width('100%').bindContextMenu(this.menu, this.mobile ? ResponseType.LongPress : ResponseType.RightClick)
  }
}

interface Owner { name: string; count: number }

@Component
export struct Todos {
  mobile: boolean = false
  private statuses: string[] = ['open', 'done', 'all']
  private choices: SegmentButtonV2Items = new SegmentButtonV2Items([
    { text: $r('app.string.pending') }, { text: $r('app.string.done') }, { text: $r('app.string.all') }])
  @Prop tasks: Todo[]
  @Prop owner: string
  @Prop mine: number
  store: Store = new Store()
  reload: () => Promise<void> = async () => {}
  open: (id: string, time: number) => void = () => {}
  @State status: string = 'open'
  @State selected: string | undefined = undefined
  @State removed?: Todo = undefined
  @State busy: boolean = false
  @State error: ResourceStr = ''
  private who(): string { return this.selected ?? (this.mine > 0 ? this.owner : '') }
  private rows(): Todo[] { return this.tasks.filter(t => this.status === 'all' || t.status === this.status) }
  private shown(): Todo[] {
    const who = this.who()
    return this.rows().filter(t => !who || (t.owners?.length ? t.owners.includes(who) : who === '\u0000'))
  }
  private owners(): Owner[] {
    const counts = new Map<string, number>()
    this.rows().forEach(t => (t.owners?.length ? t.owners : ['\u0000']).forEach(name => counts.set(name, (counts.get(name) || 0) + 1)))
    const rank = (name: string): number => name === this.owner ? -1 : name === '\u0000' ? 1 : 0
    return Array.from(counts.keys()).map((name: string): Owner => ({ name: name, count: counts.get(name)! }))
      .sort((a, b) => rank(a.name) - rank(b.name) || b.count - a.count)
  }
  private async change(task: Todo, status: string): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.error = ''
    try {
      await this.store.call<boolean>('todo', { index: task.id, value: status })
      if (status === 'dismissed') { this.removed = task }
      else if (this.removed?.id === task.id) { this.removed = undefined }
      await this.reload()
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  @Builder
  ownerMenu() {
    Menu() {
      MenuItem({ content: $r('app.string.other_owners'), labelInfo: String(this.rows().length) })
        .selected(!this.who()).onClick(() => { this.selected = '' })
      ForEach(this.owners(), (v: Owner) => {
        MenuItem({ content: v.name === '\u0000' ? $r('app.string.unassigned') : v.name, labelInfo: String(v.count) })
          .selected(this.who() === v.name).onClick(() => { this.selected = v.name })
      })
    }
  }
  @Builder
  tab(status: string, label: Resource) {
    Button(label, { type: ButtonType.Normal }).constraintSize({ minHeight: 32 }).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.ink')).borderRadius(8)
      .padding({ left: 12, right: 12, top: 6, bottom: 6 }).backgroundColor(this.status === status ? $r('app.color.fill') : Color.Transparent)
      .onClick(() => { this.status = status })
  }
  build() {
    Column({ space: this.mobile ? 16 : 32 }) {
      if (this.mobile) {
        Row({ space: 8 }) {
          pageTitle($r('app.string.todos'))
          Button({ type: ButtonType.Capsule }) {
            Row({ space: 8 }) {
              if (this.who() && this.who() !== '\u0000') { Avatar({ name: this.who() }) }
              Text(this.who() === '\u0000' ? $r('app.string.unassigned') : this.who() || $r('app.string.assignee'))
                .fontSize(14).maxFontScale(1.5).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink')).flexShrink(1)
            }
          }.constraintSize({ minHeight: 44, maxWidth: '48%' }).padding({ left: 12, right: 12, top: 6, bottom: 6 }).backgroundColor($r('app.color.fill')).bindMenu(this.ownerMenu)
        }.width('100%')
        segments(this.choices, () => this.statuses.indexOf(this.status), i => { this.status = this.statuses[i] })
      } else {
      heading($r('app.string.todos'))
      Row({ space: 4 }) {
        this.tab('open', $r('app.string.pending'))
        this.tab('done', $r('app.string.done'))
        this.tab('all', $r('app.string.all'))
        Row().width(12)
        Button({ type: ButtonType.Normal }) {
          Row({ space: 4 }) {
            if (this.who() && this.who() !== '\u0000') { Avatar({ name: this.who() }) }
            Text(this.who() === '\u0000' ? $r('app.string.unassigned') : this.who() || $r('app.string.assignee'))
              .fontSize(14).fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).flexShrink(1)
            Image($r('app.media.ic_chevrondown')).width(18).height(18)
          }
        }.constraintSize({ minHeight: 32, maxWidth: '40%' }).flexShrink(1).padding({ left: 12, right: 12, top: 6, bottom: 6 }).backgroundColor($r('app.color.fill')).borderRadius(8).bindMenu(this.ownerMenu)
      }.width('100%')
      }
      if (this.error) { signal(this.error, 'error') }
      if (this.removed) {
        Row({ space: 12 }) {
          caption($r('app.string.dismissed'))
          action($r('app.string.undo'), () => this.change(this.removed!, this.removed!.status))
        }
      }
      if (!this.shown().length) {
        Column() {
          caption(() => !this.tasks.length ? $r('app.string.no_todos') : this.status === 'done' ? $r('app.string.no_done') :
            this.status === 'open' && !this.rows().length ? $r('app.string.all_done') : $r('app.string.no_todos'))
        }.width('100%').padding({ top: 96 })
      }
      List({ space: 12 }) {
        ForEach(this.shown(), (t: Todo, i: number) => {
          ListItem() {
            Column({ space: 16 }) {
              if (i === 0 || this.shown()[i - 1]?.rec_id !== t.rec_id) {
                Row({ space: 12 }) {
                  Text(t.title).layoutWeight(1).fontSize(18).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                  caption(displayDate(t.recorded_at || '', false, true))
                }.width('100%').margin({ top: i === 0 ? 8 : 32 }).onClick(() => this.open(t.rec_id, -1))
              }
              TaskRow({ mobile: this.mobile, task: t, owner: this.owner, change: (v: string) => this.change(t, v), open: (n: number) => this.open(t.rec_id, n) })
            }.width('100%')
          }
        }, (t: Todo, i: number) => i + ':' + JSON.stringify(t))
      }.layoutWeight(1).width('100%')
    }.width('100%').height('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
  }
}

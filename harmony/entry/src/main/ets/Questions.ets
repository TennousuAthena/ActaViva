import { Store, Model, Answer, Reference, Turn, clock } from './Store'
import { signal, destination, action, caption, heading } from './Controls'

// One conversation per scope. Following a citation keeps the library answer.
@Observed
export class Conversation {
  draft: string = ''
  turns: Turn[] = []
  sources: Reference[][] = []
  busy: boolean = false
  error: ResourceStr = ''
}

@Component
export struct Questions {
  mobile: boolean = false
  @ObjectLink chat: Conversation
  store: Store = new Store()
  @Prop model: Model
  @Prop empty: boolean = false
  recording: string = ''
  settings: () => void = () => {}
  open: (id: string, t: number) => void = () => {}
  private scroller: Scroller = new Scroller()
  private async ask(question: string): Promise<void> {
    const chat = this.chat
    if (chat.busy || !question) { return }
    chat.busy = true
    chat.error = ''
    try {
      const answer = await this.store.call<Answer>(this.recording ? 'ask' : 'askLibrary', {
        id: this.recording, value: question, history: chat.turns.slice(-6)
      })
      const refs = Object.keys(answer.refs || {} as Record<string, Reference>).map((k: string) => answer.refs[k]).filter((ref: Reference) => !!ref.rec_id || !!this.recording)
      const text = answer.answer.replace(/\[\[cite:[^\]]+\]\]/g, '').trim()
      chat.turns = chat.turns.concat([{ role: 'user', text: question }, { role: 'assistant', text: text }])
      chat.sources = chat.sources.concat([[], refs])
      chat.draft = ''
    } catch (e) { chat.error = (e as Error).message || $r('app.string.failed') }
    finally { chat.busy = false }
  }
  private confirm(): void {
    const question = this.chat.draft.trim()
    if (!question || this.chat.busy || !this.model.url) { return }
    if (!this.model.consent) { this.settings(); return }
    this.ask(question)
  }
  build() {
    Column({ space: 16 }) {
      if (!this.empty && this.model.url && !this.model.consent) {
        action($r('app.string.model_review_action'), this.settings)
      } else if (this.empty || !this.model.url) {
        Column({ space: 16 }) {
          if (this.empty) {
            heading($r('app.string.empty'))
            caption($r('app.string.ask_empty'))
          } else {
            signal($r('app.string.no_model'), 'info')
            action($r('app.string.go_settings'), this.settings)
          }
        }.width('100%').layoutWeight(1).justifyContent(FlexAlign.Start).padding({ top: this.recording ? 48 : 96 })
      } else {
        if (this.chat.turns.length) {
          Row() {
            Blank()
            action($r('app.string.new_chat'), () => {
              this.chat.turns = []; this.chat.sources = []; this.chat.error = ''; this.chat.draft = ''
            }, false, () => !this.chat.busy)
          }.width('100%')
        }
        Scroll(this.scroller) {
          Column({ space: 16 }) {
            ForEach(this.chat.turns, (turn: Turn, i: number) => {
              Row() {
                Text(turn.text).fontColor($r('app.color.ink')).fontSize(16).lineHeight(28).copyOption(CopyOptions.LocalDevice)
                  .backgroundColor(turn.role === 'user' ? $r('app.color.fill') : Color.Transparent)
                  .borderRadius(12).padding(turn.role === 'user' ? 12 : 0)
              }.width('100%').justifyContent(turn.role === 'user' ? FlexAlign.End : FlexAlign.Start)
              ForEach(this.chat.sources[i] || [], (ref: Reference) => {
                Row({ space: 12 }) {
                  if (typeof ref.t === 'number') { Text(clock(ref.t)).fontFeature('"tnum" 1').fontSize(14).fontColor($r('app.color.accent')) }
                  Text([ref.title || '', ref.text || ''].filter(s => !!s).join(' · ')).fontSize(14).fontColor($r('app.color.dim'))
                    .lineHeight(20).layoutWeight(1)
                }.width('100%').constraintSize({ minHeight: this.mobile ? 44 : 0 }).onClick(() => this.open(ref.rec_id || this.recording, ref.t ?? -1))
              })
            }, (turn: Turn, i: number) => i + ':' + turn.text)
          }.width('100%').alignItems(HorizontalAlign.Start)
            .onAreaChange(() => { this.scroller.scrollEdge(Edge.Bottom) })
        }.layoutWeight(1).width('100%').align(Alignment.TopStart)
        if (this.chat.error) { signal(this.chat.error, 'error') }
        destination(this.model.privacy)
        Row({ space: 12 }) {
          TextInput({ text: this.chat.draft, placeholder: this.recording ? $r('app.string.question') : $r('app.string.library_question') })
            .layoutWeight(1).constraintSize({ minHeight: this.mobile ? 48 : 40 }).fontSize(this.mobile ? 16 : 14).borderRadius(12).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
            .onChange(s => { this.chat.draft = s }).onSubmit(() => this.confirm())
          if (this.chat.busy) { LoadingProgress().width(28).height(28).color($r('app.color.accent')) }
          else { action($r('app.string.send'), () => this.confirm(), true, () => !!this.chat.draft.trim()) }
        }.width('100%').enabled(!this.chat.busy)
      }
    }.width('100%').layoutWeight(1)
  }
}

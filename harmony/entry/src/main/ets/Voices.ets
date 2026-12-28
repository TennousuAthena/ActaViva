import { Item, Store, clock } from './Store'
import { action, caption, heading } from './Controls'

interface Person { name: string; recordings: number; seconds: number }
interface VoiceData { people: Person[]; names: string[] }

@Component
export struct Voices {
  store: Store = new Store()
  @Prop records: Item[] = []
  @State data: VoiceData = { names: [], people: [] }
  @State adding: boolean = false
  @State busy: boolean = false
  @State chosen: string = ''
  @State name: string = ''
  @State error: ResourceStr = ''
  aboutToAppear(): void { this.refresh('voiceList', '') }
  private async refresh(method: string, name: string): Promise<void> {
    this.busy = true
    this.error = ''
    try {
      this.data = await this.store.call<VoiceData>(method, { value: name, id: this.chosen })
      this.adding = false
      this.name = this.chosen = ''
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private confirm(name: string, remove: boolean): void {
    this.getUIContext().showAlertDialog({ title: name,
      message: remove ? $r('app.string.remove') : this.data.names.includes(name) ? $r('app.string.voice_confirm') : $r('app.string.voice_hint'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: remove ? $r('app.string.remove') : $r('app.string.add'),
        action: () => this.refresh(remove ? 'voiceDelete' : 'voiceAdd', name) } })
  }
  @Builder
  sources() {
    Menu() {
      ForEach(this.records.filter(r => r.audio), (item: Item) => {
        MenuItem({ content: item.title + ' · ' + clock(item.duration) }).selected(item.id === this.chosen)
          .onClick(() => { this.chosen = item.id })
      })
    }
  }
  build() {
    Column({ space: 20 }) {
      Row() {
        heading($r('app.string.voices'))
        Blank()
        if (!this.adding) { action($r('app.string.voice_sample'), () => { this.adding = true }) }
      }.width('100%')
      if (this.error) { caption(this.error) }
      if (this.adding) {
        caption($r('app.string.voice_hint'))
        TextInput({ text: this.name, placeholder: $r('app.string.owner') }).height(40).fontSize(14).borderRadius(8)
          .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v })
        if (this.records.some(r => r.audio)) {
          Row({ space: 12 }) {
            Text(this.records.find(r => r.id === this.chosen)?.title || $r('app.string.choose_record')).layoutWeight(1)
              .fontSize(14).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink'))
            Image($r('app.media.ic_chevrondown')).width(16).height(16)
          }.width('100%').height(40).padding({ left: 12, right: 12 }).backgroundColor($r('app.color.fill')).borderRadius(8).bindMenu(this.sources)
        } else { caption($r('app.string.no_records_hint')) }
        Row({ space: 8 }) {
          action($r('app.string.cancel'), () => { this.adding = false })
          action($r('app.string.add'), () => this.confirm(this.name.trim(), false), true, () => !!this.name.trim() && !!this.chosen)
        }
      }
      List({ space: 16 }) {
        if (!this.data.names.length && !this.adding) { ListItem() { caption($r('app.string.voice_empty')) } }
        ForEach(this.data.names, (name: string) => {
          ListItem() {
            Row({ space: 12 }) {
              Image($r('app.media.ic_soundwave')).width(22).height(22)
              Text(name).layoutWeight(1).fontSize(16).fontColor($r('app.color.ink'))
              action($r('app.string.remove'), () => this.confirm(name, true))
            }.width('100%')
          }
        })
        if (this.data.people.length) { ListItem() { heading($r('app.string.participants')) } }
        ForEach(this.data.people, (person: Person) => {
          ListItem() {
            Row({ space: 12 }) {
              Image($r('app.media.ic_user')).width(20).height(20)
              Text(person.name).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
              caption(String(person.recordings) + ' · ' + clock(person.seconds))
              if (!this.data.names.includes(person.name)) {
                action($r('app.string.voice_sample'), () => { this.adding = true; this.name = person.name })
              }
            }.width('100%')
          }
        })
      }.layoutWeight(1).width('100%')
    }.width('100%').height('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
  }
}

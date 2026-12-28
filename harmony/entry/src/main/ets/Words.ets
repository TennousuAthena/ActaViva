import { Kind, Tag, Word, Store, Taxonomy, Payload } from './Store'
import { action, caption, heading } from './Controls'

export function splitNames(value: string): string[] {
  return value.split(/[,，、]/).map(s => s.trim()).filter(s => !!s)
}

@Component
export struct Vocabulary {
  store: Store = new Store()
  @Prop categories: boolean = false
  @State data: Taxonomy = { words: [], tags: [], kinds: [], autofix: false, affected: 0 }
  @State message: ResourceStr = ''
  @State busy: boolean = false
  @State kindId: string = ''
  @State baseKind: string = 'meeting'
  @State name: string = ''
  @State heard: string = ''
  @State note: string = ''
  @State editing: string = ''
  aboutToAppear(): void { this.submit('words') }
  private async submit(method: string, payload: Payload = {}): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.message = ''
    try {
      this.data = await this.store.call<Taxonomy>(method, payload)
      this.reset()
      if (method === 'applyWord') {
        this.message = this.getUIContext().getHostContext()!.resourceManager.getStringSync($r('app.string.applied').id) + ' ' + this.data.affected
      }
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private reset(): void {
    this.name = this.heard = this.note = this.kindId = this.editing = ''
    this.baseKind = 'meeting'
  }
  private confirm(method: string, title: string, data: Payload): void {
    this.getUIContext().showAlertDialog({ title: title, message: method === 'dropKind' ? $r('app.string.kind_drop') :
      method === 'applyWord' ? $r('app.string.apply_old') : $r('app.string.remove'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: method === 'applyWord' ? $r('app.string.apply_old') : $r('app.string.remove'),
        action: () => this.submit(method, data) } })
  }
  @Builder
  words() {
    Row() {
      Text($r('app.string.autofix')).fontColor($r('app.color.ink')).fontSize(16).layoutWeight(1)
      Toggle({ type: ToggleType.Switch, isOn: this.data.autofix }).selectedColor($r('app.color.accent'))
        .onChange(on => { if (on !== this.data.autofix) { this.submit('autofix', { enabled: on }) } })
    }.width('100%')
    TextInput({ text: this.name, placeholder: $r('app.string.word') }).height(40).fontSize(14).borderRadius(8)
      .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v })
    TextInput({ text: this.heard, placeholder: $r('app.string.heard') }).height(40).fontSize(14).borderRadius(8)
      .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.heard = v })
    Row({ space: 12 }) {
      TextInput({ text: this.note, placeholder: $r('app.string.note') }).height(40).fontSize(14).borderRadius(8).layoutWeight(1)
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.note = v })
      action($r('app.string.add'), () => this.submit('addWord', { value: this.name, values: splitNames(this.heard), was: this.note }), true, () => !!this.name.trim())
    }.width('100%')
    ForEach(this.data.words, (word: Word) => {
      Row({ space: 8 }) {
        Column({ space: 4 }) {
          Text(word.word).fontSize(16).fontColor($r('app.color.ink'))
          if (word.heard?.length) { caption(word.heard.join(' · ')) }
          if (word.note) { caption(word.note) }
        }.layoutWeight(1).alignItems(HorizontalAlign.Start)
        if (word.heard?.length) { action($r('app.string.apply_old'), () => this.confirm('applyWord', word.word, { value: word.word })) }
        action($r('app.string.remove'), () => this.confirm('dropWord', word.word, { value: word.word }))
      }.width('100%')
    })
  }
  @Builder
  types() {
    Row() {
      heading($r('app.string.kind'))
      Blank()
      action($r('app.string.kind_new'), () => { this.reset(); this.editing = 'kind' })
    }.width('100%')
    if (this.editing) {
      TextInput({ text: this.name, placeholder: $r('app.string.name') }).height(40).fontSize(14).borderRadius(8)
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v })
      if (this.editing === 'kind') {
        Select(this.data.kinds.filter(k => k.built_in).map((k: Kind): SelectOption => ({ value: k.name })))
          .value(this.data.kinds.find(k => k.id === this.baseKind)?.name || '')
          .onSelect(i => { this.baseKind = this.data.kinds.filter(k => k.built_in)[i].id })
        TextInput({ text: this.note, placeholder: $r('app.string.kind_hint') }).height(40).fontSize(14).borderRadius(8)
          .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.note = v })
      }
      Row({ space: 8 }) {
        action($r('app.string.cancel'), () => this.reset())
        action($r('app.string.save'), () => {
          if (this.editing === 'tag') { this.submit('renameTag', { value: this.name, was: this.kindId }) }
          else { this.submit(this.kindId ? 'updateKind' : 'addKind', { id: this.kindId || this.baseKind, value: this.name, folder: this.baseKind, was: this.note }) }
        }, true, () => !!this.name.trim())
      }
    }
    ForEach(this.data.kinds, (kind: Kind) => {
      Row({ space: 8 }) {
        Text(kind.name).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
        caption(String(kind.count))
        if (!kind.built_in) {
          action($r('app.string.edit'), () => {
            this.kindId = kind.id; this.baseKind = kind.base; this.name = kind.name; this.note = kind.hint; this.editing = 'kind'
          })
          action($r('app.string.remove'), () => this.confirm('dropKind', kind.name, { id: kind.id, value: kind.base }))
        }
      }.width('100%').constraintSize({ minHeight: 32 })
    })
    heading($r('app.string.tags'))
    if (!this.data.tags.length) { caption($r('app.string.words_missing')) }
    ForEach(this.data.tags, (tag: Tag) => {
      Row({ space: 8 }) {
        Text(tag.name).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
        caption(String(tag.count))
        action($r('app.string.rename'), () => { this.reset(); this.kindId = this.name = tag.name; this.editing = 'tag' })
        action($r('app.string.remove'), () => this.confirm('dropTag', tag.name, { value: tag.name }))
      }.width('100%')
    })
  }
  build() {
    Column({ space: 14 }) {
      if (this.message) { caption(this.message) }
      if (this.categories) { this.types() } else { this.words() }
    }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
  }
}

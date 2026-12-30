import { util } from '@kit.ArkTS'
import { fileIo as fs, picker } from '@kit.CoreFileKit'
import { LengthMetrics } from '@kit.ArkUI'
import { icons, hues, Hue, Look, KindMark, hue } from './Looks'
import { Kind, Tag, Word, Store, Taxonomy, Payload } from './Store'
import { action, caption, heading } from './Controls'

export function splitNames(value: string): string[] {
  return value.split(/[,，、]/).map(s => s.trim()).filter(s => !!s)
}

interface Preview { undo?: number; added: number; updated: number; skipped: number[] }

@Component
export struct Vocabulary {
  store: Store = new Store()
  mobile: boolean = false
  @State undoImport: number = 0
  @Prop categories: boolean = false
  @State data: Taxonomy = { words: [], tags: [], kinds: [], autofix: false, affected: 0 }
  @State message: ResourceStr = ''
  @State busy: boolean = false
  @State kindId: string = ''
  @State baseKind: string = 'other'
  @State query: string = ''
  @State pasted: string = ''
  @State pasting: boolean = false
  @State preview?: Preview = undefined
  @State name: string = ''
  @State heard: string = ''
  @State note: string = ''
  @State editing: string = ''
  @State conflicts: Record<string, string[]> = {}
  @State iconName: string = ''
  @State colorName: string = ''
  aboutToAppear(): void { this.submit('words') }
  private async submit(method: string, payload: Payload = {}): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.message = ''
    try {
      if (method === 'addWord' && payload.values?.length && !payload.moveHeard) {
        this.conflicts = await this.store.call<Record<string, string[]>>('heardOwners', payload)
        if (Object.keys(this.conflicts).length) { return }
      }
      this.data = await this.store.call<Taxonomy>(method, payload)
      if (method !== 'words') { this.undoImport = 0 }
      this.reset()
      if (method === 'applyWord') {
        this.message = $r('app.string.word_count', String(this.data.affected))
      }
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private async pickFile(): Promise<void> {
    try {
      const files = await new picker.DocumentViewPicker(this.getUIContext().getHostContext()!).select({
        fileSuffixFilters: ['.csv,.txt,.tsv'], maxSelectNumber: 1 })
      if (!files.length) { return }
      const f = await fs.open(files[0], fs.OpenMode.READ_ONLY)
      try {
        const size = fs.statSync(f.fd).size
        if (size > 32 * 1024 * 1024) { this.message = $r('app.string.word_file_limit'); return }
        // Use the descriptor granted by the picker, including for content URIs.
        const bytes = new Uint8Array(size)
        let offset = 0
        while (offset < size) {
          const block = new ArrayBuffer(Math.min(size - offset, 64 * 1024))
          const count = await fs.read(f.fd, block)
          if (!count) { this.message = $r('app.string.failed'); return }
          bytes.set(new Uint8Array(block, 0, count), offset)
          offset += count
        }
        this.pasted = util.TextDecoder.create('utf-8').decodeToString(bytes)
      } finally { fs.closeSync(f) }
      this.preview = undefined; this.pasting = true; await this.paste(false)
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
  }
  private async paste(apply: boolean): Promise<void> {
    if (!this.pasted.trim() || this.busy) { return }
    this.busy = true
    try {
      this.preview = await this.store.call<Preview>(this.mobile ? 'importWords' : 'pasteWords', { value: this.pasted, enabled: apply })
      if (apply) {
        this.undoImport = this.preview.undo || 0
        this.pasted = ''; this.pasting = false; this.preview = undefined
        this.data = await this.store.call<Taxonomy>('words')
        this.message = $r('app.string.saved')
      }
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private filtered(): Word[] {
    const q = this.query.trim().toLowerCase()
    return this.data.words.filter(w => !q || this.data.words.length <= 12 ||
      [w.word, w.note].concat(w.heard || []).some(v => v.toLowerCase().includes(q)))
  }
  private reset(): void {
    this.name = this.heard = this.note = this.kindId = this.editing = ''
    this.conflicts = {}
    this.baseKind = 'other'
  }
  private confirm(method: string, title: string, data: Payload): void {
    this.getUIContext().showAlertDialog({ title: title, message: method === 'applyWord' ? $r('app.string.apply_old') : $r('app.string.remove'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: method === 'applyWord' ? $r('app.string.apply_old') : $r('app.string.remove'),
        action: () => this.submit(method, data) } })
  }
  private saveWord(move?: boolean): void {
    this.submit('addWord', { value: this.name, values: splitNames(this.heard), was: this.note,
      moveHeard: move === undefined ? undefined : move ? this.conflicts : {} })
  }
  @Builder
  words() {
    Row() {
      Text($r('app.string.autofix')).fontColor($r('app.color.ink')).fontSize(16).layoutWeight(1)
      Toggle({ type: ToggleType.Switch, isOn: this.data.autofix }).selectedColor($r('app.color.accent'))
        .onChange(on => { if (on !== this.data.autofix) { this.submit('autofix', { enabled: on }) } })
    }.width('100%')
    TextInput({ text: this.name, placeholder: $r('app.string.word') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8)
      .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v; this.conflicts = {} })
    TextInput({ text: this.heard, placeholder: $r('app.string.heard') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8)
      .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.heard = v; this.conflicts = {} })
    Row({ space: 12 }) {
      TextInput({ text: this.note, placeholder: $r('app.string.note') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8).layoutWeight(1)
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.note = v })
      action($r('app.string.add'), () => this.saveWord(), true, () => !!this.name.trim())
    }.width('100%')
    if (Object.keys(this.conflicts).length) {
      ForEach(Object.keys(this.conflicts), (form: string) => {
        caption($r('app.string.heard_owner', form, this.conflicts[form].join(' · ')))
      })
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        action($r('app.string.cancel'), () => { this.conflicts = {} })
        action($r('app.string.heard_both'), () => this.saveWord(false))
        action(() => $r('app.string.heard_move', this.name), () => this.saveWord(true), true)
      }.width('100%')
    }
    if (this.pasting) {
      TextArea({ text: this.pasted }).height(112).fontSize(14).onChange(v => { this.pasted = v; this.preview = undefined })
      if (this.preview) {
        caption(() => $r('app.string.word_summary', String(this.preview!.added), String(this.preview!.updated), String(this.preview!.skipped?.length || 0)))
      }
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        action($r('app.string.cancel'), () => { this.pasted = ''; this.pasting = false; this.preview = undefined })
        action(() => this.preview ? $r('app.string.import_file') : $r('app.string.preview_words'), () => this.paste(!!this.preview), true, () => !!this.pasted.trim())
      }.width('100%')
    } else {
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        action($r('app.string.paste_words'), () => { this.pasting = true })
        if (this.mobile) { action($r('app.string.mobile_word_file'), () => this.pickFile()) }
      }.width('100%')
    }
    if (this.undoImport) { action($r('app.string.undo'), () => this.submit('undoPaste', { index: this.undoImport })) }
    else if (this.data.removed?.word) {
      action($r('app.string.undo'), () => this.submit('restoreWord', { word: this.data.removed }))
    } else if (this.data.corrections?.length) {
      action($r('app.string.undo'), () => this.submit('undoWords', { corrections: this.data.corrections }))
    }
    if (this.data.words.length > 12) {
      Search({ value: this.query, placeholder: $r('app.string.search_terms') }).height(40).onChange(v => { this.query = v })
    }
    ForEach(this.filtered(), (word: Word) => {
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, justifyContent: FlexAlign.SpaceBetween, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        Column({ space: 4 }) {
          Text(word.word).fontSize(16).fontColor($r('app.color.ink'))
          Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(6) } }) {
            ForEach(word.heard || [], (form: string) => {
              Row({ space: 4 }) {
                caption(form)
                Image($r('app.media.ic_x')).width(14).height(14).accessibilityText($r('app.string.remove'))
              }.padding(6).borderRadius(8).backgroundColor($r('app.color.fill'))
                .onClick(() => this.confirm('forgetHeard', form, { value: word.word, was: form }))
            })
          }.width('100%')
          if (word.note) { caption(word.note) }
        }.constraintSize({ minWidth: 160 }).flexGrow(1).alignItems(HorizontalAlign.Start)
        Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
          action($r('app.string.add'), () => { this.reset(); this.name = word.word; this.note = word.note })
          if (word.heard?.length) { action($r('app.string.apply_old'), () => this.confirm('applyWord', word.word, { value: word.word })) }
          action($r('app.string.remove'), () => this.confirm('dropWord', word.word, { value: word.word }))
        }
      }.width('100%')
    })
  }
  @Builder
  order(kind: Kind) {
    Menu() {
      MenuItem({ content: $r('app.string.move_up') }).onClick(() => this.submit('moveKind', { id: kind.id, index: -1 }))
      MenuItem({ content: $r('app.string.move_down') }).onClick(() => this.submit('moveKind', { id: kind.id, index: 1 }))
    }
  }
  private pick(id: string, icon: string, color: string): void {
    this.reset()
    this.kindId = id
    this.iconName = icon
    this.colorName = color
    this.editing = 'appearance'
  }
  @Builder
  picker() {
    Column({ space: 8 }) {
      if (this.iconName) {
        Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(4), cross: LengthMetrics.vp(4) } }) {
          ForEach(icons, (current: Look) => {
            Button({ type: ButtonType.Normal }) {
              Image(current.icon).width(20).height(20).supportSvg2(true).colorFilter(current.id === this.iconName ? hue(this.colorName).ink : $r('app.color.dim'))
            }.width(36).height(36).padding(0).borderRadius(8).accessibilityText(current.label)
              .backgroundColor(current.id === this.iconName ? hue(this.colorName).fill : Color.Transparent)
              .onClick(() => { this.iconName = current.id })
          })
        }.width('100%')
      }
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(6) } }) {
        ForEach(hues, (current: Hue) => {
          Button({ type: ButtonType.Circle }) {
            Circle().width(20).height(20).fill(current.fill)
          }.width(30).height(30).padding(0).backgroundColor(Color.Transparent).accessibilityText(current.label)
            .border({ width: this.colorName === current.id ? 2 : 0, color: current.ink, radius: 15 })
            .onClick(() => { this.colorName = current.id })
        })
      }.width('100%')
      Row({ space: 8 }) {
        action($r('app.string.cancel'), () => this.reset())
        action($r('app.string.save'), () => this.submit(this.iconName ? 'kindLook' : 'tagColor',
          { id: this.kindId, value: this.colorName, was: this.iconName }), true)
      }
    }.width('100%').alignItems(HorizontalAlign.Start)
  }
  @Builder
  types() {
    Row() {
      heading($r('app.string.kind'))
      Blank()
      action($r('app.string.kind_new'), () => { this.reset(); this.editing = 'kind' })
    }.width('100%')
    if (this.editing === 'appearance') { this.picker() }
    else if (this.editing === 'remove') {
      Text(this.data.kinds.find(k => k.id === this.kindId)?.name || '').fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
      Text($r('app.string.kind_drop', String(this.data.kinds.find(k => k.id === this.kindId)?.count || 0)))
        .fontSize(16).fontColor($r('app.color.ink'))
      Select(this.data.kinds.filter(k => k.id !== this.kindId).map((k: Kind): SelectOption => ({ value: k.name }))
        .concat([{ value: $r('app.string.auto_kind') }]))
        .value(this.data.kinds.find(k => k.id === this.baseKind)?.name || $r('app.string.auto_kind'))
        .onSelect(i => { this.baseKind = this.data.kinds.filter(k => k.id !== this.kindId)[i]?.id || 'auto' })
      Row({ space: 8 }) {
        action($r('app.string.cancel'), () => this.reset())
        action($r('app.string.remove'), () => this.submit('dropKind', { id: this.kindId, value: this.baseKind }), true)
      }
    } else if (this.editing) {
      TextInput({ text: this.name, placeholder: $r('app.string.name') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8)
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v; this.conflicts = {} })
      if (this.editing === 'kind' && !this.data.kinds.find(k => k.id === this.kindId)?.built_in) {
        Select(this.data.kinds.filter(k => k.built_in).map((k: Kind): SelectOption => ({ value: k.name })))
          .value(this.data.kinds.find(k => k.id === this.baseKind)?.name || '').constraintSize({ minHeight: 40 })
          .onSelect(i => { this.baseKind = this.data.kinds.filter(k => k.built_in)[i].id })
        TextInput({ text: this.note, placeholder: $r('app.string.kind_hint') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8)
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
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, justifyContent: FlexAlign.SpaceBetween, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        Row({ space: 8 }) {
          KindMark({ icon: kind.icon || '', color: kind.color || '' }).accessibilityText($r('app.string.pick_look'))
            .onClick(() => this.pick(kind.id, kind.icon || 'folder', kind.color || 'gray'))
          Text(kind.name).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
          caption(String(kind.count))
          Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_more')).width(18).height(18) }
            .height(36).width(36).padding(0).backgroundColor(Color.Transparent).accessibilityText($r('app.string.more')).bindMenu(this.order(kind))
        }.constraintSize({ minWidth: 160 }).flexGrow(1)
        if (!kind.built_in) {
          Row({ space: 8 }) {
            action($r('app.string.edit'), () => {
              this.kindId = kind.id; this.baseKind = kind.base; this.name = kind.name; this.note = kind.hint; this.editing = 'kind'
            })
            action($r('app.string.remove'), () => {
              this.kindId = kind.id
              const others = this.data.kinds.filter(k => k.id !== kind.id)
              this.baseKind = others.find(k => k.base === kind.base)?.id || others[0]?.id || 'auto'
              this.editing = 'remove'
            })
          }
        }
      }.width('100%').constraintSize({ minHeight: 32 }).bindContextMenu(this.order(kind), ResponseType.RightClick)
    })
    heading($r('app.string.tags'))
    if (!this.data.tags.length) { caption($r('app.string.words_missing')) }
    ForEach(this.data.tags, (tag: Tag) => {
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, justifyContent: FlexAlign.SpaceBetween, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(8) } }) {
        Row({ space: 8 }) {
          KindMark({ icon: 'tag', color: tag.color || '' }).accessibilityText($r('app.string.pick_look'))
            .onClick(() => this.pick(tag.name, '', tag.color || 'gray'))
          Text(tag.name).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
          caption(String(tag.count))
        }.constraintSize({ minWidth: 160 }).flexGrow(1)
        Row({ space: 8 }) {
          action($r('app.string.rename'), () => { this.reset(); this.kindId = this.name = tag.name; this.editing = 'tag' })
          action($r('app.string.remove'), () => this.confirm('dropTag', tag.name, { value: tag.name }))
        }
      }.width('100%')
    })
  }
  build() {
    Column({ space: 14 }) {
      if (this.message) { caption(() => this.message) }
      if (this.categories) { this.types() } else { this.words() }
    }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
  }
}

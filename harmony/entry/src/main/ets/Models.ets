import { Model, Models, Payload, Reach, Store } from './Store'
import { LocalSpeech } from './Speech'
import { action, caption, heading, icon, signal } from './Controls'

interface Choice { id: string }
interface Notice { reach: Reach; scope: string }

@Component
export struct ModelSettings {
  store: Store = new Store()
  @Prop config: Models
  saved: (config: Models) => void = () => {}
  @State draft: Model = { url: '', model: '' }
  @State draftMode: string = ''
  @State saving: boolean = false
  @State disableSystem: boolean = false
  @State choices: string[] = []
  @State destination: Reach | null = null
  @State scope: string = ''
  @State expanded: boolean = false
  @State pickingAudio: boolean = false
  @State tone: string = 'error'
  @State compact: boolean = false
  @State message: ResourceStr = ''
  @State picking: boolean = false
  @State local: Model[] = []
  @State scanning: boolean = false
  private revision: number = 0
  private lookup: number = 0
  private async describe(): Promise<void> {
    const request = ++this.lookup
    this.destination = null
    this.scope = ''
    this.expanded = false
    if (!this.draft.url.trim()) { return }
    const draft: Model = { provider: this.draft.provider || 'custom', url: this.draft.url, model: this.draft.model, api: this.draft.api }
    const payload: Payload = { value: this.draftMode }
    if (this.draftMode === 'asr') { payload.asr = draft } else { payload.llm = draft }
    try {
      const notice = await this.store.call<Notice>('modelNotice', payload)
      if (request === this.lookup) { this.destination = notice.reach; this.scope = notice.scope }
    } catch (_) {
      if (request === this.lookup) { this.destination = { where: 'invalid', host: '', plain: false } }
    }
  }
  private valid(): boolean { return !!this.destination && this.destination.where !== 'invalid' }
  private accepted(): boolean { return !!this.scope && this.draft.consent === this.scope }
  private audioPreset(): boolean { return this.draftMode === 'asr' && !!this.draft.provider && this.draft.provider !== 'custom' }
  private editable(): boolean {
    return this.draftMode === 'asr' || !this.config.presets?.some(p => p.provider === this.draft.provider)
  }
  private needsKey(): boolean { return this.audioPreset() || !this.editable() }
  private canSave(): boolean {
    if (this.valid()) { return !!this.draft.model.trim() && !!this.scope && (!this.needsKey() || !!this.draft.saved || !!this.draft.key?.trim()) }
    return this.draftMode === 'asr' && !this.draft.url.trim() && !this.draft.model.trim() && !this.draft.key
  }
  private kind(r: Reach): string {
    if (r.where === 'invalid') { return 'error' }
    return r.where === 'here' && !r.host ? 'good' : 'info'
  }
  private label(r: Reach, audio: boolean, detail: boolean): Resource {
    if (r.where === 'invalid') { return $r('app.string.process_invalid') }
    if (r.where === 'here') {
      if (r.host) { return $r('app.string.process_endpoint', r.host) }
      if (audio) { return detail ? $r('app.string.local_transcript') : $r('app.string.process_audio') }
      return detail ? $r('app.string.process_local_text') : $r('app.string.process_local')
    }
    if (r.where === 'relay') {
      if (!detail) { return $r('app.string.process_forward', r.host) }
      return audio ? $r('app.string.process_relay_asr', r.host) : $r('app.string.process_relay', r.host)
    }
    if (!detail) { return $r('app.string.process_upload', r.host) }
    return audio ? $r('app.string.process_asr', r.host) : $r('app.string.process_text', r.host)
  }
  @Builder
  destinationLabel(r: Reach, audio: boolean, review: boolean) {
    Column({ space: 0 }) {
      if (review && r.where !== 'invalid') { signal($r('app.string.model_review'), 'info') }
      else if (r.where === 'cloud' || r.where === 'relay') { signal($r('app.string.model_cloud'), 'info') }
      else { signal(this.label(r, audio, false), this.kind(r)) }
      if (r.plain) { signal($r('app.string.warn_http'), 'error') }
    }.alignItems(this.compact ? HorizontalAlign.Start : HorizontalAlign.End).constraintSize({ maxWidth: this.compact ? '100%' : '52%' })
  }
  @Builder
  disclosure(r: Reach, audio: boolean) {
    Column({ space: 4 }) {
      signal(this.label(r, audio, true), this.kind(r))
      if (r.where !== 'invalid') {
        Text(audio ? $r('app.string.process_audio_detail') : $r('app.string.process_text_detail'))
          .fontSize(14).lineHeight(22).fontColor($r('app.color.ink')).margin({ left: 28 })
        if (r.where !== 'here' || r.host) {
          Text(r.where === 'here' ? $r('app.string.warn_local') : r.where === 'device' ? $r('app.string.process_device') : $r('app.string.process_provider'))
            .fontSize(14).lineHeight(22).fontColor($r('app.color.ink')).margin({ left: 28 })
        }
      }
    }.width('100%').alignItems(HorizontalAlign.Start).padding(16).borderRadius(16)
      .backgroundColor(this.kind(r) === 'good' ? $r('app.color.good_soft') : r.where === 'invalid' ? $r('app.color.error_soft') : $r('app.color.info_soft'))
    if (r.plain) { signal($r('app.string.warn_http'), 'error') }
  }
  private async detect(): Promise<void> {
    if (this.scanning) { return }
    this.scanning = true
    try { this.local = await this.store.call<Model[]>('llmLocal') }
    catch (_) { this.local = [] }
    finally { this.scanning = false }
  }
  private add(): void {
    this.message = ''
    this.picking = true
    this.detect()
  }
  private mark(id: string, reach?: Reach | null): Resource {
    if (id === 'magpie' || (reach?.where === 'relay' && reach.host === 'magpie')) { return $r('app.media.brand_magpie') }
    if (id === 'openai') { return $r('app.media.brand_openai') }
    if (id === 'anthropic') { return $r('app.media.brand_claude') }
    if (id === 'gemini') { return $r('app.media.brand_gemini') }
    if (id === 'deepseek') { return $r('app.media.brand_deepseek') }
    if (id === 'ling') { return $r('app.media.brand_ling') }
    if (id === 'qwen') { return $r('app.media.brand_qwen') }
    if (id === 'zhipu') { return $r('app.media.brand_zhipu') }
    if (id === 'groq') { return $r('app.media.brand_groq') }
    if (id === 'siliconflow') { return $r('app.media.brand_siliconcloud') }
    if (id === 'elevenlabs') { return $r('app.media.brand_elevenlabs') }
    if (id === 'mistral') { return $r('app.media.brand_mistral') }
    return $r('app.media.ic_link')
  }
  private edit(model: Model, mode: string): void {
    this.draft = JSON.parse(JSON.stringify(model)) as Model
    this.choices = model.choices || this.config.presets?.find(x => x.provider === model.provider)?.choices || []
    this.disableSystem = !!this.config.disableSystem
    this.draftMode = mode
    this.message = ''
    this.picking = false
    this.pickingAudio = false
    this.revision++
    this.describe()
  }
  private update(field: string, value: string): void {
    const d = this.draft
    if (field === 'url' && d.url !== value) {
      // A detected local provider describes only its original endpoint.
      if (this.draftMode === 'llm') { d.provider = 'custom'; d.title = '' }
      d.url = value
      d.reach = undefined
      d.key = ''
      d.saved = false
      d.clear = true
      this.choices = []
    }
    if (field === 'model') { d.model = value }
    if (field === 'key') { d.key = value; d.clear = true; d.saved = false }
    if (field === 'name') { d.name = value }
    if (field === 'api') { d.api = value; d.provider = 'custom'; d.title = '' }
    this.draft = JSON.parse(JSON.stringify(d)) as Model
    this.message = ''
    this.revision++
    if (field === 'url' || field === 'model' || field === 'api') { this.describe() }
  }
  private async change(method: string, data: Payload): Promise<void> {
    if (this.saving) { return }
    const revision = this.revision
    this.saving = true
    this.tone = 'error'
    this.message = ''
    try {
      if (method.endsWith('List')) {
        const models = await this.store.call<Choice[]>(method, data)
        if (revision !== this.revision) { return }
        this.choices = models.map(v => v.id)
        if (!models.length) { this.message = $r('app.string.model_empty') }
        else if (!this.draft.model) { this.update('model', models[0].id) }
      } else if (method.endsWith('Test')) {
        await this.store.call<boolean>(method, data)
        if (revision === this.revision) { this.tone = 'good'; this.message = $r('app.string.model_ok') }
      } else {
        const next = await this.store.call<Models>(method, data)
        this.config = next
        this.saved(next)
        this.edit({ url: '', model: '' }, '')
      }
    } catch (e) { if (revision === this.revision) { this.message = (e as Error).message || $r('app.string.failed') } }
    finally { this.saving = false }
  }
  private send(suffix: string): void {
    if (suffix === 'Save' ? !this.canSave() : !this.valid()) { return }
    const payload: Payload = { disableSystem: this.disableSystem }
    const input = JSON.parse(JSON.stringify(this.draft)) as Model
    input.consent = suffix === 'Save' ? this.scope : ''
    if (this.draftMode === 'asr') { payload.asr = input } else { payload.llm = input }
    this.change(this.draftMode + suffix, payload)
  }
  private remove(model: Model): void {
    this.getUIContext().showAlertDialog({ title: model.title || model.model, message: $r('app.string.model_delete'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.remove'), action: () => this.change('llmDrop', { id: model.id }) } })
  }
  @Builder
  modelChoices() {
    Menu() {
      ForEach(this.choices, (id: string) => {
        MenuItem({ content: id }).selected(id === this.draft.model).onClick(() => this.update('model', id))
      })
    }
  }
  @Builder
  editor() {
    Column({ space: 16 }) {
      Row({ space: 8 }) {
        if (this.draftMode === 'llm' || this.audioPreset()) {
          Image(this.mark(this.draft.provider || '', this.destination ?? this.draft.reach)).width(18).height(18).accessibilityLevel('no')
        }
        // Read the draft here so changing the URL also clears the previous service name.
        Text(this.draft.title || (this.draftMode === 'asr' ? $r('app.string.asr_service') : $r('app.string.custom')))
          .fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
          .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).flexShrink(1)
        Blank()
        if (this.draftMode === 'asr') {
          action($r('app.string.model_other'), () => this.chooseAudio())
        }
      }.width('100%')
      if (this.editable()) {
        TextInput({ text: this.draft.url, placeholder: $r('app.string.address') }).fontSize(14).height(40).borderRadius(8)
          .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => this.update('url', v))
        if (this.draftMode !== 'asr') {
          Row({ space: 8 }) {
            TextInput({ text: this.draft.name || '', placeholder: $r('app.string.name') }).fontSize(14).height(40).borderRadius(8)
              .layoutWeight(1).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => this.update('name', v))
            Select([{ value: 'OpenAI' }, { value: 'Anthropic' }]).selected(this.draft.api === 'anthropic' ? 1 : 0)
              .value(this.draft.api === 'anthropic' ? 'Anthropic' : 'OpenAI').onSelect(i => this.update('api', i === 1 ? 'anthropic' : ''))
          }.width('100%')
        }
      } else { caption(this.draft.url) }
      Row({ space: 8 }) {
        TextInput({ text: this.draft.key || '', placeholder: this.draft.saved ? $r('app.string.key_saved') :
          this.needsKey() ? $r('app.string.key_required') : $r('app.string.key') })
          .fontSize(14).height(40).layoutWeight(1).borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
          .type(InputType.Password).onChange(v => this.update('key', v))
        action($r('app.string.model_list'), () => this.send('List'), false, () => this.valid())
      }.width('100%')
      Row({ space: 8 }) {
        TextInput({ text: this.draft.model, placeholder: $r('app.string.model') }).fontSize(14).height(40).layoutWeight(1)
          .borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => this.update('model', v))
        if (this.choices.length) {
          Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_chevrondown')).width(18).height(18) }
            .width(40).height(40).borderRadius(8).backgroundColor($r('app.color.fill')).bindMenu(this.modelChoices)
        }
      }.width('100%')
      if (this.draft.url.trim()) {
        if (this.draftMode === 'asr' && LocalSpeech.supported()) {
          Row({ space: 12 }) {
            Toggle({ type: ToggleType.Switch, isOn: !this.disableSystem }).selectedColor($r('app.color.accent'))
              .onChange(v => { this.disableSystem = !v })
            Text($r('app.string.system_fallback')).layoutWeight(1).fontSize(14).fontColor($r('app.color.ink'))
          }.width('100%')
        }
        if (this.destination) {
          if (this.accepted()) {
            Row({ space: 4 }) {
              signal($r('app.string.model_scope'), this.kind(this.destination))
              Image($r('app.media.ic_chevrondown')).width(18).height(18).rotate({ angle: this.expanded ? 180 : 0 })
            }.height(36).onClick(() => { this.expanded = !this.expanded })
          }
          if (!this.accepted() || this.expanded) { this.disclosure(this.destination, this.draftMode === 'asr') }
          else if (this.destination.plain) { signal($r('app.string.warn_http'), 'error') }
        }
        else { LoadingProgress().height(20).width(20).color($r('app.color.accent')) }
      } else if (this.canSave() && LocalSpeech.supported()) {
        signal($r('app.string.local_transcript'), 'good')
      } else if (this.draft.model.trim() || this.draft.key) {
        signal($r('app.string.process_invalid'), 'error')
      }
      if (this.message) { signal(this.message, this.tone) }
      Row({ space: 8 }) {
        action($r('app.string.cancel'), () => this.edit({ url: '', model: '' }, ''))
        Blank()
        if (this.draft.url) { action($r('app.string.model_test'), () => this.send('Test'), false, () => this.valid() && this.canSave()) }
        if (!this.draft.url.trim() || this.accepted()) {
          action($r('app.string.save'), () => this.send('Save'), true, () => this.canSave())
        } else if (this.draft.id || this.draftMode === 'asr') {
          action($r('app.string.process_confirm'), () => this.send('Save'), true, () => this.canSave())
        } else {
          action($r('app.string.process_add'), () => this.send('Save'), true, () => this.canSave())
        }
      }.width('100%')
    }.alignItems(HorizontalAlign.Start).width('100%')
  }
  @Builder
  operations(m: Model, index: number) {
    Menu() {
      MenuItem({ content: $r('app.string.edit') }).onClick(() => this.edit(m, 'llm'))
      if (this.config.services?.[0].id !== m.id) {
        MenuItem({ content: $r('app.string.make_default') }).onClick(() => this.change('llmDefault', { id: m.id }))
      }
      if (index > 1) {
        MenuItem({ content: $r('app.string.move_up') }).onClick(() => this.change('llmMove', { id: m.id, index: -1 }))
      }
      if (index > 0 && index < (this.config.services || []).length - 1) {
        MenuItem({ content: $r('app.string.move_down') }).onClick(() => this.change('llmMove', { id: m.id, index: 1 }))
      }
      MenuItem({ content: $r('app.string.remove') }).onClick(() => this.remove(m))
    }
  }
  @Builder
  serviceRow(m: Model, asr: boolean, index: number) {
    Row({ space: 12 }) {
      Image(asr && !m.url ? $r('app.media.ic_laptop') : this.mark(m.provider || '', m.reach)).width(18).height(18)
      Column({ space: 4 }) {
        Row({ space: 8 }) {
          Text(asr ? m.title || m.model || (m.url ? m.reach?.host || m.url : LocalSpeech.supported() ? $r('app.string.system_speech') : $r('app.string.model_unset')) : m.title || m.url).flexShrink(1)
            .fontSize(16).fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
          if (!asr && index === 0 && (this.config.services || []).length > 1) { caption($r('app.string.default_model')) }
        }
        if ((m.url && (!asr || m.title)) || (asr && !m.url && LocalSpeech.supported())) {
          Text(asr && !m.url ? $r('app.string.mandarin') : m.model).fontSize(14).fontColor($r('app.color.dim'))
            .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
        }
        if (this.compact && m.reach && (m.url || LocalSpeech.supported())) { this.destinationLabel(m.reach, asr, index >= 0 && !!m.url && !m.consent) }
      }.alignItems(HorizontalAlign.Start).layoutWeight(1).onClick(() => this.openService(m, asr))
      if (!this.compact && m.reach && (m.url || LocalSpeech.supported())) { this.destinationLabel(m.reach, asr, index >= 0 && !!m.url && !m.consent) }
      if (asr || index < 0) { icon($r('app.media.ic_chevronright'), $r('app.string.edit'), () => this.openService(m, asr)) }
      else {
        Button({ type: ButtonType.Normal }) { Image($r('app.media.ic_more')).width(18).height(18) }
          .width(36).height(36).borderRadius(8).backgroundColor(Color.Transparent).bindMenu(this.operations(m, index))
      }
    }.padding({ left: 16, right: 12, top: 8, bottom: 8 }).width('100%').constraintSize({ minHeight: 64 })
      .borderRadius(16).backgroundColor($r('app.color.fill'))
  }
  private openService(m: Model, asr: boolean): void {
    if (asr && !m.url) { this.chooseAudio(); return }
    this.edit(m, asr ? 'asr' : 'llm')
  }
  private chooseAudio(): void {
    this.edit({ url: '', model: '' }, '')
    this.pickingAudio = true
  }
  @Builder
  audioPicker() {
    Column({ space: 12 }) {
      Row() {
        heading($r('app.string.asr_service'))
        Blank()
        action($r('app.string.cancel'), () => { this.pickingAudio = false })
      }.width('100%')
      if (LocalSpeech.supported() || this.config.asr.url) {
        action(LocalSpeech.supported() ? $r('app.string.system_speech') : $r('app.string.clear'), () => this.edit({ url: '', model: '', clear: true }, 'asr'))
      }
      signal($r('app.string.model_upload'), 'info')
      GridRow({ columns: { xs: 1, sm: 2, md: 2, lg: 2 }, gutter: 8 }) {
        ForEach(this.config.asrPresets || [], (m: Model) => {
          GridCol() {
            Row({ space: 12 }) {
              Image(this.mark(m.provider || '')).width(18).height(18)
              Column() {
                Text(m.title).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                Text(m.model).fontSize(14).fontColor($r('app.color.dim')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
              }.layoutWeight(1).alignItems(HorizontalAlign.Start)
              if (this.config.asr.provider === m.provider) { Image($r('app.media.ic_checkcircle')).width(18).height(18) }
            }.width('100%').height(60).padding({ left: 16, right: 16 }).borderRadius(12)
              .backgroundColor($r('app.color.fill')).onClick(() => this.edit(this.config.asr.provider === m.provider ? this.config.asr : m, 'asr'))
          }
        })
      }.width('100%')
      action($r('app.string.custom'), () => this.edit(this.config.asr.provider === 'custom' ? this.config.asr : { url: '', model: '', provider: 'custom' }, 'asr'))
    }.width('100%').alignItems(HorizontalAlign.Start)
  }
  @Builder
  picker() {
    Column({ space: 8 }) {
      Row() {
        heading($r('app.string.add_llm'))
        Blank()
        action($r('app.string.cancel'), () => { this.picking = false })
      }.width('100%')
      GridRow({ columns: { xs: 1, sm: 2, md: 2, lg: 2 }, gutter: 8 }) {
        ForEach(this.config.presets || [], (m: Model) => {
          GridCol() {
            Row({ space: 12 }) {
              Image(this.mark(m.provider || '')).width(18).height(18)
              Column() {
                Text(m.title).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                if (m.maker && m.maker !== m.title) { caption(m.maker) }
              }.layoutWeight(1).alignItems(HorizontalAlign.Start)
              if (this.config.services?.some(saved => saved.provider === m.provider)) {
                Image($r('app.media.ic_checkcircle')).width(18).height(18)
              }
            }.width('100%').height(60).padding({ left: 16, right: 16 }).borderRadius(12)
              .backgroundColor($r('app.color.fill')).onClick(() => this.edit(m, 'llm'))
          }
        })
      }.width('100%')
      Row({ space: 12 }) {
        Image($r('app.media.ic_link')).width(18).height(18)
        Column() {
          Text($r('app.string.custom')).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
          caption($r('app.string.custom_hint'))
        }.layoutWeight(1).alignItems(HorizontalAlign.Start)
      }.padding({ left: 16, right: 16, top: 10, bottom: 10 }).width('100%').borderRadius(12)
        .backgroundColor($r('app.color.fill')).onClick(() => this.edit({ url: '', model: '', provider: 'custom' }, 'llm'))
      Row({ space: 8 }) {
        Image($r('app.media.ic_laptop')).width(18).height(18)
        Text($r('app.string.device')).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
        Text(this.scanning || this.local.length ? '' : $r('app.string.no_local_chat')).layoutWeight(1)
          .fontSize(14).fontColor($r('app.color.dim'))
        if (this.scanning) { LoadingProgress().width(18).height(18).color($r('app.color.accent')) }
        else { icon($r('app.media.ic_restart'), $r('app.string.recheck'), () => this.detect()) }
      }.width('100%').margin({ top: 16 })
      ForEach(this.local, (m: Model) => { this.serviceRow(m, false, -1) })
    }.width('100%').alignItems(HorizontalAlign.Start)
  }
  @Builder
  useMenu(use: string) {
    Menu() {
      MenuItem({ content: $r('app.string.default_model') }).onClick(() => this.change('llmUse', { value: use }))
      ForEach(this.config.services || [], (m: Model) => {
        MenuItem({ content: (m.title || m.url) + ' · ' + m.model }).selected(this.config.uses?.[use] === m.id)
          .onClick(() => this.change('llmUse', { value: use, id: m.id }))
      })
    }
  }
  private routeName(use: string): ResourceStr {
    const model = this.config.services?.find(m => m.id === this.config.uses?.[use])
    return model ? (model.title || model.url) + ' · ' + model.model : $r('app.string.default_model')
  }
  @Builder
  route(label: Resource, use: string) {
    Row({ space: 12 }) {
      caption(label)
      Blank()
      Text(this.routeName(use)).fontSize(14).fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
      Image($r('app.media.ic_chevrondown')).width(16).height(16)
    }.height(36).width('100%').bindMenu(this.useMenu(use))
  }
  build() {
    Column({ space: 16 }) {
      if (this.draftMode) { this.editor() }
      else if (this.pickingAudio) { this.audioPicker() }
      else if (this.picking) { this.picker() }
      else {
        if (this.config.privacy?.text && (this.config.privacy.local || (this.config.backup && (this.config.services || []).length > 1)) && (this.config.asr.url || LocalSpeech.supported())) {
          Row() {
            signal(this.config.privacy.text, this.config.privacy.local ? 'good' : 'info')
          }.width('100%').padding({ left: 16, right: 16, top: 12, bottom: 12 }).borderRadius(16)
            .backgroundColor(this.config.privacy.local ? $r('app.color.good_soft') : $r('app.color.info_soft')).margin({ bottom: 12 })
        }
        Row({ space: 8 }) {
          Image($r('app.media.ic_subtitles')).width(18).height(18)
          heading($r('app.string.asr_service'))
        }
        this.serviceRow(this.config.asr, true, 0)
        if (LocalSpeech.supported() && this.config.asr.url) { caption($r('app.string.model_hint')) }
        Row({ space: 8 }) {
          Image($r('app.media.ic_sparkles')).width(18).height(18)
          heading($r('app.string.text_service'))
        }.margin({ top: 20 })
        if (!this.config.services?.length) {
          Row({ space: 12 }) {
            Image($r('app.media.ic_add')).width(18).height(18)
            Column() {
              Text($r('app.string.add_llm')).fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
              caption($r('app.string.llm_hint'))
            }.layoutWeight(1).alignItems(HorizontalAlign.Start)
            Image($r('app.media.ic_chevronright')).width(18).height(18).margin({ right: 8 })
          }.width('100%').constraintSize({ minHeight: 64 }).padding({ left: 16, right: 12, top: 8, bottom: 8 }).borderRadius(16)
            .backgroundColor($r('app.color.fill')).onClick(() => this.add())
        } else {
          ForEach(this.config.services || [], (m: Model, index: number) => { this.serviceRow(m, false, index) })
          action($r('app.string.add_llm'), () => this.add())
        }
        if (this.config.liveModel) { signal($r('app.string.model_local'), 'info') }
        if ((this.config.services || []).length > 1) {
          this.route($r('app.string.notes'), 'notes')
          this.route($r('app.string.ask'), 'ask')
          this.route($r('app.string.insight'), 'insight')
          Row({ space: 16 }) {
            Text($r('app.string.backup')).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
            Toggle({ type: ToggleType.Switch, isOn: !!this.config.backup }).selectedColor($r('app.color.accent'))
              .onChange((v: boolean) => { if (v !== !!this.config.backup) { this.change('llmBackup', { enabled: v }) } })
          }.width('100%')
          caption($r('app.string.backup_hint'))
        }
      }
      if (this.saving) { LoadingProgress().height(20).width(20).color($r('app.color.accent')) }
      if (!this.draftMode && this.message) { signal(this.message, this.tone) }
    }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.saving)
      .onAreaChange((_old: Area, area: Area) => { this.compact = Number(area.width) < 580 })
  }
}

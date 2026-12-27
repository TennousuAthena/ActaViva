import { common } from '@kit.AbilityKit'
import { Model, Models, Store } from './Store'
import { LocalSpeech } from './Speech'
import { readTheme, theme, preferred, setLanguage } from './Theme'
import { action, heading, caption } from './Controls'

@Component
export struct Settings {
  store: Store = new Store()
  config: Models = { asr: { url: '', model: '' }, llm: { url: '', model: '' } }
  saved: (config: Models) => void = () => {}
  licenses: () => void = () => {}
  @State lang: string = preferred()
  @State appearance: number = -1
  @State asr: Model = { url: '', model: '' }
  @State llm: Model = { url: '', model: '' }
  @State disableSystem: boolean = false
  @State saving: boolean = false
  @State message: ResourceStr = ''
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  aboutToAppear(): void {
    this.appearance = readTheme(this.ctx())
    this.disableSystem = !!this.config.disableSystem
    this.asr = this.config.asr
    this.llm = this.config.llm
  }
  private async save(): Promise<void> {
    if (this.saving) { return }
    this.saving = true
    try {
      const next = await this.store.call<Models>('settings', { asr: this.asr, llm: this.llm, disableSystem: this.disableSystem })
      this.asr = next.asr
      this.llm = next.llm
      this.saved(next)
      this.message = $r('app.string.saved')
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
    this.saving = false
  }
  @Builder
  option(title: Resource, value: number) {
    Button(title, { type: ButtonType.Normal }).height(32).fontSize(14).fontColor($r('app.color.ink')).borderRadius(8)
      .backgroundColor(this.appearance === value ? $r('app.color.page') : Color.Transparent)
      .onClick(() => {
        try { theme(this.ctx(), value, true); this.appearance = value } catch (_) { this.message = $r('app.string.failed') }
      })
  }
  @Builder
  langButton(label: ResourceStr, value: string) {
    Button(label, { type: ButtonType.Normal }).height(32).fontSize(14).fontColor($r('app.color.ink')).borderRadius(8)
      .padding({ left: 12, right: 12 }).backgroundColor(this.lang === value ? $r('app.color.page') : Color.Transparent)
      .onClick(() => {
        try { setLanguage(this.ctx(), value); this.lang = value } catch (_) { this.message = $r('app.string.failed') }
      })
  }
  private update(isASR: boolean, old: Model, url: string, model: string, key: string, clear: boolean): void {
    const newAddress = url !== old.url
    const next: Model = { url: url, model: model, key: newAddress ? '' : key,
      saved: old.saved && !newAddress && !clear, clear: clear || newAddress }
    if (isASR) { this.asr = next } else { this.llm = next }
    this.message = ''
  }
  private model(isASR: boolean): Model { return isASR ? this.asr : this.llm }
  @Builder
  service(isASR: boolean) {
    Column({ space: 12 }) {
      Row() {
        heading(isASR ? $r('app.string.asr_service') : $r('app.string.text_service'))
        Blank()
        if (this.model(isASR).url || this.model(isASR).model || this.model(isASR).saved || this.model(isASR).key) {
          Text($r('app.string.clear')).fontColor($r('app.color.accent')).fontSize(14)
            .onClick(() => this.update(isASR, this.model(isASR), '', '', '', true))
        }
      }.width('100%')
      TextInput({ text: this.model(isASR).url, placeholder: $r('app.string.address') })
        .fontSize(14).height(40).borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
        .onChange((s: string) => this.update(isASR, this.model(isASR), s, this.model(isASR).model, '', true))
      Row({ space: 12 }) {
        TextInput({ text: this.model(isASR).model, placeholder: $r('app.string.model') }).height(40).layoutWeight(1)
          .fontSize(14).borderRadius(8).backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
          .onChange((s: string) => this.update(isASR, this.model(isASR), this.model(isASR).url, s, this.model(isASR).key || '', !!this.model(isASR).clear))
        TextInput({ text: this.model(isASR).key || '', placeholder: this.model(isASR).saved ? $r('app.string.key_saved') : $r('app.string.key') })
          .type(InputType.Password).height(40).layoutWeight(1).fontSize(14).borderRadius(8)
          .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink'))
          .onChange((s: string) => this.update(isASR, this.model(isASR), this.model(isASR).url, this.model(isASR).model, s, true))
      }
      if (this.model(isASR).url.trim()) {
        caption(isASR ? $r('app.string.warn_asr') : $r('app.string.warn_llm'))
        if (this.model(isASR).url.startsWith('http://')) { caption($r('app.string.warn_http')) }
        if (isASR && LocalSpeech.supported()) {
          Row({ space: 12 }) {
            Toggle({ type: ToggleType.Switch, isOn: !this.disableSystem }).selectedColor($r('app.color.accent'))
              .onChange((enabled: boolean) => { this.disableSystem = !enabled; this.message = '' })
            Text($r('app.string.system_fallback')).fontSize(14).fontColor($r('app.color.ink')).layoutWeight(1)
          }.width('100%')
        }
        if (/^https?:\/\/(localhost|127\.|\[::1\])/.test(this.model(isASR).url)) { caption($r('app.string.warn_local')) }
      }
    }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.saving)
  }
  build() {
    Scroll() {
      Column({ space: 32 }) {
        Row() {
          heading($r('app.string.theme'))
          Blank()
          Row({ space: 4 }) {
            this.option($r('app.string.auto_theme'), -1)
            this.option($r('app.string.light_theme'), 1)
            this.option($r('app.string.dark_theme'), 0)
          }.padding(4).borderRadius(12).backgroundColor($r('app.color.fill'))
        }.width('100%')
        Row() {
          heading($r('app.string.language'))
          Blank()
          Row({ space: 4 }) {
            this.langButton($r('app.string.auto_theme'), '')
            this.langButton('简体中文', 'zh-Hans')
            this.langButton('繁體中文', 'zh-Hant')
            this.langButton('English', 'en')
          }.padding(4).borderRadius(12).backgroundColor($r('app.color.fill'))
        }.width('100%')
        this.service(true)
        this.service(false)
        Row({ space: 16 }) {
          action($r('app.string.save'), () => this.save(), true, () => !this.saving)
          if (this.message) { Text(this.message).fontSize(14).fontColor($r('app.color.dim')) }
        }
        Text($r('app.string.licenses')).fontSize(14).fontColor($r('app.color.dim')).onClick(this.licenses)
      }.width('100%').constraintSize({ maxWidth: 680 }).alignItems(HorizontalAlign.Start).padding({ top: 16, bottom: 32, left: 12, right: 12 })
    }.width('100%').height('100%').align(Alignment.Top)
  }
}

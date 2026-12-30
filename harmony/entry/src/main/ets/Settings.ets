import { LengthMetrics } from '@kit.ArkUI'
import { common } from '@kit.AbilityKit'
import { Models, Store } from './Store'
import { readTheme, theme, preferred, setLanguage } from './Theme'
import { Avatar } from './Looks'
import { action, heading, caption, PageBack, mobileLink, touchIcon } from './Controls'
import { Vocabulary, splitNames } from './Words'
import { ModelSettings } from './Models'
import { AgentSettings } from './Agent'
import { About } from './About'
import { Updates } from './Updates'
import { PackDownloads } from './Transfers'
import { LibraryExport } from './LibraryExport'

@Component
export struct Settings {
  store: Store = new Store()
  @ObjectLink updates: Updates
  @ObjectLink downloads: PackDownloads
  @Prop config: Models
  restartGuide: () => void = () => {}
  saved: (config: Models) => void = () => {}
  @Prop @Watch('guideChanged') guideStep: number = -1
  private guideChanged(): void {
    if (this.guideStep === 8) { this.sectionId = 'about'; this.scroller.scrollEdge(Edge.Top) }
    if (this.guideStep === 6 || this.guideStep === 7) { this.sectionId = 'models' }
  }
  mobile: boolean = false
  pageBack: PageBack = new PageBack()
  close: () => void = () => {}
  @Prop setup: string = ''
  private inside: PageBack = new PageBack()
  private leave(): boolean {
    if (this.inside.handle()) { return true }
    if (!this.sectionId || this.models) { return false }
    this.sectionId = ''
    return true
  }
  aboutToDisappear(): void { this.pageBack.handle = () => false }
  models: boolean = false
  @State sectionId: string = 'general'
  @State lang: string = preferred()
  @State appearance: number = -1
  @State owner: string = ''
  @State aliases: string = ''
  @State message: ResourceStr = ''
  @State busy: boolean = false
  @Prop recording: boolean = false
  @Prop pending: boolean = false
  @State exporting: boolean = false
  lock: (value: boolean) => void = () => {}
  private scroller: Scroller = new Scroller()
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  private async chooseLanguage(code: string): Promise<void> {
    try {
      setLanguage(this.ctx(), code)
      this.lang = code
      if (this.mobile) { await this.store.call<boolean>('configure') }
      // The privacy summary comes from the shared library in the requested language.
      const next = await this.store.call<Models>('config')
      if (this.lang === code) { this.config = next; this.saved(next) }
    } catch (_) { this.message = $r('app.string.failed') }
  }
  aboutToAppear(): void {
    this.appearance = readTheme(this.ctx())
    this.sectionId = this.models ? 'models' : this.updates.enabled && this.updates.result?.state === 'available' ? 'about' : 'general'
    if (this.mobile) {
      this.sectionId = this.models ? 'models' : ''
      this.pageBack.handle = () => this.leave()
    }
    this.guideChanged()
    this.owner = this.config.owner || ''
    this.aliases = (this.config.aliases || []).join(', ')
  }
  private saveProfile(): void {
    if (this.owner.trim() === this.config.owner) { this.profile(); return }
    this.getUIContext().showAlertDialog({ title: this.owner.trim(), message: $r('app.string.owner_rename'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.save'), action: () => this.profile() } })
  }
  private async profile(): Promise<void> {
    this.busy = true
    try {
      const config = await this.store.call<Models>('owner', { value: this.owner, values: splitNames(this.aliases) })
      this.owner = config.owner || ''
      this.aliases = (config.aliases || []).join(', ')
      this.config = config
      this.saved(config)
      this.message = $r('app.string.saved')
    } catch (e) { this.message = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  @Builder
  section(symbol: Resource, label: ResourceStr, id: string) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 6 }) {
        Image(symbol).width(18).height(18)
        Text(label).fontSize(14).maxFontScale(1.4).fontColor($r('app.color.ink')).fontFamily('Geist')
        if (id === 'about' && this.sectionId !== id && this.updates.enabled && this.updates.result?.state === 'available') {
          Circle().width(8).height(8).fill($r('app.color.error')).accessibilityText($r('app.string.update_available'))
        }
      }
    }.id('settings-' + id).constraintSize({ minHeight: 36 }).padding({ left: 10, right: 10, top: 6, bottom: 6 }).borderRadius(8)
      .backgroundColor(this.sectionId === id ? $r('app.color.fill') : Color.Transparent)
      .onClick(() => {
        if (this.sectionId !== 'about') { this.scroller.scrollEdge(Edge.Top) }
        this.sectionId = id
        this.message = ''
      })
  }
  @Builder
  general() {
    Row({ space: 8 }) {
      Image($r('app.media.ic_laptop')).width(18).height(18)
      heading($r('app.string.device'))
    }
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(6) } }) {
      Text($r('app.string.language')).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ minWidth: 100 })
      Select([{ value: $r('app.string.auto_theme') }, { value: '简体中文' }, { value: '繁體中文' }, { value: 'English' }])
        .selected(['', 'zh-Hans', 'zh-Hant', 'en'].indexOf(this.lang))
        .value(this.lang ? this.lang === 'en' ? 'English' : this.lang === 'zh-Hans' ? '简体中文' : '繁體中文' : $r('app.string.auto_theme'))
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).borderRadius(8).constraintSize({ minHeight: 40, minWidth: 160 }).flexGrow(1)
        .onSelect(i => this.chooseLanguage(['', 'zh-Hans', 'zh-Hant', 'en'][i]))
    }.width('100%')
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(6) } }) {
      Text($r('app.string.theme')).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ minWidth: 100 })
      Select([{ value: $r('app.string.auto_theme') }, { value: $r('app.string.light_theme') }, { value: $r('app.string.dark_theme') }])
        .selected([-1, 1, 0].indexOf(this.appearance))
        .value(this.appearance === -1 ? $r('app.string.auto_theme') : this.appearance === 1 ? $r('app.string.light_theme') : $r('app.string.dark_theme'))
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).borderRadius(8).constraintSize({ minHeight: 40, minWidth: 160 }).flexGrow(1)
        .onSelect(i => {
          const mode = [-1, 1, 0][i]
          try { theme(this.ctx(), mode, true); this.appearance = mode } catch (_) { this.message = $r('app.string.failed') }
        })
    }.width('100%')
    if (!this.mobile) {
      Row({ space: 12 }) {
        Text($r('app.string.location')).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ minWidth: 100 })
        Text(this.store.home).fontSize(14).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp).layoutWeight(1)
      }.width('100%').constraintSize({ minHeight: 40 })
    }
    action($r('app.string.guide_start'), () => this.restartGuide(), false, () => !this.exporting && !this.recording)
    if (!this.mobile) {
      LibraryExport({ store: this.store, recording: this.recording, pending: this.pending,
        lock: (v: boolean) => { this.exporting = v; this.lock(v) } })
    }
    Row({ space: 8 }) {
      Image($r('app.media.ic_user')).width(18).height(18)
      heading($r('app.string.profile'))
    }.margin({ top: 20 })
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(6) } }) {
      Text($r('app.string.owner')).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ minWidth: 100 })
      TextInput({ text: this.owner }).fontSize(14).constraintSize({ minHeight: 40, minWidth: 160 }).borderRadius(8).flexGrow(1).backgroundColor($r('app.color.fill'))
        .fontColor($r('app.color.ink')).onChange(v => { this.owner = v; this.message = '' })
    }.width('100%')
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(6) } }) {
      Text($r('app.string.aliases')).fontSize(14).fontColor($r('app.color.dim')).constraintSize({ minWidth: 100 })
      TextInput({ text: this.aliases }).fontSize(14).constraintSize({ minHeight: 40, minWidth: 160 }).borderRadius(8).flexGrow(1).backgroundColor($r('app.color.fill'))
        .fontColor($r('app.color.ink')).onChange(v => { this.aliases = v; this.message = '' })
    }.width('100%')
    if (this.owner !== this.config.owner || this.aliases !== (this.config.aliases || []).join(', ')) {
      action($r('app.string.save'), () => this.saveProfile(), true, () => !this.busy && !!this.owner.trim())
    }
    if (this.message) { caption(() => this.message) }
  }
  private label(): Resource {
    if (this.sectionId === 'general') { return $r('app.string.general') }
    if (this.sectionId === 'models') { return $r('app.string.models') }
    if (this.sectionId === 'words') { return $r('app.string.words') }
    if (this.sectionId === 'kinds') { return $r('app.string.mobile_categories') }
    if (this.sectionId === 'about') { return $r('app.string.about') }
    return $r('app.string.settings')
  }
  @Builder
  menu() {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Avatar({ name: this.config.owner || '', diameter: 44 })
        Column({ space: 4 }) {
          Text(this.config.owner || $r('app.string.profile')).fontSize(18).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
          caption($r('app.string.general'))
        }.layoutWeight(1).alignItems(HorizontalAlign.Start)
        Image($r('app.media.ic_chevronright')).width(18).height(18)
      }.width('100%').padding({ top: 12, bottom: 12 })
    }.padding(0).width('100%').backgroundColor(Color.Transparent).onClick(() => { this.sectionId = 'general' })
    Column() {
      mobileLink($r('app.media.ic_cpu'), $r('app.string.models'), () => { this.sectionId = 'models' })
      mobileLink($r('app.media.ic_bookopen'), $r('app.string.words'), () => { this.sectionId = 'words' })
      mobileLink($r('app.media.ic_category'), $r('app.string.mobile_categories'), () => { this.sectionId = 'kinds' })
    }.width('100%')
    mobileLink($r('app.media.ic_infocircle'), $r('app.string.about'), () => { this.sectionId = 'about' })
  }
  @Builder
  handheld() {
    Column({ space: 16 }) {
      Row({ space: 8 }) {
        if (this.sectionId) {
          touchIcon($r('app.media.ic_chevronleft'), $r('app.string.back'), () => { if (!this.leave()) { this.close() } })
        }
        Text(this.label()).fontSize(this.sectionId ? 22 : 28).fontWeight(FontWeight.Bold).maxFontScale(1.5)
          .fontColor($r('app.color.ink')).layoutWeight(1)
        if (!this.sectionId) {
          Button($r('app.string.guide_end')).constraintSize({ minHeight: 44 }).fontSize(16).maxFontScale(1.4).fontColor($r('app.color.accent'))
            .backgroundColor(Color.Transparent).onClick(this.close)
        }
      }.width('100%')
      if (this.sectionId === 'about') {
        About({ mobile: true, pageBack: this.inside, store: this.store, updates: this.updates }).layoutWeight(1)
      } else {
        Scroll(this.scroller) {
          Column({ space: 16 }) {
            if (!this.sectionId) { this.menu() }
            else if (this.sectionId === 'general') { this.general() }
            else if (this.sectionId === 'models') {
              ModelSettings({ mobile: true, pageBack: this.inside, setup: this.setup, store: this.store, downloads: this.downloads, config: this.config,
                saved: (v: Models) => { this.config = v; this.saved(v) } })
            } else { Vocabulary({ mobile: true, store: this.store, categories: this.sectionId === 'kinds' }) }
          }.width('100%').alignItems(HorizontalAlign.Start).padding({ right: 8, bottom: 32 })
        }.layoutWeight(1).width('100%').align(Alignment.TopStart)
      }
    }.width('100%').constraintSize({ maxWidth: 680 }).height('100%').alignItems(HorizontalAlign.Start).padding(20)
  }
  build() {
    if (this.mobile) { this.handheld() } else { this.desktop() }
  }
  @Builder
  desktop() {
    Column({ space: 24 }) {
      heading($r('app.string.settings'))
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(2), cross: LengthMetrics.vp(4) } }) {
        this.section($r('app.media.ic_settings2'), $r('app.string.general'), 'general')
        this.section($r('app.media.ic_cpu'), $r('app.string.models'), 'models')
        this.section($r('app.media.ic_bookopen'), $r('app.string.words'), 'words')
        this.section($r('app.media.ic_category'), $r('app.string.kinds'), 'kinds')
        if (!this.mobile) {
          this.section($r('app.media.ic_plug'), 'Agent', 'agent')
          this.section($r('app.media.ic_infocircle'), $r('app.string.about'), 'about')
        }
      }.id('settings-sections').width('100%').enabled(!this.exporting)
      if (this.sectionId === 'about') {
        About({ store: this.store, updates: this.updates }).layoutWeight(1).width('100%')
      } else {
        Scroll(this.scroller) {
          Column({ space: 16 }) {
            if (this.sectionId === 'general') { this.general() }
            else if (this.sectionId === 'models') {
              ModelSettings({ setup: this.setup, store: this.store, downloads: this.downloads, config: this.config, saved: (v: Models) => { this.config = v; this.saved(v) } })
            } else if (this.sectionId === 'agent') { AgentSettings({ store: this.store }) }
            else { Vocabulary({ store: this.store, categories: this.sectionId === 'kinds' }) }
          }.width('100%').alignItems(HorizontalAlign.Start).padding({ bottom: 32 })
        }.layoutWeight(1).width('100%').align(Alignment.TopStart)
      }
    }.width('100%').constraintSize({ maxWidth: 760 }).height('100%').alignItems(HorizontalAlign.Start)
  }
}

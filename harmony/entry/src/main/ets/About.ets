import { LengthMetrics } from '@kit.ArkUI'
import { GuideTargets } from './Guide'
import { common } from '@kit.AbilityKit'
import { util } from '@kit.ArkTS'
import { pasteboard } from '@kit.BasicServicesKit'
import { Store } from './Store'
import { Updates } from './Updates'
import { language } from './Theme'
import { heading, caption, icon, signal, PageBack } from './Controls'

interface ProjectInfo {
  version: string; commit: string; build: string; development: boolean
  website: string; github: string; releases: string
}

@Component
export struct About {
  @Consume targets: GuideTargets
  mobile: boolean = false
  pageBack: PageBack = new PageBack()
  store: Store = new Store()
  @State project: ProjectInfo = { version: '', commit: '', build: '', development: false, website: '', github: '', releases: '' }
  @ObjectLink updates: Updates
  @State title: ResourceStr = ''
  @State paragraphs: string[] = []
  private gone: boolean = false
  @State checkedHere: boolean = false
  private check(): void { this.checkedHere = true; this.updates.check(false) }
  private canDownload(): boolean { return !this.updates.failed && this.updates.result?.state === 'available' }
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  private toast(message: Resource): void {
    if (this.gone) { return }
    try { this.getUIContext().getPromptAction().showToast({ message: message }) } catch (_) {}
  }
  aboutToAppear(): void {
    this.pageBack.handle = () => {
      if (!this.title) { return false }
      this.title = ''; this.paragraphs = []; return true
    }
    this.gone = false
    this.store.call<ProjectInfo>('project').then((v: ProjectInfo) => { if (!this.gone) { this.project = v } })
      .catch(() => this.toast($r('app.string.failed')))
  }
  aboutToDisappear(): void { this.gone = true; this.pageBack.handle = () => false }
  private address(page: string): string {
    if (page === 'website') { return this.project.website }
    if (page === 'github') { return this.project.github }
    const version = this.updates.result?.version || ''
    if (page === 'download' && /^\d+\.\d+\.\d+$/.test(version)) {
      return this.project.releases + '/download/v' + version + '/ActaViva-' + version + '-unsigned.hap'
    }
    return this.project.releases
  }
  private async open(page: string): Promise<void> {
    if (!this.project.website) { this.toast($r('app.string.open_failed')); return }
    const url = this.address(page)
    try { await this.ctx().openLink(url, { appLinkingOnly: false }) }
    catch (_) { this.toast($r('app.string.open_failed')) }
  }
  private async copy(value: string): Promise<void> {
    if (!value) { return }
    try {
      const data = pasteboard.createData(pasteboard.MIMETYPE_TEXT_PLAIN, value)
      const props = data.getProperty()
      props.shareOption = pasteboard.ShareOption.LOCALDEVICE
      data.setProperty(props)
      await pasteboard.getSystemPasteboard().setData(data)
      this.toast($r('app.string.copied'))
    } catch (_) { this.toast($r('app.string.failed')) }
  }
  private async read(name: string, title: Resource): Promise<void> {
    const lang = language()
    const policy = lang === 'en' ? 'privacy.md' : lang === 'zh-Hant' ? 'privacy.zh-TW.md' : 'privacy.zh-CN.md'
    try {
      const raw = await this.ctx().resourceManager.getRawFileContent(name === 'privacy' ? policy : name)
      if (this.gone) { return }
      const text = util.TextDecoder.create('utf-8').decodeToString(raw).replace(/\r\n/g, '\n')
      this.paragraphs = (name === 'privacy' ? text.replace(/^# .*\n/, '') : text).trim().split(/\n\n+/)
      this.title = title
    } catch (_) { this.toast($r('app.string.read_failed')) }
  }
  @Builder
  link(symbol: Resource, label: Resource, page: string) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Image(symbol).width(18).height(18)
        Text(label).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
        if (page === 'LICENSE') { caption('MIT') }
        Image(page === 'releases' ? $r('app.media.ic_arrowupright') : $r('app.media.ic_chevronright')).width(18).height(18)
      }.width('100%').padding({ left: 12, right: 12, top: 10, bottom: 10 })
    }.width('100%').constraintSize({ minHeight: 48 }).borderRadius(12).backgroundColor(Color.Transparent).padding(0)
      .onClick(() => { if (page === 'releases') { this.open(page) } else { this.read(page, label) } })
  }
  @Builder
  site(symbol: Resource, label: ResourceStr, page: string) {
    Stack({ alignContent: Alignment.End }) {
      Button({ type: ButtonType.Normal }) {
        Row({ space: 12 }) {
          Image(symbol).width(18).height(18)
          Text(label).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
          Image($r('app.media.ic_arrowupright')).width(18).height(18)
        }.width('100%').padding({ left: 12, right: 48, top: 10, bottom: 10 })
      }.width('100%').constraintSize({ minHeight: 48 }).backgroundColor(Color.Transparent).padding(0).borderRadius(12)
        .accessibilityDescription(this.address(page)).onClick(() => this.open(page))
      Row() {
        icon($r('app.media.ic_copy'), $r('app.string.copy_url'), () => this.copy(this.address(page)))
      }.margin({ right: 4 })
    }.width('100%')
  }
  @Builder
  overview() {
    Scroll() {
      Column({ space: 4 }) {
        Row({ space: 16 }) {
          Image($r('app.media.app_icon')).width(64).height(64).borderRadius(14)
          Column({ space: 4 }) {
            Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(4) } }) {
              heading($r('app.string.app_name'))
              if (this.project.development) {
                Text($r('app.string.dev_build')).fontSize(14).maxFontScale(1.35).fontWeight(FontWeight.Medium)
                  .fontColor($r('app.color.development')).backgroundColor($r('app.color.development_soft'))
                  .padding({ left: 8, right: 8, top: 2, bottom: 2 }).borderRadius(8)
              }
            }
            if (this.project.version) {
              Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(6), cross: LengthMetrics.vp(2) } }) {
                Text($r('app.string.version_text', this.project.version)).fontSize(14).fontColor($r('app.color.dim'))
                if (this.project.commit) {
                  Text('·').fontSize(14).fontColor($r('app.color.dim'))
                  Text(this.project.commit).fontSize(14).fontFamily('monospace').fontColor($r('app.color.dim'))
                }
              }.width('100%').onClick(() => this.copy(this.project.build)).accessibilityDescription($r('app.string.copy_version'))
            }
          }.layoutWeight(1).alignItems(HorizontalAlign.Start)
          if (!this.mobile) {
          Column() {
            Row({ space: 8 }) {
              if (!this.updates.busy && this.canDownload()) {
                icon($r('app.media.ic_restart'), $r('app.string.check_updates'), () => this.check())
              }
              Button(this.updates.busy ? $r('app.string.checking') : this.canDownload() ? $r('app.string.download_update') : $r('app.string.check_updates'),
                { type: ButtonType.Normal }).constraintSize({ minHeight: 40 }).borderRadius(12).fontSize(14).maxFontScale(1.4).padding({ left: 16, right: 16, top: 8, bottom: 8 })
                .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).enabled(!this.updates.busy).onClick(() => {
                  if (this.canDownload()) { this.open('download') }
                  else { this.check() }
                })
            }
            if (this.updates.result && !this.updates.busy && !this.updates.failed &&
              (this.updates.result.state === 'available' || this.checkedHere)) {
              caption(() => this.updates.result!.text)
            }
          }.alignItems(HorizontalAlign.End)
          }
        }.width('100%')
        if (!this.mobile) {
        if (this.updates.failed) { signal($r('app.string.update_failed'), 'error') }
        if (this.canDownload()) {
          Text($r('app.string.sign_hap')).fontSize(14).fontColor($r('app.color.dim')).width('100%').textAlign(TextAlign.End)
        }
        Row({ space: 12 }) {
          Image($r('app.media.ic_restart')).width(18).height(18)
          Text($r('app.string.auto_updates')).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
          Toggle({ type: ToggleType.Switch, isOn: this.updates.enabled }).selectedColor($r('app.color.accent'))
            .accessibilityText($r('app.string.auto_updates')).enabled(this.updates.ready && !this.updates.saving)
            .onChange(v => this.updates.save(v))
        }.width('100%').constraintSize({ minHeight: 48 }).padding({ left: 12, right: 12, top: 8, bottom: 8 }).margin({ top: 20 })
          .onAreaChange((_, area: Area) => this.targets.set(8, area))
        }
        this.site($r('app.media.ic_globe'), $r('app.string.project_site'), 'website')
        this.site($r('app.media.ic_github'), 'GitHub', 'github')
        this.link($r('app.media.ic_history'), $r('app.string.releases'), 'releases')
        this.link($r('app.media.ic_documenttext'), $r('app.string.open_license'), 'LICENSE')
        this.link($r('app.media.ic_bookopen'), $r('app.string.licenses'), 'licenses.txt')
        this.link($r('app.media.ic_shieldcheck'), $r('app.string.privacy_policy'), 'privacy')
        Text('© 2026 TennousuAthena').fontSize(14).fontColor($r('app.color.dim')).margin({ left: 12, top: 28 })
      }.width('100%').alignItems(HorizontalAlign.Start).padding({ bottom: 32 })
    }.layoutWeight(1).width('100%').align(Alignment.TopStart)
  }
  build() {
    Column({ space: 16 }) {
      if (this.title) {
        Row({ space: 12 }) {
          icon($r('app.media.ic_arrowleft'), $r('app.string.back'), () => { this.title = ''; this.paragraphs = [] })
          heading(this.title)
        }.width('100%')
        List({ space: 12 }) {
          ForEach(this.paragraphs, (part: string) => {
            ListItem() {
              Text(part.replace(/^## /, '')).fontSize(part.startsWith('## ') ? 16 : 14).lineHeight(24)
                .fontWeight(part.startsWith('## ') ? FontWeight.Bold : FontWeight.Normal)
                .width('100%').fontColor($r('app.color.ink')).copyOption(CopyOptions.LocalDevice)
            }
          }, (_: string, i: number) => String(i))
        }.layoutWeight(1).width('100%')
      } else { this.overview() }
    }.height('100%').width('100%').alignItems(HorizontalAlign.Start)
  }
}

import { common } from '@kit.AbilityKit'
import { LengthMetrics } from '@kit.ArkUI'
import { Models, Store, TinyPack } from './Store'
import { PackDownloads } from './Transfers'
import { action, caption, heading, icon, signal } from './Controls'

@Component
export struct LanguagePacks {
  store: Store = new Store()
  @ObjectLink @Watch('onDownloadsChange') downloads: PackDownloads
  @Prop config: Models
  mobile: boolean = false
  back: () => void = () => {}
  changed: (next: Models) => void = () => {}
  @State packs: TinyPack[] = []
  @State loading: boolean = true
  @State hub: string = ''
  @State localFailure: ResourceStr = ''
  private wasActive: boolean = false
  private gone: boolean = false

  aboutToAppear(): void {
    this.hub = this.config.hub || ''
    this.wasActive = !!this.downloads.activeFile
    this.refresh()
  }

  // Leaving LanguagePacks must NOT cancel an in-flight download.
  aboutToDisappear(): void {
    this.gone = true
  }

  private onDownloadsChange(): void {
    const active = !!this.downloads.activeFile
    if (this.wasActive && !active && !this.gone) {
      this.refresh()
    }
    this.wasActive = active
  }

  private async refresh(): Promise<void> {
    this.loading = true
    try {
      const list = await this.store.call<TinyPack[]>('tinyPacks')
      if (!this.gone) {
        this.packs = list.slice().sort((a: TinyPack, b: TinyPack) => (b.Recommended ? 1 : 0) - (a.Recommended ? 1 : 0))
      }
    } catch (e) {
      if (!this.gone) { this.localFailure = (e as Error).message || $r('app.string.failed') }
    } finally {
      if (!this.gone) { this.loading = false }
    }
  }

  private async selectHub(value: string): Promise<void> {
    if (value === this.hub || this.downloads.activeFile) { return }
    this.localFailure = ''
    try {
      const next = await this.store.call<Models>('modelHub', { value: value })
      if (!this.gone) {
        this.hub = next.hub || ''
        this.changed(next)
      }
    } catch (e) {
      if (!this.gone) { this.localFailure = (e as Error).message || $r('app.string.failed') }
    }
  }

  private fontScale(): number {
    return (this.getUIContext().getHostContext() as common.UIAbilityContext)?.config?.fontSizeScale ?? 1
  }
  private formatSize(bytes: number): string {
    return String(Math.max(1, Math.ceil(bytes / 1000000))) + ' MB'
  }

  private confirmDelete(pack: TinyPack): void {
    if (this.downloads.activeFile) { return }
    this.getUIContext().showAlertDialog({
      title: $r('app.string.pack_delete_confirm', pack.Label),
      message: this.formatSize(pack.Size),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: {
        value: $r('app.string.delete_item'),
        action: () => { this.localFailure = ''; this.downloads.remove(pack.File) }
      }
    })
  }

  build() {
    Column({ space: 16 }) {
      Row({ space: 8 }) {
        if (!this.mobile) { icon($r('app.media.ic_chevronleft'), $r('app.string.back'), this.back) }
        heading($r('app.string.language_packs'))
      }.width('100%')
      Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, justifyContent: FlexAlign.SpaceBetween, space: { main: LengthMetrics.vp(12), cross: LengthMetrics.vp(8) } }) {
        Text($r('app.string.download_source')).fontSize(14)
          .fontColor($r('app.color.ink'))
        Select([{ value: $r('app.string.auto_source') }, { value: 'Hugging Face' }, { value: 'hf-mirror.com' }])
          .selected(['', 'huggingface', 'mirror'].indexOf(this.hub))
          .value(this.hub === 'huggingface' ? 'Hugging Face' : this.hub === 'mirror' ? 'hf-mirror.com' : $r('app.string.auto_source'))
          .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).borderRadius(8)
          .constraintSize({ minHeight: this.mobile ? 44 : 36, maxWidth: '100%' })
          .enabled(!this.downloads.activeFile)
          .onSelect(i => this.selectHub(['', 'huggingface', 'mirror'][i]))
      }.width('100%')
      if (this.localFailure || this.downloads.failure) { signal(this.localFailure || this.downloads.failure, 'error') }
      if (this.loading && !this.packs.length) {
        LoadingProgress().width(24).height(24).color($r('app.color.accent'))
      } else {
        Column({ space: 8 }) {
          ForEach(this.packs, (pack: TinyPack) => {
            Column({ space: 8 }) {
              if (this.fontScale() >= 1.4) {
                Text(pack.Recommended ? $r('app.string.pack_recommended', pack.Label) : pack.Label)
                  .fontSize(16).fontColor($r('app.color.ink')).width('100%')
                Row({ space: 12 }) {
                  caption(this.formatSize(pack.Size))
                  Blank()
                  if (this.downloads.activeFile === pack.File && !this.downloads.deleting) {
                    action($r('app.string.cancel'), () => this.downloads.cancel())
                  } else if (pack.Present) {
                    action($r('app.string.delete_item'), () => this.confirmDelete(pack), false, () => !this.downloads.activeFile)
                  } else {
                    action($r('app.string.download'), () => { this.localFailure = ''; this.downloads.download(pack.File) }, pack.Recommended, () => !this.downloads.activeFile)
                  }
                }.width('100%').constraintSize({ minHeight: this.mobile ? 48 : 44 })
              } else {
                Row({ space: 12 }) {
                  Column({ space: 4 }) {
                    Text(pack.Recommended ? $r('app.string.pack_recommended', pack.Label) : pack.Label)
                      .fontSize(16).fontColor($r('app.color.ink'))
                    caption(this.formatSize(pack.Size))
                  }.layoutWeight(1).alignItems(HorizontalAlign.Start)
                  if (this.downloads.activeFile === pack.File && !this.downloads.deleting) {
                    action($r('app.string.cancel'), () => this.downloads.cancel())
                  } else if (pack.Present) {
                    action($r('app.string.delete_item'), () => this.confirmDelete(pack), false, () => !this.downloads.activeFile)
                  } else {
                    action($r('app.string.download'), () => { this.localFailure = ''; this.downloads.download(pack.File) }, pack.Recommended, () => !this.downloads.activeFile)
                  }
                }.width('100%').constraintSize({ minHeight: this.mobile ? 56 : 52 })
              }
              if (this.downloads.activeFile === pack.File && !this.downloads.deleting) {
                Row({ space: 8 }) {
                  Progress({ value: Math.round(this.downloads.progress * 100), total: 100, type: ProgressType.Linear })
                    .color($r('app.color.accent')).backgroundColor($r('app.color.selected')).layoutWeight(1)
                  Text(String(Math.round(this.downloads.progress * 100)) + '%')
                    .fontSize(14).maxFontScale(1.5).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
                }.width('100%')
              }
            }.width('100%').padding({ left: 16, right: 12, top: 8, bottom: 8 })
              .borderRadius(12).backgroundColor($r('app.color.fill'))
          }, (pack: TinyPack) => pack.File + ':' + String(pack.Present) + ':' + String(pack.Size) + ':' + String(pack.Recommended))
        }.width('100%')
      }
    }.width('100%').alignItems(HorizontalAlign.Start)
  }
}

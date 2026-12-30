import { pasteboard } from '@kit.BasicServicesKit'
import { Store } from './Store'
import { heading, caption, action, signal } from './Controls'

interface StateInfo { mode: string; port: number; url: string }
@Component
export struct AgentSettings {
  store: Store = new Store()
  @State info: StateInfo = { mode: 'off', port: 17373, url: '' }
  @State portInput: string = ''
  @State busy: boolean = true
  @State message: ResourceStr = ''
  @State tone: string = 'error'
  private feedback(message: ResourceStr, tone: string = 'error'): void {
    this.tone = tone
    this.message = message
  }
  private gone: boolean = false
  aboutToAppear(): void { this.refresh() }
  aboutToDisappear(): void { this.gone = true }
  private async refresh(): Promise<void> {
    try {
      const info = await this.store.call<StateInfo>('agentInfo')
      if (this.gone) { return }
      this.info = info
      this.portInput = String(info.port)
    } catch (e) { this.feedback((e as Error).message || $r('app.string.failed')) }
    finally { this.busy = false }
  }
  private async listen(): Promise<void> {
    try { await this.store.call<boolean>('agentListen') }
    catch (e) { if (!this.gone) { this.feedback((e as Error).message || $r('app.string.failed')) } }
    if (!this.gone) { await this.refresh() }
  }
  private async access(mode: string): Promise<void> {
    if (this.busy || mode === this.info.mode) { return }
    this.busy = true
    this.message = ''
    try {
      const result = await this.store.call<StateInfo>('agentSet', { value: mode, index: Number(this.portInput) })
      if (mode !== 'off' && result.mode === 'off') { this.listen() }
      setTimeout(() => { if (!this.gone) { this.refresh() } }, 550)
    } catch (e) { this.feedback((e as Error).message || $r('app.string.failed')); this.busy = false }
  }
  private async copy(): Promise<void> {
    try {
      const value = await this.store.call<string>('agentCopy')
      const data = pasteboard.createData(pasteboard.MIMETYPE_TEXT_PLAIN, value)
      const props = data.getProperty()
      props.shareOption = pasteboard.ShareOption.LOCALDEVICE
      data.setProperty(props)
      await pasteboard.getSystemPasteboard().setData(data)
      this.feedback($r('app.string.copied'), 'good')
    } catch (e) { this.feedback((e as Error).message || $r('app.string.failed')) }
  }
  private rotateKey(): void {
    this.getUIContext().showAlertDialog({ title: $r('app.string.agent_rotate'), message: $r('app.string.agent_rotate_hint'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.agent_rotate'), action: () => {
        this.store.call<StateInfo>('agentRotate').then(() => { this.feedback($r('app.string.saved'), 'good') })
          .catch(() => { this.feedback($r('app.string.failed')) })
      } } })
  }
  @Builder
  permission(label: Resource, mode: string) {
    Button(label, { type: ButtonType.Normal }).constraintSize({ minHeight: 36 }).fontSize(14).maxFontScale(1.4).borderRadius(8).fontColor($r('app.color.ink'))
      .padding({ left: 12, right: 12, top: 6, bottom: 6 })
      .backgroundColor(this.info.mode === mode ? $r('app.color.page') : Color.Transparent).onClick(() => this.access(mode))
  }
  build() {
    Column({ space: 16 }) {
      heading($r('app.string.agent_permission'))
      Row() {
        this.permission($r('app.string.agent_manage'), 'manage')
        this.permission($r('app.string.agent_read'), 'read')
        this.permission($r('app.string.agent_off'), 'off')
      }.padding(4).backgroundColor($r('app.color.fill')).borderRadius(12)
      if (this.info.mode !== 'off') {
        signal($r('app.string.agent_notice'), 'info')
        heading($r('app.string.agent_config'))
        Text(this.info.url).fontSize(14).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp)
        Row({ space: 8 }) {
          action($r('app.string.agent_copy'), () => this.copy(), true)
          action($r('app.string.agent_rotate'), () => this.rotateKey())
        }
      } else {
        Row({ space: 12 }) {
          caption($r('app.string.agent_port'))
          TextInput({ text: this.portInput }).type(InputType.Number).fontSize(14).constraintSize({ minHeight: 40 }).width(120).borderRadius(8)
            .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.portInput = v })
        }
      }
      if (this.message) { signal(this.message, this.tone) }
    }.width('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
  }
}

import { ModelPrivacy } from './Store'

@Builder
export function action(label: ResourceStr, click: () => void, primary: boolean = false, enabled: () => boolean = () => true) {
  Button(label, { type: ButtonType.Normal }).height(36).borderRadius(8).fontSize(14).fontFamily('Geist')
    .padding({ left: 16, right: 16 }).fontWeight(FontWeight.Medium)
    .backgroundColor(primary ? $r('app.color.accent') : $r('app.color.fill'))
    .fontColor(primary ? $r('app.color.page') : $r('app.color.ink')).enabled(enabled()).onClick(click)
}

@Builder
export function heading(label: ResourceStr) {
  Text(label).fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
}

@Builder
export function caption(label: ResourceStr) {
  Text(label).fontFamily('Geist').fontSize(14).fontColor($r('app.color.dim')).lineHeight(22)
}

@Builder
export function icon(name: Resource, label: Resource, click: () => void) {
  Button({ type: ButtonType.Normal }) {
    Image(name).width(18).height(18)
  }.width(36).height(36).padding(0).borderRadius(8).backgroundColor(Color.Transparent)
    .accessibilityText(label).onClick(click)
}

// Keep icon, text and contrast together across model settings and live results.
export function statusColor(tone: string): Resource {
  return tone === 'good' ? $r('app.color.good') : tone === 'error' ? $r('app.color.error') : $r('app.color.info')
}

@Builder
export function signal(label: ResourceStr, tone: string) {
  Row({ space: 4 }) {
    Stack() {
      Image(tone === 'good' ? $r('app.media.ic_checkcircle') : tone === 'error' ? $r('app.media.ic_xcircle') : $r('app.media.ic_infocircle'))
        .width(18).height(18).fillColor(statusColor(tone)).accessibilityLevel('no')
    }.width(24).height(24)
    Text(label).fontFamily('Geist').fontSize(14).fontWeight(FontWeight.Medium).fontColor(statusColor(tone))
      .lineHeight(24).flexShrink(1).wordBreak(WordBreak.BREAK_WORD)
  }.alignItems(VerticalAlign.Top).constraintSize({ maxWidth: '100%' })
}

@Builder
export function destination(target: ModelPrivacy | undefined) {
  if (target) {
    Column({ space: 4 }) {
      if (target.text) { signal(target.text, target.local ? 'good' : 'info') }
      if (target.warning) { signal(target.warning, 'error') }
    }.alignItems(HorizontalAlign.Start).width('100%')
  }
}

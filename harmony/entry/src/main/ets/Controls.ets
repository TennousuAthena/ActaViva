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

import { ModelPrivacy } from './Store'

// ArkUI takes plain builder arguments by value. Pass a reader for labels and
// selection state that can change while the same control remains mounted.

@Builder
export function action(label: ResourceStr | (() => ResourceStr), click: () => void, primary: boolean | (() => boolean) = false, enabled: () => boolean = () => true) {
  Button(typeof label === 'function' ? label() : label, { type: ButtonType.Normal }).height(40).borderRadius(12).fontSize(14).fontFamily('Geist')
    .padding({ left: 16, right: 16 }).fontWeight(FontWeight.Medium)
    .backgroundColor((typeof primary === 'function' ? primary() : primary) ? '#0071E3' : $r('app.color.fill'))
    .fontColor((typeof primary === 'function' ? primary() : primary) ? Color.White : $r('app.color.ink')).enabled(enabled()).onClick(click)
}

@Builder
export function heading(label: ResourceStr) {
  Text(label).fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold).fontColor($r('app.color.ink'))
}

@Builder
export function caption(label: ResourceStr | (() => ResourceStr)) {
  Text(typeof label === 'function' ? label() : label).fontFamily('Geist').fontSize(14).fontColor($r('app.color.dim')).lineHeight(20)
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
        .width(18).height(18).supportSvg2(true).colorFilter(statusColor(tone)).accessibilityLevel('no')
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

interface Fragment { text: string; match: boolean }

// The Go search index counts Unicode code points, including astral characters.
export function fragments(text: string, spans?: number[][]): Fragment[] {
  if (!spans?.length) { return [{ text: text, match: false }] }
  // API 26 can iterate a string as UTF-16 code units even with Array.from.
  // Convert the ordered Go boundaries to slice offsets in a single pass.
  const parts: Fragment[] = []
  let point = 0
  let offset = 0
  const advance = (end: number): number => {
    while (point < end && offset < text.length) {
      offset += text.codePointAt(offset)! > 0xffff ? 2 : 1
      point++
    }
    return offset
  }
  for (const span of spans) {
    const start = offset
    const left = advance(span[0])
    if (left > start) { parts.push({ text: text.slice(start, left), match: false }) }
    parts.push({ text: text.slice(left, advance(span[1])), match: true })
  }
  if (offset < text.length) { parts.push({ text: text.slice(offset), match: false }) }
  return parts
}

@Builder
export function marked(text: string, spans?: number[][]) {
  if (!spans?.length) { Span(text) }
  else {
    ForEach(fragments(text, spans), (part: Fragment) => {
      if (part.match) {
        Span(part.text).fontColor($r('app.color.accent')).fontWeight(FontWeight.Medium)
          .textBackgroundStyle({ color: $r('app.color.tint'), radius: 4 })
      } else { Span(part.text) }
    })
  }
}

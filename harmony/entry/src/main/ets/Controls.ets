import { LengthMetrics, SegmentButtonV2Items, TabSegmentButtonV2 } from '@kit.ArkUI'
import { ModelPrivacy } from './Store'

// On an upright unfolded display the safe area can be a few pixels wider
// than tall. Compare the usable width inside the two page margins.
export function splitMobilePage(area: Area): boolean {
  const width = Number(area.width)
  return width >= 840 || (width >= 680 && width - 48 > Number(area.height))
}

// ArkUI takes plain builder arguments by value. Pass a reader for labels and
// selection state that can change while the same control remains mounted.

@Builder
export function action(label: ResourceStr | (() => ResourceStr), click: () => void, primary: boolean | (() => boolean) = false, enabled: () => boolean = () => true) {
  Button(typeof label === 'function' ? label() : label, { type: ButtonType.Normal }).constraintSize({ minHeight: 40 }).borderRadius(12).fontSize(14).maxFontScale(1.5).fontFamily('Geist')
    .padding({ left: 16, right: 16, top: 8, bottom: 8 }).fontWeight(FontWeight.Medium)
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
      .constraintSize({ maxWidth: 'calc(100% - 28vp)' }).flexShrink(1).wordBreak(WordBreak.BREAK_WORD)
      .lineSpacing(LengthMetrics.vp(4))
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

@Builder
export function segments(items: SegmentButtonV2Items, selected: () => number, change: (i: number) => void) {
  TabSegmentButtonV2({ items: items, selectedIndex: selected(), $selectedIndex: change, itemMinHeight: LengthMetrics.vp(44), itemMaxFontScale: 1.35 })
    .width('100%')
}

@Builder
export function touchIcon(name: Resource, label: Resource, click: () => void) {
  Button({ type: ButtonType.Circle }) { Image(name).width(22).height(22) }
    .width(44).height(44).padding(0).backgroundColor(Color.Transparent).accessibilityText(label).onClick(click)
}

@Builder
export function pageTitle(label: Resource) {
  Text(label).fontSize(28).minFontSize(16).maxFontSize(28).maxFontScale(1.5).maxLines(1)
    .fontWeight(FontWeight.Bold).fontColor($r('app.color.ink')).layoutWeight(1).constraintSize({ minHeight: 44 })
}

@Builder
export function mobileLink(image: Resource, label: Resource, run: () => void) {
  Button({ type: ButtonType.Normal }) {
    Row({ space: 16 }) {
      Image(image).width(22).height(22).supportSvg2(true).colorFilter($r('app.color.accent'))
      Text(label).fontSize(16).maxFontScale(2).fontColor($r('app.color.ink')).layoutWeight(1)
      Image($r('app.media.ic_chevronright')).width(18).height(18).supportSvg2(true).colorFilter($r('app.color.dim'))
    }.width('100%').constraintSize({ minHeight: 52 }).padding({ top: 8, bottom: 8 })
  }.width('100%').padding(0).backgroundColor(Color.Transparent).onClick(run)
}

export class PageBack {
  handle: () => boolean = () => false
}

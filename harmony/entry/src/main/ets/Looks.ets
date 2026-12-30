import { image } from '@kit.ImageKit'
import { util } from '@kit.ArkTS'
import { LengthMetrics } from '@kit.ArkUI'
import { Item, Kind, Tag, Portrait } from './Store'
import { language } from './Theme'
import { portrait } from './portrait'

export interface Look { id: string; label: Resource; icon: Resource }
export interface Hue { id: string; label: Resource; ink: Resource; fill: Resource }
export const icons: Look[] = [
  { id: 'users', label: $r('app.string.look_users'), icon: $r('app.media.ic_users') },
  { id: 'teacher', label: $r('app.string.look_teacher'), icon: $r('app.media.ic_teacher') },
  { id: 'note', label: $r('app.string.look_note'), icon: $r('app.media.ic_note') },
  { id: 'call', label: $r('app.string.look_call'), icon: $r('app.media.ic_call') },
  { id: 'mic', label: $r('app.string.look_mic'), icon: $r('app.media.ic_microphone2') },
  { id: 'film', label: $r('app.string.look_film'), icon: $r('app.media.ic_film') },
  { id: 'podcast', label: $r('app.string.look_podcast'), icon: $r('app.media.ic_podcast') },
  { id: 'headphones', label: $r('app.string.look_headphones'), icon: $r('app.media.ic_headphones') },
  { id: 'chat', label: $r('app.string.look_chat'), icon: $r('app.media.ic_chatround') },
  { id: 'book', label: $r('app.string.look_book'), icon: $r('app.media.ic_bookopen') },
  { id: 'pen', label: $r('app.string.look_pen'), icon: $r('app.media.ic_pen') },
  { id: 'briefcase', label: $r('app.string.look_briefcase'), icon: $r('app.media.ic_briefcase') },
  { id: 'bulb', label: $r('app.string.look_bulb'), icon: $r('app.media.ic_bulb2') },
  { id: 'code', label: $r('app.string.look_code'), icon: $r('app.media.ic_code') },
  { id: 'chart', label: $r('app.string.look_chart'), icon: $r('app.media.ic_chart') },
  { id: 'flag', label: $r('app.string.look_flag'), icon: $r('app.media.ic_flag') },
  { id: 'star', label: $r('app.string.look_star'), icon: $r('app.media.ic_star') },
  { id: 'heart', label: $r('app.string.look_heart'), icon: $r('app.media.ic_heart') },
  { id: 'globe', label: $r('app.string.look_globe'), icon: $r('app.media.ic_globe') },
  { id: 'folder', label: $r('app.string.look_folder'), icon: $r('app.media.ic_folder') }
]
export const hues: Hue[] = [
  { id: 'blue', label: $r('app.string.look_blue'), ink: $r('app.color.blue_fg'), fill: $r('app.color.blue_bg') },
  { id: 'green', label: $r('app.string.look_green'), ink: $r('app.color.green_fg'), fill: $r('app.color.green_bg') },
  { id: 'yellow', label: $r('app.string.look_yellow'), ink: $r('app.color.yellow_fg'), fill: $r('app.color.yellow_bg') },
  { id: 'orange', label: $r('app.string.look_orange'), ink: $r('app.color.orange_fg'), fill: $r('app.color.orange_bg') },
  { id: 'purple', label: $r('app.string.look_purple'), ink: $r('app.color.purple_fg'), fill: $r('app.color.purple_bg') },
  { id: 'pink', label: $r('app.string.look_pink'), ink: $r('app.color.pink_fg'), fill: $r('app.color.pink_bg') },
  { id: 'teal', label: $r('app.string.look_teal'), ink: $r('app.color.teal_fg'), fill: $r('app.color.teal_bg') },
  { id: 'red', label: $r('app.string.look_red'), ink: $r('app.color.red_fg'), fill: $r('app.color.red_bg') },
  { id: 'gray', label: $r('app.string.look_gray'), ink: $r('app.color.dim'), fill: $r('app.color.fill') }
]
export function symbol(id: string): Resource { return icons.find(l => l.id === id)?.icon || $r('app.media.ic_folder') }
export function hue(id: string): Hue { return hues.find(h => h.id === id) || hues[hues.length - 1] }

// Rasterize the shared SVG once per identity. Limit the cache so large
// libraries do not retain a bitmap for every person ever seen.
const faces = new Map<string, Promise<image.PixelMap>>()
async function render(svg: string): Promise<image.PixelMap> {
  const bytes = new util.TextEncoder().encodeInto(svg)
  const source = image.createImageSource(bytes.buffer as ArrayBuffer)
  try { return await source.createPixelMap({ desiredSize: { width: 160, height: 160 } }) }
  finally { await source.release() }
}

@Component
export struct Avatar {
  @Consume @Watch('draw') people: Portrait[]
  @Prop @Watch('draw') name: string
  @Prop diameter: number = 20
  @State color: string = '#E3E5E8'
  @State letter: string = ''
  @State picture?: image.PixelMap | string = undefined
  private current: string = ''
  aboutToAppear(): void { this.draw() }
  aboutToDisappear(): void { this.current = '' }
  private draw(): void {
    const p = this.people.find(v => v.name === this.name)
    const key = JSON.stringify([this.name, p?.me, p?.avatar])
    if (this.current === key) { return }
    this.current = key
    const a = portrait(this.name, !!p?.me, p?.avatar || '')
    this.color = a.color
    this.letter = a.letter
    this.picture = undefined
    if (a.photo) {
      this.picture = 'file://' + this.getUIContext().getHostContext()!.filesDir + '/ActaViva/avatars/' + a.photo
    } else if (a.svg) {
      if (faces.size >= 160) { faces.clear() }
      if (!faces.has(key)) { faces.set(key, render(a.svg)) }
      faces.get(key)!.then((pic: image.PixelMap) => { if (this.current === key) { this.picture = pic } })
        .catch(() => { faces.delete(key); if (this.current === key) { this.letter = this.name.slice(0, 1) } })
    }
  }
  build() {
    Stack() {
      if (this.picture) { Image(this.picture).width(this.diameter).height(this.diameter).objectFit(ImageFit.Cover).draggable(false) }
      else if (this.letter) { Text(this.letter).fontSize(this.diameter * 0.42).fontWeight(FontWeight.Medium).fontColor('#364050') }
    }.width(this.diameter).height(this.diameter).borderRadius(this.diameter / 2).clip(true).backgroundColor(this.color)
  }
}

@Component
export struct Faces {
  @Prop names: string[]
  build() {
    Row({ space: -4 }) {
      ForEach(this.names.slice(0, 4), (name: string) => { Avatar({ name: name }) })
    }
  }
}

@Component
export struct KindMark {
  @Prop icon: string
  @Prop color: string
  @Prop label: string = ''
  build() {
    Row({ space: 4 }) {
      Image(this.icon === 'tag' ? $r('app.media.ic_tag') : symbol(this.icon)).width(15).height(15).supportSvg2(true).colorFilter(hue(this.color).ink)
      if (this.label) { Text(this.label).fontSize(14).maxFontScale(1.4).fontColor(hue(this.color).ink).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).constraintSize({ maxWidth: 160 }) }
    }.constraintSize({ minHeight: this.label ? 24 : 28 }).padding({ left: 7, right: 7, top: 3, bottom: 3 }).borderRadius(8).backgroundColor(hue(this.color).fill)
  }
}

@Component
export struct Facets {
  @Prop item: Item
  @Prop kinds: Kind[]
  @Prop tags: Tag[]
  @Prop folder: string = ''
  @Prop detail: boolean = false
  moveMenu: () => void = () => {}
  profile: (name: string) => void = () => {}
  edit: () => void = () => {}
  private kind(): Kind | undefined { return this.kinds.find(k => k.id === this.item.kind) }
  build() {
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(10), cross: LengthMetrics.vp(6) } }) {
      if (this.kind()) {
        KindMark({ icon: this.kind()!.icon || '', color: this.kind()!.color || '', label: this.kind()!.name }).onClick(this.edit)
      } else if (this.detail) { Text($r('app.string.kind')).fontColor($r('app.color.dim')).fontSize(14).onClick(this.edit) }
      ForEach(this.item.tags, (name: string) => {
        KindMark({ icon: 'tag', color: this.tags.find(t => t.name === name)?.color || '', label: name }).onClick(this.edit)
      })
      if (this.detail) {
        Row({ space: 4 }) {
          Image($r('app.media.ic_add')).width(15).height(15).supportSvg2(true).colorFilter($r('app.color.dim'))
          Text($r('app.string.tags')).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.dim'))
        }.constraintSize({ minHeight: 24 }).onClick(this.edit)
      }
      if (this.detail && !this.item.folder) {
        Row({ space: 4 }) {
          Image($r('app.media.ic_add')).width(15).height(15).supportSvg2(true).colorFilter($r('app.color.dim'))
          Text($r('app.string.folders')).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.dim'))
        }.constraintSize({ minHeight: 24 }).onClick(this.moveMenu)
      }
      if (this.item.folder && this.folder !== this.item.folder) {
        Row({ space: 4 }) {
          Image($r('app.media.ic_folder')).width(15).height(15).supportSvg2(true).colorFilter($r('app.color.dim'))
          Text(this.item.folder).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.dim')).maxLines(1).constraintSize({ maxWidth: 160 })
        }.onClick(this.moveMenu)
      }
      if (this.detail) {
        ForEach(this.item.people, (name: string) => {
          Row({ space: 6 }) {
            Avatar({ name: name })
            Text(name).fontSize(14).maxFontScale(1.5).fontColor($r('app.color.ink')).maxLines(1).constraintSize({ maxWidth: 140 })
          }.constraintSize({ minHeight: 24 }).onClick(() => this.profile(name))
        })
      }
      if (!this.detail) {
        Text(this.item.minutes).fontSize(14).fontColor($r('app.color.dim'))
        if (this.item.silent_sample) { Text($r('app.string.silent_sample')).fontSize(14).fontColor($r('app.color.dim')) }
        if (this.item.people.length) {
          Row({ space: 8 }) {
            Faces({ names: this.item.people })
            Text(this.item.people.join(language() === 'en' ? ', ' : '、')).fontSize(14).fontColor($r('app.color.dim')).maxLines(1)
              .textOverflow({ overflow: TextOverflow.Ellipsis }).constraintSize({ maxWidth: 176 })
          }
        }
      }
    }.width('100%')
  }
}

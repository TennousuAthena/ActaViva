import { LengthMetrics } from '@kit.ArkUI'
import { Avatar } from './Looks'
import { Item, Store, clock, displayDate } from './Store'
import { action, caption, heading, pageTitle, touchIcon, PageBack } from './Controls'

interface Person { last: string; me: boolean; name: string; recordings: number; seconds: number }
interface Participation { id: string; title: string; recorded_at: string; seconds: number }
interface Profile extends Person { recs: Participation[] }
interface Suggestion { a: string; b: string }
interface People { suggestions: Suggestion[]; people: Person[] }
interface VoiceData { minutes: Record<string, string>; people: Person[]; names: string[] }

@Component
export struct Voices {
  mobile: boolean = false
  store: Store = new Store()
  @Prop records: Item[] = []
  @State data: VoiceData = { names: [], people: [], minutes: {} }
  @State person?: Profile = undefined
  open: (id: string) => void = () => {}
  reload: () => Promise<void> = async () => {}
  @State narrow: boolean = false
  @State suggestions: Suggestion[] = []
  @State removed: string = ''
  @State adding: boolean = false
  @State busy: boolean = false
  @State chosen: string = ''
  @State name: string = ''
  @State error: ResourceStr = ''
  initial: string = ''
  pageBack: PageBack = new PageBack()
  private leave(): boolean {
    if (!this.person && !this.adding) { return false }
    if (!this.busy) {
      this.person = undefined
      this.adding = false
      this.name = this.chosen = ''
      this.error = ''
    }
    return true
  }
  aboutToDisappear(): void { this.pageBack.handle = () => false }
  async aboutToAppear(): Promise<void> {
    if (this.mobile) { this.pageBack.handle = () => this.leave() }
    await this.refresh('voiceList', '')
    if (this.initial) { this.details(this.initial) }
  }
  private async refresh(method: string, name: string): Promise<void> {
    this.busy = true
    this.error = ''
    try {
      this.data = await this.store.call<VoiceData>(method, { value: name, id: this.chosen, enabled: method === 'voiceAdd' })
      if (this.mobile) {
        this.removed = method === 'voiceDelete' ? name : ''
        await this.loadPeople()
      }
      this.adding = false
      this.name = this.chosen = ''
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private async loadPeople(): Promise<void> {
    const list = await this.store.call<People>('people')
    this.suggestions = list.suggestions.filter(s => !this.data.names.includes(s.a) && list.people.some(p => p.name === s.a && !p.me))
  }
  private async ignore(pair: Suggestion): Promise<void> {
    try { await this.store.call<boolean>('ignorePair', { was: pair.a, value: pair.b }); await this.loadPeople() }
    catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
  }
  private async details(name: string): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.error = ''
    try {
      this.person = await this.store.call<Profile>('person', { value: name })
      this.adding = false
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private async merge(from: string, into: string): Promise<void> {
    this.busy = true
    this.error = ''
    try {
      if (this.mobile) {
        await this.store.call<Object>('mergePeople', { was: from, value: into, enabled: true })
        this.data = await this.store.call<VoiceData>('voiceList')
        await this.loadPeople()
      } else { this.data = await this.store.call<VoiceData>('mergePerson', { was: from, value: into }) }
      this.person = undefined
      await this.reload()
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false }
  }
  private confirmMerge(from: string, into: string): void {
    this.getUIContext().showAlertDialog({ title: $r('app.string.merge_title', from, into),
      message: $r('app.string.merge_warning', into),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: $r('app.string.merge'), action: () => this.merge(from, into) } })
  }
  private mergeTargets(): Person[] {
    return this.data.people.filter(p => p.name !== this.person?.name)
  }
  private unregistered(): Person[] { return this.data.people.filter(p => !this.data.names.includes(p.name)) }
  @Builder
  info(person: Person, detail: boolean) {
    Column({ space: 6 }) {
      Text(person.name).fontSize(detail ? 18 : 16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
        .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
      Flex({ wrap: FlexWrap.Wrap, space: { main: LengthMetrics.vp(8), cross: LengthMetrics.vp(4) } }) {
        if (person.recordings) { caption(person.recordings === 1 ? $r('app.string.voice_rec_one') : $r('app.string.voice_recs', String(person.recordings))) }
        else { caption($r('app.string.empty')) }
        if ((person.seconds >= 30 || (detail && person.seconds > 0)) && this.data.minutes[person.name]) {
          caption($r('app.string.voice_time', this.data.minutes[person.name]))
        }
        if (detail && person.last) { caption($r('app.string.voice_recent', displayDate(person.last, false, true))) }
      }.width('100%')
    }.alignItems(HorizontalAlign.Start).layoutWeight(1)
  }
  @Builder
  detail() {
    Row({ space: 4 }) {
      Image($r('app.media.ic_arrowleft')).width(16).height(16).supportSvg2(true).colorFilter($r('app.color.dim'))
      caption($r('app.string.voices'))
    }.constraintSize({ minHeight: this.mobile ? 44 : 32 }).onClick(() => this.leave())
    Flex({ wrap: FlexWrap.Wrap, alignItems: ItemAlign.Center, space: { main: LengthMetrics.vp(16), cross: LengthMetrics.vp(12) } }) {
      Row({ space: 16 }) {
        Avatar({ name: this.person!.name, diameter: 80 })
        this.info(this.person!, true)
      }.constraintSize({ minWidth: 200 }).flexGrow(1)
      if (!this.person!.me && !this.data.names.includes(this.person!.name) && this.data.people.length > 1) {
        Select(this.mergeTargets().map((p: Person): SelectOption => ({ value: p.name })))
          .value($r('app.string.merge_to')).constraintSize({ minHeight: 40 }).borderRadius(12).fontColor($r('app.color.ink'))
          .backgroundColor($r('app.color.fill')).onSelect(i => this.confirmMerge(this.person!.name, this.mergeTargets()[i].name))
      }
    }.width('100%')
    if (!this.data.names.includes(this.person!.name)) {
      action($r('app.string.voice_sample'), () => { this.name = this.person!.name; this.person = undefined; this.adding = true }, true)
    }
    if (this.error) { caption(() => this.error) }
    List({ space: 16 }) {
      ForEach(this.person!.recs, (r: Participation) => {
        ListItem() {
          Row({ space: 12 }) {
            Column({ space: 4 }) {
              Text(r.title).fontSize(16).fontColor($r('app.color.ink')).maxLines(2).textOverflow({ overflow: TextOverflow.Ellipsis })
              caption(displayDate(r.recorded_at))
            }.layoutWeight(1).alignItems(HorizontalAlign.Start)
            Text(clock(r.seconds)).fontSize(14).fontFeature('"tnum" 1').fontColor($r('app.color.dim'))
          }.width('100%').onClick(() => this.open(r.id))
        }
      })
    }.width('100%').layoutWeight(1)
  }
  private confirm(name: string, remove: boolean): void {
    this.getUIContext().showAlertDialog({ title: name,
      message: remove ? $r('app.string.remove') : this.data.names.includes(name) ? $r('app.string.voice_confirm') : $r('app.string.voice_hint'),
      primaryButton: { value: $r('app.string.cancel'), action: () => {} },
      secondaryButton: { value: remove ? $r('app.string.remove') : $r('app.string.add'),
        action: () => this.refresh(remove ? 'voiceDelete' : 'voiceAdd', name) } })
  }
  @Builder
  sources() {
    Menu() {
      ForEach(this.records.filter(r => r.pcm), (item: Item) => {
        MenuItem({ content: item.title + ' · ' + clock(item.duration) }).selected(item.id === this.chosen)
          .onClick(() => { this.chosen = item.id })
      })
    }
  }
  @Builder
  people() {
    Row() {
      if (this.mobile) {
        pageTitle($r('app.string.voices'))
        if (!this.adding) { touchIcon($r('app.media.ic_add'), $r('app.string.voice_sample'), () => { this.adding = true }) }
      } else {
        heading($r('app.string.voices'))
        Blank()
      }
      if (!this.mobile && !this.adding) { action($r('app.string.voice_sample'), () => { this.adding = true }, true) }
    }.width('100%')
    if (this.error) { caption(() => this.error) }
    if (this.adding) {
      caption($r('app.string.voice_hint'))
      TextInput({ text: this.name, placeholder: $r('app.string.owner') }).constraintSize({ minHeight: 40 }).fontSize(14).borderRadius(8)
        .backgroundColor($r('app.color.fill')).fontColor($r('app.color.ink')).onChange(v => { this.name = v })
      if (this.records.some(r => r.pcm)) {
        Row({ space: 12 }) {
          Text(this.records.find(r => r.id === this.chosen)?.title || $r('app.string.choose_record')).layoutWeight(1)
            .fontSize(14).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink'))
          Image($r('app.media.ic_chevrondown')).width(16).height(16)
        }.width('100%').constraintSize({ minHeight: 40 }).padding({ left: 12, right: 12, top: 8, bottom: 8 }).backgroundColor($r('app.color.fill')).borderRadius(8).bindMenu(this.sources)
      } else { caption($r('app.string.voice_need_audio')) }
      Row({ space: 8 }) {
        action($r('app.string.cancel'), () => this.leave())
        action($r('app.string.add'), () => this.confirm(this.name.trim(), false), true, () => !!this.name.trim() && !!this.chosen)
      }
    }
    List({ space: 16 }) {
      if (this.mobile && this.removed) {
        ListItem() { action($r('app.string.undo'), () => this.refresh('undoVoiceDelete', this.removed)) }
      }
      if (this.mobile && this.suggestions.length) {
        ListItem() { heading($r('app.string.voice_pairs')) }
        ForEach(this.suggestions, (pair: Suggestion) => {
          ListItem() {
            Column({ space: 8 }) {
              Row({ space: 12 }) {
                Avatar({ name: pair.a })
                Text(pair.a).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
                Avatar({ name: pair.b })
                Text(pair.b).fontSize(16).fontColor($r('app.color.ink')).layoutWeight(1)
              }.width('100%')
              Row({ space: 8 }) {
                action($r('app.string.merge'), () => this.confirmMerge(pair.a, pair.b))
                action($r('app.string.ignore_pair'), () => this.ignore(pair))
              }
            }.width('100%').alignItems(HorizontalAlign.Start)
          }
        })
      }
      if (!this.data.names.length && !this.data.people.length && !this.adding) { ListItem() { caption($r('app.string.voice_empty')) } }
      if (this.data.names.length) { ListItem() { heading($r('app.string.voice_saved')) } }
      ForEach(this.data.names, (name: string) => {
        ListItem() {
          Row({ space: 12 }) {
            Avatar({ name: name, diameter: 48 })
            Text(name).layoutWeight(1).fontSize(16).fontColor($r('app.color.ink'))
              .onClick(() => { if (this.data.people.some(p => p.name === name)) { this.details(name) } })
            action($r('app.string.remove'), () => this.confirm(name, true))
          }.width('100%')
        }
      })
      if (this.unregistered().length) {
        ListItem() {
          Row({ space: 8 }) {
            heading($r('app.string.participants'))
            caption(String(this.unregistered().length))
          }
        }
        ListItem() {
          Flex({ wrap: FlexWrap.Wrap, space: { cross: LengthMetrics.vp(24) } }) {
            ForEach(this.unregistered(), (person: Person) => {
              Row({ space: 12 }) {
                Avatar({ name: person.name, diameter: 48 })
                this.info(person, false)
              }.width(this.mobile && this.narrow ? '100%' : this.narrow ? '50%' : '33.33%').padding({ right: 12, top: 4, bottom: 4 })
                .onClick(() => this.details(person.name))
            })
          }.width('100%')
        }
      }
    }.layoutWeight(1).width('100%')
  }
  build() {
    Column({ space: 20 }) {
      if (this.person) { this.detail() } else { this.people() }
    }.width('100%').height('100%').alignItems(HorizontalAlign.Start).enabled(!this.busy)
      .onAreaChange((_old: Area, area: Area) => { this.narrow = Number(area.width) < 720 })
  }
}

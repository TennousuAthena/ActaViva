import { common } from '@kit.AbilityKit'
import { Store, Shelf, Folder, Item, Todo, Models, clock } from '../Store'
import { RecordingSession, RecordingControls, LiveCard, RecordButton } from '../Recorder'
import { Conversation, Questions } from '../Questions'
import { Voices } from '../Voices'
import { Kind, Tag } from '../Store'
import { Meeting } from '../Meeting'
import { Recording } from '../Recording'
import { Settings } from '../Settings'
import { Updates } from '../Updates'
import { signal, action, heading, caption, icon } from '../Controls'
import { importDocument } from '../Documents'

@Entry
@Component
struct Index {
  private store: Store = new Store()
  @State updates: Updates = new Updates(this.store)
  @State conversation: Conversation = new Conversation()
  @State session: RecordingSession = new RecordingSession(this.store)
  @State kind: string = ''
  @State tag: string = ''
  @State renaming: boolean = false
  @State modelSettings: boolean = false
  @State todoStatus: string = 'open'
  @State previousPage: string = 'library'
  @State seek: number = -1
  private searchTimer: number = -1
  private reading: number = 0
  @State shelf: Shelf = { records: [], folders: [], todos: [], pending: [], config: { asr: { url: '', model: '' }, llm: { url: '', model: '' } } }
  @State page: string = 'library'
  @State folder: string = ''
  @State query: string = ''
  @State selected: string = ''
  @State busy: boolean = false
  @State locked: boolean = false
  @State error: ResourceStr = ''
  @State creating: boolean = false
  @State name: string = ''
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  aboutToAppear(): void {
    this.store.home = this.ctx().filesDir + '/ActaViva'
    this.session.restore()
    this.session.notify = (text: ResourceStr) => { this.getUIContext().getPromptAction().showToast({ message: text }) }
    this.updates.notify = this.session.notify
    this.updates.start(() => {
      if (this.session.active || this.session.busy || this.session.saving || this.page !== 'library') { return }
      this.getUIContext().showAlertDialog({ message: $r('app.string.update_question'),
        primaryButton: { value: $r('app.string.updates_off'), action: () => this.updates.save(false) },
        secondaryButton: { value: $r('app.string.updates_on'), action: () => this.updates.save(true) },
        cancel: () => this.updates.save(false) })
    })
    this.session.done = (id: string) => {
      if (this.page === 'live') { this.go('library', this.folder) }
      if (id) { this.session.notify($r('app.string.record_saved')) }
      this.load()
    }
    this.getUIContext().getFont().registerFont({ familyName: 'Geist', familySrc: $rawfile('Geist.ttf') })
    this.load()
  }
  aboutToDisappear(): void { clearTimeout(this.searchTimer); this.updates.close(); this.session.close() }
  private async load(): Promise<void> {
    const request = ++this.reading
    try {
      const data = await this.store.call<Shelf>('open', { value: this.query })
      if (request === this.reading) { this.shelf = data }
    } catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
  }
  private go(page: string, folder: string = ''): void {
    this.error = ''
    this.creating = false
    this.renaming = false
    this.kind = this.tag = ''
    clearTimeout(this.searchTimer)
    this.query = ''
    if (page === 'library') { this.folder = folder }
    this.modelSettings = false
    this.page = page
    if (page === 'library' || page === 'ask' || page === 'todos' || page === 'settings' || page === 'voices') { this.load() }
  }
  private models(): void { this.go('settings'); this.modelSettings = true }
  private savedModels(next: Models): void {
    const old = this.shelf.config.ask || this.shelf.config.llm
    const current = next.ask || next.llm
    if (old.url !== current.url || old.model !== current.model || old.destinations !== current.destinations) {
      this.conversation = new Conversation()
    }
    this.reading++
    this.shelf.config = next
  }
  private showRecording(): void {
    this.go(this.session.live ? 'live' : 'library', this.folder)
  }
  private startRecording(): void {
    if (this.busy || this.locked || this.session.busy || this.session.active) { return }
    this.session.start(this.ctx(), this.folder).then(() => {
      if (this.session.active) { this.showRecording() }
      else if (this.session.message) { this.session.notify(this.session.message) }
    })
  }
  private open(id: string, time: number = -1): void {
    this.previousPage = this.page
    this.seek = time
    this.selected = id
    this.go('detail')
  }
  private async perform(fn: () => Promise<void>): Promise<void> {
    if (this.busy) { return }
    this.busy = true
    this.error = ''
    try { await fn() }
    catch (e) { this.error = (e as Error).message || $r('app.string.failed') }
    finally { this.busy = false; await this.load() }
  }
  private addFolder(): void {
    if (!this.name.trim()) { this.creating = false; return }
    this.perform(async () => {
      const path = await this.store.call<string>('newFolder', { folder: this.folder.includes('/') ? '' : this.folder, value: this.name })
      this.go('library', path)
    })
  }
  private choose(): void {
    this.perform(async () => {
      const id = await importDocument(this.ctx(), this.store, this.folder)
      if (id) { this.open(id) }
    })
  }
  private section(): string { return this.page === 'detail' ? this.previousPage : this.page }
  private list(): Item[] {
    return this.shelf.records.filter(item => (!this.folder || item.folder === this.folder || item.folder.startsWith(this.folder + '/')) &&
      (!this.kind || item.kind === this.kind) && (!this.tag || item.tags.includes(this.tag)))
  }
  @Builder
  navItem(symbol: Resource, title: ResourceStr, selected: () => boolean, click: () => void, indent: boolean = false,
    count: () => number = () => -1, badge: () => boolean = () => false) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Image(symbol).width(18).height(18).margin({ left: 3, right: 3 })
        Text(title).fontFamily('Geist').fontSize(14).fontWeight(selected() ? FontWeight.Medium : FontWeight.Normal)
          .fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).layoutWeight(1)
        if (badge()) {
          Circle().width(8).height(8).fill($r('app.color.error')).accessibilityText($r('app.string.update_available'))
        }
        if (count() > 0) { Text(String(count())).fontSize(14).fontColor($r('app.color.dim')) }
      }.width('100%').padding({ left: indent ? 32 : 12, right: 12 })
    }.width('100%').height(40).padding(0).borderRadius(12).onClick(click)
      .backgroundColor(selected() ? $r('app.color.selected') : Color.Transparent)
  }
  @Builder
  sidebar() {
    Column({ space: 4 }) {
      Row({ space: 8 }) {
        Image($r('app.media.app_icon')).width(28).height(28).borderRadius(8)
        heading('ActaViva')
      }.width('100%').padding({ left: 8, bottom: 20 })
      Row() {
        RecordButton({ session: this.session, start: () => this.startRecording(), show: () => this.showRecording() })
      }.width('100%').margin({ bottom: 16 })
      this.navItem($r('app.media.ic_playlist'), $r('app.string.library'),
        () => this.section() === 'library' && !this.folder,
        () => this.go('library'))
      this.navItem($r('app.media.ic_chatrounddots'), $r('app.string.ask'), () => this.section() === 'ask', () => this.go('ask'))
      this.navItem($r('app.media.ic_checklist'), $r('app.string.todos'), () => this.section() === 'todos', () => this.go('todos'), false,
        () => this.shelf.todos.filter(t => t.status === 'open').length)
      this.navItem($r('app.media.ic_soundwave'), $r('app.string.voices'), () => this.page === 'voices', () => this.go('voices'))
      this.navItem($r('app.media.ic_settings2'), $r('app.string.settings'), () => this.page === 'settings', () => this.go('settings'),
        false, () => -1, () => this.updates.enabled && this.updates.result?.state === 'available')
      Row() {
        caption($r('app.string.folders'))
        Blank()
        icon($r('app.media.ic_add'), $r('app.string.new_folder'), () => { this.name = ''; this.creating = !this.creating })
      }.width('100%').padding({ left: 12 }).margin({ top: 20 })
      if (this.creating) {
        Row({ space: 4 }) {
          TextInput({ text: this.name, placeholder: this.folder && !this.folder.includes('/') ? this.folder + '/' : $r('app.string.folder_name') })
            .fontSize(14).layoutWeight(1).height(36).borderRadius(8).backgroundColor($r('app.color.page')).fontColor($r('app.color.ink'))
            .onChange(v => { this.name = v }).onSubmit(() => this.addFolder()).defaultFocus(true)
          icon($r('app.media.ic_checkcircle'), $r('app.string.save'), () => this.addFolder())
        }.width('100%')
      }
      List({ space: 4 }) {
        ForEach(this.shelf.folders, (folder: Folder) => {
          ListItem() {
            this.navItem($r('app.media.ic_folder'), folder.name, () => this.folder === folder.path && this.section() === 'library',
              () => this.go('library', folder.path), !!folder.parent, () => folder.count)
          }
        }, (folder: Folder) => folder.path + ':' + folder.count)
      }.layoutWeight(1).width('100%')
      if (!this.shelf.config.llm.url) {
        Row() { signal($r('app.string.no_model'), 'info') }
          .width('100%').padding({ left: 12, bottom: 8 }).onClick(() => this.models())
      }
      this.navItem($r('app.media.ic_user'), this.shelf.config.owner || $r('app.string.myself'), () => false, () => this.go('settings'))
    }.width(240).height('100%').padding({ top: 28, left: 16, right: 16, bottom: 16 }).backgroundColor($r('app.color.fill'))
      .enabled(!this.locked && !this.busy && !this.session.busy)
  }
  @Builder
  filters() {
    Menu() {
      MenuItem({ content: $r('app.string.all') }).selected(!this.kind && !this.tag).onClick(() => { this.kind = this.tag = '' })
      ForEach(this.shelf.kinds || [], (k: Kind) => {
        MenuItem({ content: k.name }).selected(this.kind === k.id).onClick(() => { this.kind = k.id; this.tag = '' })
      })
      ForEach(this.shelf.tags || [], (t: Tag) => {
        MenuItem({ content: '#' + t.name }).selected(this.tag === t.name).onClick(() => { this.tag = t.name; this.kind = '' })
      })
    }
  }
  @Builder
  folderMenu() {
    Menu() {
      MenuItem({ content: $r('app.string.rename') }).onClick(() => { this.name = this.folder.split('/').pop() || ''; this.renaming = true; this.creating = false })
      MenuItem({ content: $r('app.string.remove') }).onClick(() => {
        this.getUIContext().showAlertDialog({ title: this.folder, message: $r('app.string.folder_remove'),
          primaryButton: { value: $r('app.string.cancel'), action: () => {} },
          secondaryButton: { value: $r('app.string.remove'), action: () => this.perform(async () => {
            await this.store.call<Object>('deleteFolder', { folder: this.folder }); this.go('library')
          }) } })
      })
    }
  }
  @Builder
  library() {
    Row({ space: 24 }) {
      Text(this.folder || $r('app.string.library')).fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold)
        .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink')).layoutWeight(1)
      if (this.folder) {
        Button('•••', { type: ButtonType.Normal }).height(36).borderRadius(8).fontSize(14).fontColor($r('app.color.ink'))
          .backgroundColor(Color.Transparent).bindMenu(this.folderMenu)
      }
      Button({ type: ButtonType.Normal }) {
        Row({ space: 8 }) {
          Image($r('app.media.ic_add')).width(18).height(18)
          Text($r('app.string.import_file')).fontSize(14).fontColor($r('app.color.ink'))
        }
      }.height(40).padding({ left: 16, right: 16 }).borderRadius(12).backgroundColor($r('app.color.fill')).onClick(() => this.choose())
    }.width('100%')
    if (this.renaming) {
      Row({ space: 8 }) {
        TextInput({ text: this.name }).layoutWeight(1).height(36).fontSize(14).borderRadius(8).onChange(v => { this.name = v })
        action($r('app.string.cancel'), () => { this.renaming = false })
        action($r('app.string.save'), () => this.perform(async () => {
          const path = await this.store.call<string>('renameFolder', { folder: this.folder, value: this.name }); this.go('library', path)
        }), true, () => !!this.name.trim())
      }.width('100%')
    }
    if (this.session.active && !this.busy && !this.locked) { LiveCard({ session: this.session, show: () => this.showRecording() }) }
    if (this.session.message) { signal(this.session.message, 'error') }
    if (this.query || this.kind || this.tag || this.list().length > 0) {
      Row({ space: 12 }) {
      Button(this.tag ? '#' + this.tag : this.shelf.kinds?.find(k => k.id === this.kind)?.name || $r('app.string.all'), { type: ButtonType.Normal })
        .height(36).fontSize(14).borderRadius(8).fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).bindMenu(this.filters)
      Search({ value: this.query, placeholder: $r('app.string.search') }).layoutWeight(1)
        .height(40).fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).borderRadius(12)
        .onChange(s => {
          this.query = s
          clearTimeout(this.searchTimer)
          this.searchTimer = setTimeout(() => this.load(), 200)
        })
      }.width('100%')
    }
    if (!this.session.active && !this.session.busy && this.shelf.pending.length > 0) {
      action($r('app.string.recover'), () => this.perform(async () => {
        const id = await this.store.call<string>('finish', { value: this.shelf.pending[0] }); this.open(id)
      }))
    }
    if (!this.list().length && !this.session.active) {
      Column({ space: 16 }) {
        Image($r('app.media.ic_soundwave')).width(44).height(44)
        if (this.query || this.kind || this.tag) { heading($r('app.string.no_match')) } else { heading($r('app.string.empty')) }
        if (!this.query && !this.kind && !this.tag) {
          caption($r('app.string.no_records_hint'))
        }
      }.layoutWeight(1).width('100%').justifyContent(FlexAlign.Center).padding({ bottom: 60 })
    } else {
      List({ space: 4 }) {
        ForEach(this.list(), (item: Item) => {
          ListItem() {
            Button({ type: ButtonType.Normal }) {
              Column({ space: 8 }) {
                Row({ space: 16 }) {
                  Text(item.title).fontFamily('Geist').fontSize(16).fontWeight(FontWeight.Medium).fontColor($r('app.color.ink'))
                    .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).layoutWeight(1)
                  caption(clock(item.duration))
                }.width('100%')
                Row({ space: 16 }) {
                  caption(item.date.substring(0, 16).replace('T', ' '))
                  Text([this.shelf.kinds?.find(k => k.id === item.kind)?.name || '', item.tags.join(' · '), item.summary || item.folder].filter(s => !!s).join(' · ')).fontSize(14).fontColor($r('app.color.dim')).layoutWeight(1)
                    .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
                }.width('100%')
              }.width('100%').alignItems(HorizontalAlign.Start)
            }.width('100%').height(80).padding(12).backgroundColor(Color.Transparent).borderRadius(12).onClick(() => this.open(item.id))
          }
        }, (item: Item) => item.id + item.title + item.summary + item.folder + item.kind + item.tags.join())
      }.layoutWeight(1).width('100%')
    }
  }
  private filteredTodos(): Todo[] {
    return this.shelf.todos.filter((todo: Todo) => this.todoStatus === 'all' || todo.status === this.todoStatus)
  }
  @Builder
  todoTab(status: string, label: Resource) {
    Button(label, { type: ButtonType.Normal }).height(32).fontSize(14).fontColor($r('app.color.ink')).borderRadius(8)
      .backgroundColor(this.todoStatus === status ? $r('app.color.fill') : Color.Transparent).onClick(() => { this.todoStatus = status })
  }
  @Builder
  todos() {
    Row({ space: 4 }) {
      heading($r('app.string.todos'))
      Blank()
      this.todoTab('open', $r('app.string.pending'))
      this.todoTab('done', $r('app.string.done'))
      this.todoTab('all', $r('app.string.all'))
    }.width('100%')
    if (!this.filteredTodos().length) { caption($r('app.string.no_todos')) }
    List({ space: 20 }) {
      ForEach(this.filteredTodos(), (todo: Todo) => {
        ListItem() {
          Row({ space: 12 }) {
            Checkbox().select(todo.status === 'done').selectedColor($r('app.color.accent')).onChange((v: boolean) => {
              if (v !== (todo.status === 'done')) {
                this.perform(async () => { await this.store.call<boolean>('todo', { index: todo.id, value: v ? 'done' : 'open' }) })
              }
            })
            Column({ space: 4 }) {
              Text(todo.text).fontColor($r('app.color.ink')).fontSize(16)
                .decoration({ type: todo.status === 'done' ? TextDecorationType.LineThrough : TextDecorationType.None })
              caption([todo.owner, todo.due, todo.title].filter(s => !!s).join(' · '))
            }.alignItems(HorizontalAlign.Start).layoutWeight(1).onClick(() => this.open(todo.rec_id))
          }.width('100%')
        }
      }, (todo: Todo) => String(todo.id) + todo.status)
    }.width('100%').layoutWeight(1)
  }
  build() {
    Row() {
      this.sidebar()
      Column() {
        // The user must still be able to stop capture while an import or
        // transcription disables navigation and the page's controls.
        if (this.session.active && (this.locked || this.busy)) {
          RecordingControls({ session: this.session })
            .constraintSize({ maxWidth: 1120 }).margin({ bottom: 20 })
        }
        Column({ space: 20 }) {
          if (this.error) { signal(this.error, 'error') }
          if (this.busy) { LoadingProgress().width(24).height(24).color($r('app.color.accent')) }
          if (this.page === 'live') {
            Meeting({ session: this.session, book: this.session.book, model: this.shelf.config.liveModel || '',
              back: () => this.go('library', this.folder), settings: () => this.models() })
          } else if (this.page === 'ask') {
            heading($r('app.string.ask'))
            Questions({ chat: this.conversation, store: this.store, model: this.shelf.config.ask || this.shelf.config.llm, empty: this.shelf.records.length === 0,
              settings: () => this.models(), open: (id: string, t: number) => this.open(id, t) })
          } else if (this.page === 'detail') {
            Recording({ store: this.store, recID: this.selected, config: this.shelf.config, kinds: this.shelf.kinds || [], folders: this.shelf.folders,
              initialTime: this.seek, back: () => this.go(this.previousPage, this.folder), settings: () => this.models(),
              lock: (v: boolean) => { this.locked = v } })
          } else if (this.page === 'voices') {
            Voices({ store: this.store, records: this.shelf.records })
          } else if (this.page === 'settings') {
            Settings({ store: this.store, updates: this.updates, models: this.modelSettings, config: this.shelf.config,
              recording: this.session.active || this.session.busy || this.session.saving, pending: this.shelf.pending.length > 0,
              lock: (v: boolean) => { this.locked = v }, saved: (v: Models) => this.savedModels(v) })
          } else if (this.page === 'todos') { this.todos() }
          else { this.library() }
        }.layoutWeight(1).width('100%').constraintSize({ maxWidth: this.page === 'settings' || this.page === 'todos' || this.page === 'voices' ? 760 : 1120 })
          .alignItems(HorizontalAlign.Start).enabled(!this.busy)
      }.height('100%').layoutWeight(1).padding({ left: 48, right: 48, top: 24, bottom: 24 })
    }.backgroundColor($r('app.color.page')).width('100%').height('100%')
  }
}

import { common } from '@kit.AbilityKit'
import { util } from '@kit.ArkTS'
import { Store, Shelf, Folder, Item, Todo, Models, clock } from '../Store'
import { Recorder } from '../Recorder'
import { Recording } from '../Recording'
import { Settings } from '../Settings'
import { action, heading, caption, icon } from '../Controls'
import { importDocument } from '../Documents'

@Entry
@Component
struct Index {
  private store: Store = new Store()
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
  @State notices: string = ''
  private ctx(): common.UIAbilityContext { return this.getUIContext().getHostContext() as common.UIAbilityContext }
  aboutToAppear(): void {
    this.store.home = this.ctx().filesDir + '/ActaViva'
    this.getUIContext().getFont().registerFont({ familyName: 'Geist', familySrc: $rawfile('Geist.ttf') })
    this.load()
  }
  aboutToDisappear(): void { clearTimeout(this.searchTimer) }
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
    clearTimeout(this.searchTimer)
    this.query = ''
    if (page === 'library') { this.folder = folder }
    this.page = page
    if (page === 'library' || page === 'todos' || page === 'settings') { this.load() }
  }
  private open(id: string): void {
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
  private list(): Item[] {
    if (!this.folder) { return this.shelf.records }
    return this.shelf.records.filter(item => item.folder === this.folder || item.folder.startsWith(this.folder + '/'))
  }
  private async licenses(): Promise<void> {
    const raw = await this.ctx().resourceManager.getRawFileContent('licenses.txt')
    this.notices = util.TextDecoder.create('utf-8').decodeToString(raw)
    this.go('licenses')
  }
  @Builder
  navItem(symbol: Resource, title: ResourceStr, selected: () => boolean, click: () => void, indent: boolean = false, count: () => number = () => -1) {
    Button({ type: ButtonType.Normal }) {
      Row({ space: 12 }) {
        Image(symbol).width(18).height(18)
        Text(title).fontFamily('Geist').fontSize(14).fontWeight(selected() ? FontWeight.Medium : FontWeight.Normal)
          .fontColor($r('app.color.ink')).maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).layoutWeight(1)
        if (count() > 0) { Text(String(count())).fontSize(14).fontColor($r('app.color.dim')) }
      }.width('100%').padding({ left: indent ? 32 : 12, right: 12 })
    }.width('100%').height(40).padding(0).borderRadius(8).onClick(click)
      .backgroundColor(selected() ? $r('app.color.selected') : Color.Transparent)
  }
  @Builder
  sidebar() {
    Column({ space: 4 }) {
      Row({ space: 8 }) {
        Image($r('app.media.app_icon')).width(28).height(28).borderRadius(8)
        heading('ActaViva')
      }.width('100%').padding({ left: 8, bottom: 20 })
      Button({ type: ButtonType.Normal }) {
        Row({ space: 8 }) {
          Image($r('app.media.ic_microphone_inverse')).width(18).height(18)
          Text($r('app.string.record')).fontSize(14).fontWeight(FontWeight.Medium).fontColor($r('app.color.page'))
        }
      }.height(40).width('100%').backgroundColor($r('app.color.accent')).borderRadius(8).onClick(() => this.go('record')).margin({ bottom: 16 })
      this.navItem($r('app.media.ic_documentupload'), $r('app.string.import_file'), () => false, () => this.choose())
      this.navItem($r('app.media.ic_soundwave'), $r('app.string.library'), () => this.page === 'library' && !this.folder, () => this.go('library'))
      this.navItem($r('app.media.ic_checkcircle'), $r('app.string.todos'), () => this.page === 'todos', () => this.go('todos'), false,
        () => this.shelf.todos.filter(t => t.status === 'open').length)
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
            this.navItem($r('app.media.ic_folder'), folder.name, () => this.folder === folder.path && this.page === 'library',
              () => this.go('library', folder.path), !!folder.parent, () => folder.count)
          }
        }, (folder: Folder) => folder.path + ':' + folder.count)
      }.layoutWeight(1).width('100%')
      this.navItem($r('app.media.ic_setting'), $r('app.string.settings'), () => this.page === 'settings', () => this.go('settings'))
    }.width(208).height('100%').padding({ top: 28, left: 16, right: 16, bottom: 16 }).backgroundColor($r('app.color.fill'))
      .enabled(!this.locked && !this.busy)
  }
  @Builder
  library() {
    Row({ space: 24 }) {
      Text(this.folder || $r('app.string.library')).fontFamily('Geist').fontSize(18).fontWeight(FontWeight.Bold)
        .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis }).fontColor($r('app.color.ink')).layoutWeight(1)
      Search({ value: this.query, placeholder: $r('app.string.search') }).width('50%').constraintSize({ maxWidth: 328 })
        .height(38).fontColor($r('app.color.ink')).backgroundColor($r('app.color.fill')).borderRadius(12)
        .onChange(s => {
          this.query = s
          clearTimeout(this.searchTimer)
          this.searchTimer = setTimeout(() => this.load(), 200)
        })
    }.width('100%')
    if (this.shelf.pending.length > 0) {
      action($r('app.string.recover'), () => this.perform(async () => {
        const id = await this.store.call<string>('finish', { value: this.shelf.pending[0] }); this.open(id)
      }))
    }
    if (!this.list().length) {
      Column({ space: 16 }) {
        Image($r('app.media.ic_soundwave')).width(44).height(44)
        if (this.query) { heading($r('app.string.no_match')) } else { heading($r('app.string.empty')) }
        if (!this.query) {
          action($r('app.string.import_file'), () => this.choose())
          caption($r('app.string.formats'))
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
                  Text(item.summary || item.folder).fontSize(14).fontColor($r('app.color.dim')).layoutWeight(1)
                    .maxLines(1).textOverflow({ overflow: TextOverflow.Ellipsis })
                }.width('100%')
              }.width('100%').alignItems(HorizontalAlign.Start)
            }.width('100%').height(80).padding(12).backgroundColor(Color.Transparent).borderRadius(12).onClick(() => this.open(item.id))
          }
        }, (item: Item) => item.id + item.title + item.summary + item.folder)
      }.layoutWeight(1).width('100%')
    }
  }
  @Builder
  todos() {
    heading($r('app.string.todos'))
    if (!this.shelf.todos.length) { caption($r('app.string.no_todos')) }
    List({ space: 20 }) {
      ForEach(this.shelf.todos, (todo: Todo) => {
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
      Column({ space: 20 }) {
        if (this.error) { Text(this.error).fontSize(14).fontColor($r('app.color.dim')) }
        if (this.busy) { LoadingProgress().width(24).height(24).color($r('app.color.accent')) }
        if (this.page === 'record') {
          Recorder({ store: this.store, folder: this.folder, lock: (v: boolean) => { this.locked = v },
            done: (id: string) => { if (id) { this.open(id) } else { this.load() } } })
        } else if (this.page === 'detail') {
          Recording({ store: this.store, recID: this.selected, config: this.shelf.config, folders: this.shelf.folders,
            back: () => this.go('library', this.folder), settings: () => this.go('settings'), lock: (v: boolean) => { this.locked = v } })
        } else if (this.page === 'settings') {
          Settings({ store: this.store, config: this.shelf.config, saved: (v: Models) => { this.shelf.config = v },
            licenses: () => this.perform(() => this.licenses()) })
        } else if (this.page === 'licenses') {
          action($r('app.string.back'), () => this.go('settings'))
          Scroll() { Text(this.notices).fontSize(14).fontColor($r('app.color.ink')).copyOption(CopyOptions.InApp) }.layoutWeight(1)
        } else if (this.page === 'todos') { this.todos() }
        else { this.library() }
      }.height('100%').layoutWeight(1).alignItems(HorizontalAlign.Start).enabled(!this.busy)
        .padding({ left: 32, right: 32, top: 24, bottom: 24 })
    }.backgroundColor($r('app.color.page')).width('100%').height('100%')
  }
}

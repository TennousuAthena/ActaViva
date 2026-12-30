import { common } from '@kit.AbilityKit'
import { i18n } from '@kit.LocalizationKit'
import { fileIo as fs } from '@kit.CoreFileKit'
import { Session } from '../Session'

interface Folder { path: string }
interface Shelf { folders: Folder[] }
interface Args { value?: string; llm?: Service }
interface Service { provider: string; url: string; model: string; key?: string; consent?: string; saved?: boolean }
interface Notice { scope: string }
interface Config { llm: Service }
interface Secrets { secrets: Record<string, string> }
interface Ask { args: Secrets }

@Entry
@Component
struct Index {
  @State result: string = 'running'
  private saved: number = 0
  private say(line: string): void { console.info('ActaViva LOAD ' + line); this.result += '\n' + line }
  private async check(): Promise<void> {
    const ctx = this.getUIContext().getHostContext() as common.UIAbilityContext
    const home = ctx.filesDir + '/ActaViva-load'
    // A file stands in for the system's key store. The key in it is made up.
    const keys = ctx.filesDir + '/load-secrets.json'
    const library = new Session(async (name: string, args: string) => {
      if (name !== 'secrets.save') { throw new Error('unsupported') }
      const file = fs.openSync(keys, fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
      fs.writeSync(file.fd, JSON.stringify((JSON.parse(args) as Ask).args.secrets))
      fs.closeSync(file)
      this.saved++
      return true as Object
    })
    await library.open({ home: home, temp: ctx.tempDir, locale: 'zh-Hans', zone: i18n.getTimeZone().getID(),
      utcOffset: -new Date().getTimezoneOffset(), offers: ['secrets'],
      secrets: fs.accessSync(keys) ? JSON.parse(fs.readTextSync(keys)) as Record<string, string> : undefined })
    const none: Args = {}
    const before = await library.call<Shelf>('open', none)
    this.say('PASS open in the app process, folders kept: ' + before.folders.length.toString())
    const started = Date.now()
    const jobs: Promise<Shelf>[] = []
    for (let i = 0; i < 400; i++) { jobs.push(library.call<Shelf>('open', none)) }
    await Promise.all(jobs)
    this.say('PASS 400 overlapping calls, ms ' + (Date.now() - started).toString())
    const folder: Args = { value: '手机 ' + Date.now().toString() }
    await library.call<string>('newFolder', folder)
    const after = await library.call<Shelf>('open', none)
    this.say((after.folders.length === before.folders.length + 1 ? 'PASS' : 'FAIL') + ' write and read back')
    const service: Service = { provider: 'custom', url: 'https://one.invalid/v1', model: 'demo', key: 'fixture-value' }
    const draft: Args = { value: 'llm', llm: service }
    service.consent = (await library.call<Notice>('modelNotice', draft)).scope
    const config = await library.call<Config>('llmSave', draft)
    const file = fs.readTextSync(home + '/settings.json')
    this.say((config.llm.saved && this.saved === 1 && !file.includes('fixture-value') ? 'PASS' : 'FAIL') + ' key given to the app, not the file')
    try { await library.call<Object>('checkUpdate', none); this.say('PASS https request') }
    catch (e) { this.say('NETWORK ' + (e as Error).message) }
    const id = library.start('checkUpdate', none)
    const stopped = library.wait<Object>(id)
    library.cancel(id)
    try { await stopped; this.say('FAIL cancelled call') } catch (_) { this.say('PASS cancelled call') }
    await library.close()
    this.say('DONE')
  }
  aboutToAppear(): void { this.check().catch((e: Error) => this.say('FAIL ' + e.message)) }
  build() { Scroll() { Text(this.result).fontSize(16).padding(24) }.width('100%').height('100%') }
}

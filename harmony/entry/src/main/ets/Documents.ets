import { fileIo as fs, picker } from '@kit.CoreFileKit'
import { common } from '@kit.AbilityKit'
import library from 'libactaviva.so'
import { Store } from './Store'

export async function decodeAudio(fd: number, path: string): Promise<boolean> {
  const target = await fs.open(path, fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
  try {
    return await library.invoke('decode', fd.toString() + ':' + target.fd.toString()) === 'true'
  } finally { fs.closeSync(target) }
}

export async function importDocument(ctx: common.UIAbilityContext, store: Store, folder: string): Promise<string> {
  const dialog = new picker.DocumentViewPicker(ctx)
  const selected = await dialog.select({ maxSelectNumber: 1, fileSuffixFilters: ['.wav,.m4a,.mp3,.mp4,.aac,.json'] })
  if (!selected.length) { return '' }
  const uri = selected[0]
  const name = decodeURIComponent(uri.substring(uri.lastIndexOf('/') + 1))
  const json = name.toLowerCase().endsWith('.json')
  const path = store.home + (json ? '/incoming.json' : '/incoming.wav')
  const input = await fs.open(uri, fs.OpenMode.READ_ONLY)
  try {
    if (json && fs.statSync(input.fd).size > 32 * 1024 * 1024) { throw new Error('JSON > 32 MB') }
    if (json) {
      await fs.copyFile(input.fd, path)
    } else if (!await decodeAudio(input.fd, path)) {
      throw new Error(ctx.resourceManager.getStringSync($r('app.string.format_error').id))
    }
    return await store.call<string>('import', { value: name, folder: folder })
  } finally {
    fs.closeSync(input)
    if (fs.accessSync(path)) { fs.unlinkSync(path) }
  }
}

export async function exportDocument(ctx: common.UIAbilityContext, store: Store, id: string, title: string): Promise<boolean> {
  const dialog = new picker.DocumentViewPicker(ctx)
  const md = await store.call<string>('export', { id: id })
  const name = title.replace(/[\\/:*?"<>|]/g, '_').substring(0, 64) + '.md'
  const chosen = await dialog.save({ newFileNames: [name] })
  if (!chosen.length) { return false }
  const file = await fs.open(chosen[0], fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
  try {
    await fs.write(file.fd, md)
    await fs.fsync(file.fd)
  } finally { fs.closeSync(file) }
  return true
}

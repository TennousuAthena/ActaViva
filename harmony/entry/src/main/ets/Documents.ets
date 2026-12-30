import { fileIo as fs, picker } from '@kit.CoreFileKit'
import { unifiedDataChannel, uniformDataStruct, uniformTypeDescriptor } from '@kit.ArkData'
import { common } from '@kit.AbilityKit'
import library from 'libactaviva.so'
import { Store, Models } from './Store'

export async function decodeAudio(fd: number, path: string): Promise<boolean> {
  const target = await fs.open(path, fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
  try {
    return await library.invoke('decode', fd.toString() + ':' + target.fd.toString()) === 'true'
  } finally { fs.closeSync(target) }
}

interface Picked { id: string; known: boolean }
export interface Imported { ids: string[]; failed: number; known: number }

// Ignore plain text, including pasted file paths. Only the drag service
// grants access to a dropped file, just as the document picker does.
export function droppedFiles(data: unifiedDataChannel.UnifiedData): string[] {
  const files: string[] = []
  for (const record of data.getRecords()) {
    let uri = (record as unifiedDataChannel.File).uri
    if (!uri && record.getType() === uniformTypeDescriptor.UniformDataType.FILE_URI) {
      const value = record.getValue()
      uri = typeof value === 'string' ? value : (value as uniformDataStruct.FileUri)?.oriUri
    }
    if (typeof uri === 'string' && uri.startsWith('file://') && !files.includes(uri)) { files.push(uri) }
  }
  return files
}

export async function importDocuments(ctx: common.UIAbilityContext, store: Store, folder: string, files?: string[], config?: Models): Promise<Imported> {
  const selected = files || await new picker.DocumentViewPicker(ctx).select({ maxSelectNumber: 100, fileSuffixFilters: ['.wav,.m4a,.mp3,.mp4,.aac,.json'] })
  const result: Imported = { ids: [], failed: 0, known: 0 }
  // Decode in order. Each import owns the same temporary sandbox filenames.
  for (const uri of selected) {
    try {
      const picked = await importOne(ctx, store, folder, uri, config)
      result.ids.push(picked.id)
      if (picked.known) { result.known++ }
    } catch (e) {
      if (selected.length === 1) { throw new Error((e as Error).message) }
      result.failed++
    }
  }
  return result
}

async function importOne(ctx: common.UIAbilityContext, store: Store, folder: string, uri: string, config?: Models): Promise<Picked> {
  const name = decodeURIComponent(uri.substring(uri.lastIndexOf('/') + 1))
  const json = name.toLowerCase().endsWith('.json')
  const path = store.home + (json ? '/incoming.json' : '/incoming.wav')
  const original = store.home + '/incoming.media'
  const input = await fs.open(uri, fs.OpenMode.READ_ONLY)
  try {
    if (json && fs.statSync(input.fd).size > 32 * 1024 * 1024) { throw new Error(ctx.resourceManager.getStringSync($r('app.string.json_limit').id)) }
    if (json) {
      await fs.copyFile(input.fd, path)
    } else if (config) {
      await fs.copyFile(input.fd, original)
      const local = await fs.open(original, fs.OpenMode.READ_ONLY)
      try {
        if (!await decodeAudio(local.fd, path)) { throw new Error(ctx.resourceManager.getStringSync($r('app.string.format_error').id)) }
      } finally { fs.closeSync(local) }
      return await store.call<Picked>('pickMedia', { value: original, was: name.replace(/\.[^.]+$/, ''), folder: folder,
        asr: config.asr, llm: config.llm })
    } else if (!await decodeAudio(input.fd, path)) {
      throw new Error(ctx.resourceManager.getStringSync($r('app.string.format_error').id))
    }
    return await store.call<Picked>('importPicked', { value: name, folder: folder })
  } finally {
    fs.closeSync(input)
    if (config && !json && fs.accessSync(original)) { fs.unlinkSync(original) }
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

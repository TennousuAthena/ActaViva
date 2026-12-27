import { i18n } from '@kit.LocalizationKit'
import { common, ConfigurationConstant } from '@kit.AbilityKit'
import { fileIo as fs } from '@kit.CoreFileKit'

export function readTheme(ctx: common.UIAbilityContext): number {
  const path = ctx.filesDir + '/appearance'
  try {
    const value = fs.readTextSync(path)
    if (value === '0' || value === '1') { return Number(value) }
  } catch (_) {}
  return ConfigurationConstant.ColorMode.COLOR_MODE_NOT_SET
}

export function theme(ctx: common.UIAbilityContext, value: number, save: boolean = false): void {
  if (save) {
    const file = fs.openSync(ctx.filesDir + '/appearance', fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY | fs.OpenMode.TRUNC)
    try { fs.writeSync(file.fd, value.toString()) } finally { fs.closeSync(file) }
  }
  const mode = value === 1 ? ConfigurationConstant.ColorMode.COLOR_MODE_LIGHT :
    (value === 0 ? ConfigurationConstant.ColorMode.COLOR_MODE_DARK : ConfigurationConstant.ColorMode.COLOR_MODE_NOT_SET)
  ctx.getApplicationContext().setColorMode(mode)
}

let preference: string = ''
export function language(): string {
  const code = preference || i18n.System.getSystemLanguage()
  if (code.startsWith('zh')) { return /(Hant|HK|TW|MO)/.test(code) ? 'zh-Hant' : 'zh-Hans' }
  return 'en'
}
export function preferred(): string { return preference }
export function setLanguage(ctx: common.UIAbilityContext, value?: string): void {
  const file = ctx.filesDir + '/language'
  if (value !== undefined) {
    const fd = fs.openSync(file, fs.OpenMode.WRITE_ONLY | fs.OpenMode.CREATE | fs.OpenMode.TRUNC)
    try { fs.writeSync(fd.fd, value || 'system') } finally { fs.closeSync(fd) }
    preference = value
  } else {
    try {
      const saved = fs.readTextSync(file)
      if (['zh-Hans','zh-Hant','en'].includes(saved)) { preference = saved }
    } catch (_) {}
  }
  ctx.getApplicationContext().setLanguage(language() === 'en' ? 'en-US' : language())
}

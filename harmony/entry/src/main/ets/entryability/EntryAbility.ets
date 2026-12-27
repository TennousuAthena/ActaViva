import { UIAbility } from '@kit.AbilityKit'
import { window } from '@kit.ArkUI'
import { readTheme, theme, setLanguage } from '../Theme'

export default class EntryAbility extends UIAbility {
  onCreate(): void {
    theme(this.context, readTheme(this.context))
  }
  onWindowStageCreate(stage: window.WindowStage): void {
    stage.loadContent('pages/Index').then(() => setLanguage(this.context)).catch(() => console.error('ActaViva: window initialization failed'))
  }
}

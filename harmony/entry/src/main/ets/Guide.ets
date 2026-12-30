// Native Stack overlay follows the real target even inside a Scroll. The outline
// is transparent to input. Keep the actions in the same window for Esc and Tab.
export interface Frame { x: number; y: number; w: number; h: number }
export class GuideTargets {
  private areas: Map<number, Area> = new Map()
  changed: (step: number) => void = () => {}
  set(step: number, area: Area): void {
    if (step < 0) { return }
    this.areas.set(step, area)
    this.changed(step)
  }
  frame(step: number): Frame | undefined {
    const root = this.areas.get(9)
    const target = this.areas.get(step)
    if (!target || !root) { return undefined }
    const x = Number(target.globalPosition.x) - Number(root.globalPosition.x)
    const y = Number(target.globalPosition.y) - Number(root.globalPosition.y)
    const w = Math.min(Number(target.width), Number(root.width) - x - 8)
    const h = Math.min(Number(target.height), Number(root.height) - y - 8)
    if (x < 0 || y < 0 || w < 1 || h < 1) { return undefined }
    return { x: x, y: y, w: w, h: h }
  }
}

import { CaptureTask } from './Recorder'
import { common, wantAgent } from '@kit.AbilityKit'
import { backgroundTaskManager as tasks } from '@kit.BackgroundTasksKit'

// Only mobile windows create these tasks. Always release the same task ID,
// including when the window closes while the system is still granting it.
export class RecordingTask implements CaptureTask {
  private context: common.UIAbilityContext
  private id: number = -1
  private pending?: Promise<void>
  onLoss: () => void = () => {}
  constructor(context: common.UIAbilityContext) { this.context = context }
  private canceled = (event: tasks.ContinuousTaskCancelInfo): void => {
    if (event.id !== this.id) { return }
    this.id = -1
    this.detach()
    this.onLoss()
  }
  private suspended = (event: tasks.ContinuousTaskSuspendInfo): void => {
    if (event.suspendState && event.continuousTaskId === this.id) { this.onLoss() }
  }
  private detach(): void {
    try { tasks.off('continuousTaskCancel', this.canceled) } catch (_) {}
    try { tasks.off('continuousTaskSuspend', this.suspended) } catch (_) {}
  }
  private async start(): Promise<void> {
    const request = new tasks.ContinuousTaskRequest()
    request.backgroundTaskModes = [tasks.BackgroundTaskMode.MODE_AUDIO_RECORDING]
    // API 26 validates audioRecording against the generic notification
    // subtype. The audio-specific subtype is rejected with 9800005.
    request.backgroundTaskSubmodes = [tasks.BackgroundTaskSubmode.SUBMODE_NORMAL_NOTIFICATION]
    request.wantAgent = await wantAgent.getWantAgent({ wants: [{ bundleName: this.context.abilityInfo.bundleName,
      abilityName: this.context.abilityInfo.name }], operationType: wantAgent.OperationType.START_ABILITY,
      requestCode: 0, wantAgentFlags: [wantAgent.WantAgentFlags.UPDATE_PRESENT_FLAG] })
    tasks.on('continuousTaskCancel', this.canceled)
    try {
      tasks.on('continuousTaskSuspend', this.suspended)
      const result = await tasks.startBackgroundRunning(this.context, request)
      if (result.continuousTaskId === undefined) { throw new Error() }
      this.id = result.continuousTaskId
    } catch (_) { this.detach(); throw new Error() }
  }
  async acquire(): Promise<void> {
    if (this.id >= 0) { return }
    if (!this.pending) { this.pending = this.start() }
    try { await this.pending } finally { this.pending = undefined }
  }
  async release(): Promise<void> {
    if (this.pending) { try { await this.pending } catch (_) {} }
    const id = this.id
    if (id < 0) { return }
    this.id = -1
    this.detach()
    try { await tasks.stopBackgroundRunning(this.context, id) }
    catch (_) {
      // The system may have already canceled the task while we stopped.
      const running = await tasks.getAllContinuousTasks(this.context, true)
      if (running.some(info => info.continuousTaskId === id)) {
        this.id = id
        await tasks.stopBackgroundRunning(this.context, id)
        this.id = -1
      }
    }
  }
}

import type { Change, Status } from "./mygo";

const isActive = (status: string) => status === "queued" || status === "processing";

/**
 * Applies a recording:changed event directly to the cached sidebar status so
 * progress advances live and finished or deleted jobs leave the sidebar at once.
 */
export function applyRecordingChange(cur: Status | null, c: Change): Status | null {
  if (!cur || !c.id) return cur;
  const active = !c.deleted && isActive(c.status);
  const idx = cur.queue.findIndex((x) => x.id === c.id);
  if (!active) {
    if (idx < 0) return cur;
    return { ...cur, queue: cur.queue.filter((x) => x.id !== c.id) };
  }
  if (idx < 0) return cur;
  const prev = cur.queue[idx]!;
  const queue = cur.queue.slice();
  queue[idx] = {
    ...prev,
    status: c.status,
    stage: c.stage,
    stage_label: c.stage_label,
    progress: c.progress,
    error: c.error,
    title: c.title || prev.title,
  };
  return { ...cur, queue };
}

/**
 * Returns true when a recording change should refresh Status immediately rather
 * than waiting for the 600 ms debounce: a job currently in the sidebar queue
 * finishing/failing/being deleted, or a newly queued/processing job entering it.
 * Changes to already-settled recordings outside the queue stay debounced.
 */
export function shouldRefreshStatusNow(cur: Status | null, c: Change): boolean {
  if (!c.id) return false;
  const inQueue = cur ? cur.queue.some((x) => x.id === c.id) : false;
  const active = !c.deleted && isActive(c.status);
  if (active) return !inQueue;
  return inQueue;
}

/**
 * Reports whether the recording header should show the "No audio" badge.
 * Audio is still being prepared while a recording is queued or processing.
 */
export function showNoAudio(rec: { status: string; has_audio: boolean }): boolean {
  return !isActive(rec.status) && !rec.has_audio;
}

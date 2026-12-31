import { expect, test } from "bun:test";
import type { Brief, Change, Status } from "../src/mygo";
import { applyRecordingChange, shouldRefreshStatusNow, showNoAudio } from "../src/queue_state";

const job = (id: string, status = "processing", stage = "transcribe", progress = 0.04): Brief => ({
  id,
  title: "mixed",
  source_name: "mixed.wav",
  recorded_at: "2026-12-31T14:00:00Z",
  duration: 28,
  kind: "meeting",
  folder: "",
  tags: [],
  people: [],
  summary: "",
  status,
  stage,
  stage_label: "转写",
  progress,
  error: "",
  notes_status: "",
  export_error: "",
  has_audio: true,
  silent_sample: false,
  audio_track: 0,
  track_count: 1,
  todos_open: 0,
  todos_done: 0,
  builtin_model: "TinyASR",
  system_asr: false,
});

const change = (overrides: Partial<Change>): Change => ({
  id: "rec-1",
  status: "ready",
  stage: "",
  stage_label: "",
  progress: 1,
  error: "",
  notes_status: "none",
  export_error: "",
  title: "mixed",
  deleted: false,
  outside: false,
  ...overrides,
});

const baseStatus = (queue: Brief[]): Status => ({ queue } as Status);

test("finishing or failing a recording removes it from the sidebar queue immediately", () => {
  for (const terminal of [
    change({ id: "rec-1", status: "ready" }),
    change({ id: "rec-1", status: "failed", error: "fail" }),
    change({ id: "rec-1", status: "processing", deleted: true }),
  ]) {
    const cur = baseStatus([job("rec-1"), job("rec-2", "queued", "prepare", 0)]);
    expect(shouldRefreshStatusNow(cur, terminal)).toBe(true);
    const next = applyRecordingChange(cur, terminal);
    expect(next?.queue.map((x) => x.id)).toEqual(["rec-2"]);
  }
});

test("in-progress updates advance sidebar progress in place without waiting for debounce", () => {
  const cur = baseStatus([job("rec-1", "processing", "transcribe", 0.04)]);
  const mid = change({ id: "rec-1", status: "processing", stage: "diarize", stage_label: "区分说话人", progress: 0.65 });
  expect(shouldRefreshStatusNow(cur, mid)).toBe(false);
  const next = applyRecordingChange(cur, mid);
  expect(next?.queue[0]?.stage).toBe("diarize");
  expect(next?.queue[0]?.stage_label).toBe("区分说话人");
  expect(next?.queue[0]?.progress).toBe(0.65);
});

test("a newly queued recording not yet in status triggers immediate refresh", () => {
  const cur = baseStatus([]);
  const started = change({ id: "rec-new", status: "processing", stage: "prepare", stage_label: "准备音频", progress: 0 });
  expect(shouldRefreshStatusNow(cur, started)).toBe(true);
  expect(shouldRefreshStatusNow(null, started)).toBe(true);
});

test("100 consecutive changes to settled recordings outside the queue never trigger immediate refresh", () => {
  const cur = baseStatus([job("active-1", "processing", "transcribe", 0.5)]);
  let immediateCount = 0;
  for (let i = 0; i < 100; i++) {
    const ev = change({
      id: `done-${i}`,
      status: i % 3 === 0 ? "ready" : i % 3 === 1 ? "failed" : "ready",
      title: `renamed-${i}`,
      deleted: i === 99,
    });
    if (shouldRefreshStatusNow(cur, ev)) immediateCount++;
    expect(applyRecordingChange(cur, ev)).toBe(cur);
  }
  expect(immediateCount).toBe(0);
  expect(shouldRefreshStatusNow(null, change({ id: "done-0", status: "ready" }))).toBe(false);
});

test("no-audio metadata is hidden while queued or processing and shown once settled without audio", () => {
  expect(showNoAudio({ status: "queued", has_audio: false })).toBe(false);
  expect(showNoAudio({ status: "processing", has_audio: false })).toBe(false);
  expect(showNoAudio({ status: "ready", has_audio: false })).toBe(true);
  expect(showNoAudio({ status: "failed", has_audio: false })).toBe(true);
  expect(showNoAudio({ status: "ready", has_audio: true })).toBe(false);
});

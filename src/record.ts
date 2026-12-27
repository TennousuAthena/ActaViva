// Recording from this Mac (DESIGN.md › 录音): the button that starts it,
// the card that shows it going, and its line in the sidebar. The state comes
// from Go ten times a second (events.liveChanged); Go also asks for the
// microphone, keeps the menu bar item and notices a meeting's end.
import { html } from "htm/preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Library, events, type LivePreview, type LiveSource, type LiveState, type MicInfo, type RecordOptions } from "./mygo";
import { I, Icon, type IconType } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { clock, errText, fail, nav, store, toast } from "./ui";
import { tr } from "./i18n";

const idle: LiveState = {
  recording: false, paused: false, saving: false, seconds: 0, ending: null,
  microphone: { on: false, running: false, level: 0, heard: false, device: "", echo_cancel: false, problem: "" },
  system: { on: false, running: false, level: 0, heard: false, device: "", echo_cancel: false, problem: "" },
};

export const live = store<LiveState>(idle);

/** Follows recording for the whole window; says when one is saved. */
export function watchLive() {
  Library.liveState().then((s) => live.set(s)).catch(() => {});
  return events.liveChanged.on((s) => {
    const was = live.get();
    live.set(s);
    if (was.saving && !s.saving) {
      if (s.saved) toast(tr("录音已保存 · 正在转写"), { action: { label: tr("打开"), fn: () => nav("#/r/" + s.saved) } });
      else if (s.error) toast(s.error, { bad: true });
    }
  });
}

const SOURCES: [string, string][] = [["both", tr("麦克风和系统音频")], ["mic", tr("仅麦克风")], ["system", tr("仅系统音频")]];

/** Starts recording with a choice; the system asks for the microphone the first time. */
async function start(opts: RecordOptions) {
  try {
    live.set(await Library.startRecording(opts));
  } catch (e) {
    const msg = errText(e);
    if (msg.includes(tr("未获得麦克风权限"))) {
      toast(msg, { bad: true, action: { label: tr("打开设置"), fn: () => { Library.openPrivacy("microphone").catch(fail); } } });
    } else fail(e);
  }
}

/** The library's 录音 button: a click records what was chosen last, the arrow chooses. */
export function RecordButton({ folder = "" }: { folder?: string }) {
  const s = live.use();
  const [choice, setChoice] = useState<RecordOptions>({ sources: "both", microphone: "", folder: "", disable_preview: false });
  const [preview, setPreview] = useState(false);
  const [mics, setMics] = useState<MicInfo[]>([]);
  const [menuAt, setMenuAt] = useState<HTMLElement | null>(null);
  const [busy, setBusy] = useState(false);
  const [supported, setSupported] = useState<boolean | null>(null);
  useEffect(() => {
    Promise.all([Library.recordAccess(), Library.recordChoice()]).then(([access, opts]) => {
      setChoice(opts);
      setSupported(access.supported);
    }).catch(fail);
  }, []);
  if (s.recording || s.saving) return null;
  const go = async (opts = choice) => {
    setBusy(true);
    setChoice(opts);
    await start({ ...opts, folder });
    setBusy(false);
  };
  const openMenu = async (el: HTMLElement) => {
    if (menuAt) { setMenuAt(null); return; }
    const [devices, access] = await Promise.all([Library.microphones().catch(() => []), Library.recordAccess().catch(() => null)]);
    setMics(devices);
    setPreview(!!access?.preview);
    setMenuAt(el);
  };
  const def = mics.find((m) => m.default);
  // The arrow chooses, the button records: a choice is kept for next time.
  const pick = (o: RecordOptions) => { setChoice(o); Library.saveRecordChoice(o).catch(() => {}); };
  const items: MenuItem[] = [
    ...SOURCES.map(([k, label]) => ({ label, checked: choice.sources === k, run: () => pick({ ...choice, sources: k }) })),
    ...(choice.sources !== "system" && mics.length > 0 ? [{ label: tr("麦克风"), icon: I.library, gap: true, items: [
      { label: tr("跟随系统"), note: def?.name, checked: !choice.microphone, run: () => pick({ ...choice, microphone: "" }) },
      ...mics.map((m, i) => ({ label: m.name, checked: choice.microphone === m.uid, gap: i === 0,
        run: () => pick({ ...choice, microphone: m.uid }) })),
    ] }] : []),
    { label: tr("实时转写"), gap: true, toggle: true, checked: preview && !choice.disable_preview,
      disabled: !preview, note: preview ? undefined : tr("需要本机转写"),
      run: () => pick({ ...choice, disable_preview: !choice.disable_preview }) },
  ];
  return html`<div class="rec-btn">
    <button class="btn primary rec-go" disabled=${busy || !supported} title=${supported === false ? tr("此设备不支持录音") : SOURCES.find(([k]) => k === choice.sources)?.[1]} onClick=${() => go()}>
      <${Icon} of=${busy ? I.loader : I.record} spin=${busy} filled=${!busy} />${tr("录音@@按钮")}</button>
    <button class="btn primary rec-more" disabled=${!supported} aria-label=${tr("录制来源")} aria-haspopup="menu" aria-expanded=${menuAt ? "true" : "false"}
      onClick=${(e: MouseEvent) => openMenu(e.currentTarget as HTMLElement)}><${Icon} of=${I.down} /></button>
    ${menuAt && html`<${Menu} anchor=${menuAt} items=${items} onClose=${() => setMenuAt(null)} />`}
  </div>`;
}

/** How full a level meter is: RMS from -55 dB (empty) to -10 dB (full). */
const fill = (level: number) => Math.max(0, Math.min(1, (20 * Math.log10(Math.max(level, 1e-6)) + 55) / 45));

function Meter({ src, icon, name, what }: { src: LiveSource; icon: IconType; name: string; what: "microphone" | "system" }) {
  if (!src.on) return null;
  const problem = src.problem === "denied" ? tr("未授权") : src.problem === "silent" ? tr("无声音") : src.problem === "failed" ? tr("录制失败") : "";
  const tip = what === "microphone" && src.on && !src.echo_cancel && !problem ? tr`${name} · 未启用回声消除` : name;
  return html`<div class=${"meter" + (problem ? " bad" : "")} title=${tip}>
    <${Icon} of=${problem ? I.alert : icon} />
    <span class="meter-name">${name}</span>
    ${problem ? html`<span class="meter-note">${problem}</span>${src.problem === "denied" && html`<button class="btn sm quiet"
        onClick=${() => Library.openPrivacy(what).catch(fail)}>${tr("打开设置")}</button>`}`
      : html`<span class="meter-bar"><i style=${`width:${Math.round(fill(src.level) * 100)}%`}></i></span>`}
  </div>`;
}

/** A rolling preview, independent of the transcript made after Stop. */
function TranscriptPreview({ preview, paused }: { preview: LivePreview; paused: boolean }) {
  const [open, setOpen] = useState(true);
  const pane = useRef<HTMLDivElement>(null);
  const follow = useRef(true);
  const { state, text, draft } = preview;
  useLayoutEffect(() => {
    const el = pane.current;
    if (el && follow.current) el.scrollTop = el.scrollHeight;
  }, [text, draft, open]);
  const needsSetup = state === "missing" || state === "system_unavailable";
  const message = state === "failed" ? tr("实时转写中断，录音不受影响")
    : state === "system_unavailable" ? tr("系统转写不可用")
    : state === "missing" ? tr("尚未下载转写模型")
    : state === "changed" ? tr("已切换服务，实时转写已停止")
    : paused ? "" : state === "connecting" ? tr("连接中")
    : preview.system ? tr("系统转写") : !text && !draft ? tr("等待发言") : "";
  return html`<div class="live-preview">
    <div class="preview-head">
      <button class="preview-toggle" aria-expanded=${String(open)} onClick=${() => { follow.current = true; setOpen(!open); }}>
        <${Icon} of=${I.asr} />${tr("实时转写")}<${Icon} of=${open ? I.up : I.down} />
      </button>
      ${message && html`<span class="dim" role="status">${message}</span>`}
      ${(needsSetup || (!paused && state === "failed")) && html`<div class="row">
        ${needsSetup && html`<button class="btn sm" onClick=${() => nav("#/settings?tab=models", { root: true })}>${tr("前往设置")}</button>`}
        ${!paused && html`<button class="btn sm" onClick=${() => Library.retryLivePreview().catch(fail)}>${tr("重试")}</button>`}
      </div>`}
    </div>
    ${open && (text || draft) && html`<div ref=${pane} class="preview-text selectable" aria-live="polite"
      onScroll=${(e: Event) => {
        const el = e.currentTarget as HTMLElement;
        follow.current = el.scrollHeight - el.scrollTop - el.clientHeight < 16;
      }}>${draft ? text : text.trimEnd()}<span class="dim">${draft}</span></div>`}
  </div>`;
}

/** The card at the top of the library while recording, and while it's saved. */
export function LiveCard() {
  const s = live.use();
  const [stopping, setStopping] = useState(false);
  if (!s.recording && !s.saving) return null;
  if (s.saving) {
    return html`<section class="live-card saving"><${Icon} of=${I.loader} spin /><span class="live-title">${tr("正在保存录音")}</span></section>`;
  }
  const stop = async () => {
    setStopping(true);
    try { live.set(await Library.stopRecording()); } catch (e) { fail(e); }
    setStopping(false);
  };
  const pause = async () => { try { live.set(await Library.pauseRecording(!s.paused)); } catch (e) { fail(e); } };
  const e = s.ending;
  return html`<section class=${"live-card" + (s.paused ? " paused" : "")} aria-label=${tr("录音")}>
    <div class="live-top">
      <span class="live-dot" aria-hidden="true"></span>
      <span class="live-title">${s.paused ? tr("已暂停") : tr("录音中")}</span>
      <span class="live-clock">${clock(s.seconds)}</span>
      <span class="grow"></span>
      <button class="btn" onClick=${pause}><${Icon} of=${s.paused ? I.play : I.pause} filled />${s.paused ? tr("继续") : tr("暂停")}</button>
      <button class="btn primary" disabled=${stopping} onClick=${stop}><${Icon} of=${stopping ? I.loader : I.stop} spin=${stopping} filled=${!stopping} />${tr("停止")}</button>
    </div>
    <div class="live-meters">
      <${Meter} src=${s.microphone} icon=${I.library} name=${s.microphone.device || tr("麦克风")} what="microphone" />
      <${Meter} src=${s.system} icon=${I.speaker} name=${tr("系统音频")} what="system" />
    </div>
    ${s.preview && html`<${TranscriptPreview} preview=${s.preview} paused=${s.paused} />`}
    ${e && html`<div class="live-end">
      <span class="grow">${tr`${e.reason === "app" ? tr`${e.app || tr("会议")}已结束` : tr("10 分钟无人发言")} · ${e.seconds} 秒后停止`}</span>
      <button class="btn sm" onClick=${async () => { try { live.set(await Library.keepRecording()); } catch (x) { fail(x); } }}>${tr("继续录音")}</button>
    </div>`}
  </section>`;
}

/** The sidebar's line while recording: wherever the window is, it says so. */
export function SideLive({ onLibrary }: { onLibrary: boolean }) {
  const s = live.use();
  if (s.saving) return html`<div class="side-note"><${Icon} of=${I.loader} spin />${tr("正在保存录音")}</div>`;
  if (!s.recording) return null;
  return html`<button class=${"side-live" + (s.paused ? " paused" : "")} title=${onLibrary ? "" : tr("返回录音")} onClick=${() => nav("#/", { root: true })}>
    <span class="live-dot" aria-hidden="true"></span><span class="grow">${s.paused ? tr("已暂停") : tr("录音中")}</span><b>${clock(s.seconds)}</b>
  </button>`;
}

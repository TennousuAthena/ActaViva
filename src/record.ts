// Recording from this Mac (DESIGN.md › 录音): the button that starts it,
// the card and the timer in the sidebar. The state comes
// from Go ten times a second (events.liveChanged); Go also asks for the
// microphone, keeps the menu bar item and notices a meeting's end.
import { html } from "htm/preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Library, events, type LiveSource, type LiveState, type MicInfo, type RecordOptions } from "./mygo";
import { I, Icon, type IconType } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { clock, errText, fail, nav, parseHash, store, toast } from "./ui";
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
    if (s.recording && s.preview && !was.recording) showRecording();
    if (was.saving && !s.saving) {
      if (s.saved) toast(tr("录音已保存 · 正在转写"), { action: { label: tr("打开"), fn: () => nav("#/r/" + s.saved) } });
      else if (s.error) toast(s.error, { bad: true });
    }
  });
}

const SOURCES: [string, string][] = [["both", tr("麦克风和系统音频")], ["mic", tr("仅麦克风")], ["system", tr("仅系统音频")]];

/** Reopen the meeting, or the library controls when captions are off. */
function showRecording() {
  if (live.get().preview) {
    if (parseHash(location.hash).page !== "live") nav("#/live");
    return;
  }
  if (parseHash(location.hash).page !== "library") nav("#/", { root: true });
  document.querySelector(".main")?.scrollTo(0, 0);
}

/** Starts recording with a choice; the system asks for the microphone the first time. */
async function start(opts: RecordOptions) {
  try {
    live.set(await Library.startRecording(opts));
    showRecording();
  } catch (e) {
    const msg = errText(e);
    if (msg.includes(tr("未获得麦克风权限"))) {
      toast(msg, { bad: true, action: { label: tr("打开设置"), fn: () => { Library.openPrivacy("microphone").catch(fail); } } });
    } else fail(e);
  }
}

/** The sidebar's 录音 button: a click records what was chosen last, the arrow chooses. */
export function RecordButton({ folder }: { folder: string }) {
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
  useEffect(() => { if (s.recording || s.saving) setMenuAt(null); }, [s.recording, s.saving]);
  if (s.saving) return html`<div class="rec-btn side-live" role="status"><${Icon} of=${I.loader} spin />${tr("正在保存录音")}</div>`;
  if (s.recording) return html`<button class=${"rec-btn side-live" + (s.paused ? " paused" : "")} title=${tr("返回录音")} onClick=${showRecording}>
    <span class="live-dot" aria-hidden="true"></span><span>${s.paused ? tr("已暂停") : tr("录音中")}</span><b>${clock(s.seconds)}</b>
  </button>`;
  const go = async () => {
    setMenuAt(null);
    setBusy(true);
    await start({ ...choice, folder });
    setBusy(false);
  };
  const openMenu = async (el: HTMLElement) => {
    if (menuAt) { setMenuAt(null); return; }
    const [devices, access] = await Promise.all([Library.microphones().catch(() => []), Library.recordAccess().catch(() => null)]);
    if (!el.isConnected) return;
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
    <button class="btn primary rec-go" disabled=${busy || !supported} title=${supported === false ? tr("此设备不支持录音") : SOURCES.find(([k]) => k === choice.sources)?.[1]} onClick=${go}>
      <${Icon} of=${busy ? I.loader : I.library} spin=${busy} />${tr("录音@@按钮")}</button>
    <button class="btn primary rec-more" disabled=${busy || !supported} title=${tr("录制来源")} aria-label=${tr("录制来源")} aria-haspopup="menu" aria-expanded=${menuAt ? "true" : "false"}
      onClick=${(e: MouseEvent) => openMenu(e.currentTarget as HTMLElement)}><${Icon} of=${I.down} /></button>
    ${menuAt && html`<${Menu} trigger=${menuAt} anchor=${menuAt.parentElement!} align="start" items=${items} onClose=${() => setMenuAt(null)} />`}
  </div>`;
}

/** How full a level meter is: RMS from -55 dB (empty) to -10 dB (full). */
const fill = (level: number) => Math.max(0, Math.min(1, (20 * Math.log10(Math.max(level, 1e-6)) + 55) / 45));

// Only actual, non-paused meter events advance the strip. Draw the last two
// seconds without putting this high-frequency history in the meeting state.
function Levels({ level, paused }: { level: number; paused: boolean }) {
  const ref = useRef<SVGSVGElement>(null);
  const history = useRef<number[]>([]);
  useEffect(() => {
    if (paused) return;
    const values = history.current;
    values.push(fill(level));
    if (values.length > 20) values.shift();
    const path = ref.current?.firstElementChild;
    path?.setAttribute("d", Array.from({ length: 20 }, (_, i) => {
      const h = Math.max(1, Math.round(10 * (values[values.length - 20 + i] || 0)));
      return "M" + (i * 4 + 2) + " " + (12 - h) + "v" + (2 * h);
    }).join(""));
  });
  return html`<svg class="meter-wave" ref=${ref} viewBox="0 0 80 24" preserveAspectRatio="none" aria-hidden="true">
    <path fill="none" stroke="currentColor" stroke-width="2" vector-effect="non-scaling-stroke" stroke-linecap="round" /></svg>`;
}

function Meter({ src, icon, name, what, wave, paused }: { src: LiveSource; icon: IconType; name: string; what: "microphone" | "system"; wave: boolean; paused: boolean }) {
  if (!src.on) return null;
  const quiet = what === "system" && src.problem === "quiet";
  const problem = src.problem === "denied" ? tr("未授权") : src.problem === "silent" ? tr("无声音") : src.problem === "failed" ? tr("录制失败") : "";
  const tip = what === "microphone" && src.on && !src.echo_cancel && !problem ? tr`${name} · 未启用回声消除` : name;
  return html`<div class=${"meter" + (problem ? " bad" : "")} data-tone=${problem ? "error" : undefined} title=${tip}>
    <${Icon} of=${problem ? I.error : icon} />
    <span class="meter-name">${name}</span>
    ${problem ? html`<span class="meter-note">${problem}</span>${src.problem === "denied" && html`<button class="btn sm quiet"
        onClick=${() => Library.openPrivacy(what).catch(fail)}>${tr("打开设置")}</button>`}`
      : quiet ? html`<span class="meter-note">${tr("暂无声音")}</span>`
      : wave ? html`<${Levels} level=${src.level} paused=${paused} />`
      : html`<span class="meter-bar"><i style=${`width:${Math.round(fill(src.level) * 100)}%`}></i></span>`}
  </div>`;
}

/** The recording controls stay available in the library and the live view. */
export function LiveCard({ full = false }: { full?: boolean }) {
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
  const action = s.paused ? tr("继续@@录音") : tr("暂停");
  return html`<section class=${"live-card" + (s.paused ? " paused" : "")} aria-label=${tr("录音")}>
    <div class="live-top">
      <span class="live-dot" aria-hidden="true"></span>
      <span class="live-title">${s.paused ? tr("已暂停") : tr("录音中")}</span>
      <span class="live-clock">${clock(s.seconds)}</span>
      <span class="grow"></span>
      <button class="btn" title=${action} aria-label=${action} onClick=${pause}><${Icon} of=${s.paused ? I.play : I.pause} filled />${!full && action}</button>
      <button class="btn primary" disabled=${stopping} onClick=${stop}>${(!full || stopping) && html`<${Icon} of=${stopping ? I.loader : I.stop} spin=${stopping} filled=${!stopping} />`}${full ? tr("结束录音") : tr("停止")}</button>
    </div>
    <div class="live-meters">
      <${Meter} wave=${full} paused=${s.paused} src=${s.microphone} icon=${I.library} name=${s.microphone.device || tr("麦克风")} what="microphone" />
      <${Meter} wave=${full} paused=${s.paused} src=${s.system} icon=${I.speaker} name=${tr("系统音频")} what="system" />
    </div>
    ${s.preview && !full && html`<button class="preview-toggle" onClick=${showRecording}><${Icon} of=${I.asr} />${tr("查看实时转写")}<${Icon} of=${I.sub} /></button>`}
    ${e && html`<div class="live-end">
      <span class="grow">${tr`${e.reason === "app" ? tr`${e.app || tr("会议")}已结束` : tr("10 分钟无人发言")} · ${e.seconds} 秒后停止`}</span>
      <button class="btn sm" onClick=${async () => { try { live.set(await Library.keepRecording()); } catch (x) { fail(x); } }}>${tr("继续录音")}</button>
    </div>`}
  </section>`;
}

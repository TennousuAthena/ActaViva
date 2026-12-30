// The first-run guide (DESIGN.md › 第一次打开): small marks beside the real
// things, on an optional sample recording, then the
// choices only the user can make. Nothing is covered or locked: what a mark
// points at works as it always does.
import { html } from "htm/preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { events, Library, type Found, type GuideInfo, type PublicSettings, type SpeechModels } from "./mygo";
import { I, Icon } from "./icons";
import { fail, listed, nav, pct, store } from "./ui";
import { builtinModelLabel, Signal, reachTone } from "./service";
import { tr } from "./i18n";
import { updates } from "./updates";

type Step = {
  /** The page it is on. */
  at: (sample: string) => string;
  /** What it points at. */
  target: string;
  text: string;
  /** What the main button says, when not 下一步. */
  next?: string;
  /** It needs the sample recording. */
  sample?: boolean;
  audio?: boolean;
  setup?: "asr" | "llm" | "updates";
};

const STEPS: Step[] = [
  { at: () => "#/", target: "[data-rec='$']", text: tr("从示例录音开始"), next: tr("打开"), sample: true },
  { at: (s) => "#/r/" + s, target: ".topic-h .t", text: tr("点按时间跳转"), sample: true, audio: true },
  { at: (s) => "#/r/" + s, target: ".whos .who:nth-child(2)", text: tr("点按头像，为说话人命名"), sample: true },
  { at: (s) => "#/r/" + s, target: ".navs [data-page='todos']", text: tr("在「待办」查看任务"), sample: true },
  { at: () => "#/", target: ".rec-btn", text: tr("从这里开始录音") },
  { at: () => "#/settings?tab=models", target: "#set-asr", text: "", setup: "asr" },
  { at: () => "#/settings?tab=models", target: "#set-llm", text: "", setup: "llm" },
  { at: () => "#/settings?tab=about", target: "#set-updates", text: tr("自动检查 GitHub 上的新版本？"), setup: "updates", next: tr("完成") },
];

const info = store<(GuideInfo & { session: number }) | null>(null);

/** Opening Help during the guide starts over. Ignore an older startup reply. */
export function watchGuide() {
  let session = 0;
  const start = (g: GuideInfo) => info.set(g.show ? { ...g, session: ++session } : null);
  const off = events.guideChanged.on(start);
  Library.guide().then((g) => { if (!session) start(g); }).catch(fail);
  return () => { session++; off(); };
}

export function Guide({ hash }: { hash: string }) {
  const g = info.use();
  return g && html`<${Walkthrough} key=${g.session} initial=${g} hash=${hash} />`;
}

function Walkthrough({ initial, hash }: { initial: GuideInfo; hash: string }) {
  const [g, setGuide] = useState(initial);
  const [ask, setAsk] = useState(!initial.sample);
  const update = updates.use();
  const [saving, setSaving] = useState(false);
  const [i, setI] = useState(0);
  const steps = STEPS.filter((s) => (!s.sample || g.sample) && (!s.audio || g.has_audio));
  const step = steps[i]!;
  const page = step.at(g.sample);
  useEffect(() => {
    if ((location.hash || "#/") !== page) nav(page, { root: page === "#/" || !!step.setup });
  }, [i, page, ask]);
  const end = () => {
    info.set(null);
    Library.endGuide().catch(fail);
  };
  const chooseSample = async (include: boolean) => {
    if (saving) return;
    setSaving(true);
    try {
      if (include) setGuide(await Library.importSample());
      // Persist the choice even if the user closes the app during the short tour.
      else await Library.endGuide();
    }
    catch (e) { fail(e); }
    finally { setSaving(false); setAsk(false); }
  };
  // The question chooses the length of the walkthrough. The first numbered
  // step is either the sample or the Record button, including after errors.
  if (ask) return html`<${Mark} key="sample" above=${false} target=${hash === "/" || !hash ? ".page > .head" : ""} question last=${false} end=${end}>
    <b>${tr("导入示例录音？")}</b>
    <div class="mark-acts">
      <span class="grow"></span>
      <button class="btn sm quiet" disabled=${saving} onClick=${() => chooseSample(false)}>${tr("暂不导入")}</button>
      <button class="btn sm primary" disabled=${saving} onClick=${() => chooseSample(true)}>${tr("导入示例")}</button>
    </div>
  </${Mark}>`;
  const next = () => {
    if (i < steps.length - 1) { setI(i + 1); return; }
    end();
    nav("#/", { root: true });
  };
  const choose = async (enabled: boolean) => {
    if (saving) return;
    setSaving(true);
    try { await Library.setUpdateChecks(enabled); next(); }
    catch (e) { fail(e); }
    finally { setSaving(false); }
  };
  // On another page than the step's, the mark waits in the corner.
  const here = "#/" + hash.replace(/^#?\/?/, "").split("@")[0] === page;
  const prompt = step.setup === "updates" && update?.preference.answered
    ? update.preference.enabled ? tr("自动检查更新已开启") : tr("自动检查更新已关闭")
    : step.text;
  return html`<${Mark} key=${i} above=${step.setup === "asr" || step.setup === "llm"} target=${here ? step.target.replace("$", g.sample) : ""} last=${i === steps.length - 1} end=${end}>
    ${step.setup === "asr" ? html`<${SetupASR} />` : step.setup === "llm" ? html`<${SetupLLM} />` : html`<b>${prompt}</b>`}
    <div class="mark-acts"><span class="dim">${i + 1} / ${steps.length}</span><span class="grow"></span>
      ${i < steps.length - 1 && html`<button class="btn sm quiet" onClick=${end}>${tr("跳过")}</button>`}
      ${here && step.setup === "updates" && !update?.preference.answered ? html`
        <button class="btn sm quiet" disabled=${!update || saving} onClick=${() => choose(false)}>${tr("不开启")}</button>
        <button class="btn sm primary" disabled=${!update || saving} onClick=${() => choose(true)}>${tr("开启")}</button>`
        : html`<button class="btn sm primary" onClick=${here ? next : () => nav(page)}>${here ? step.next || tr("下一步") : tr("继续")}</button>`}</div>
  </${Mark}>`;
}

/**
 * A small panel beside what it points at, which gets a ring; above it at
 * the right when what comes under it is to be used.
 */
function Mark({ target, question, above, last, end, children }: { target: string; question?: boolean; above: boolean; last: boolean; end: () => void; children?: unknown }) {
  const box = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ x: number; y: number; ring: DOMRect | null; radius: number } | null>(null);
  useLayoutEffect(() => {
    let raf = 0, seen: Element | null = null, was = "";
    const place = () => {
      raf = requestAnimationFrame(place);
      const m = box.current;
      if (!m) return;
      const el = target ? document.querySelector(target) : null;
      // DOM rectangles include CSS zoom. Fixed offsets and layout sizes do not.
      const zoom = m.currentCSSZoom || 1;
      const W = innerWidth / zoom, H = innerHeight / zoom, gap = 12;
      if (el && el !== seen) {
        seen = el;
        // To the middle, unless it is well clear of the player and the top.
        const b = el.getBoundingClientRect();
        if (above || b.top / zoom < 80 || b.bottom / zoom > H - 200) el.scrollIntoView({ block: "center" });
      }
      const w = m.offsetWidth, h = m.offsetHeight;
      const rect = el?.getBoundingClientRect();
      const r = rect && zoom !== 1 ? new DOMRect(rect.x / zoom, rect.y / zoom, rect.width / zoom, rect.height / zoom) : rect;
      const shown = r && r.width > 0 && r.bottom > 0 && r.top < H;
      const clampX = (x: number) => Math.max(gap, Math.min(W - w - gap, x)), clampY = (y: number) => Math.max(gap, Math.min(H - h - gap, y));
      let x = W - w - 24, y = H - h - 24;
      if (shown && question) {
        x = clampX(r.left + (r.width - w) / 2); y = clampY(r.bottom + gap);
      } else if (shown) {
        // Keep the final choice next to the switch, clear of the link names.
        const left = clampX(last ? r.right - w : r.left);
        if (above && r.top - gap - h > 0) { x = clampX(r.right - w); y = r.top - gap - h; }
        else if (r.right < 260 && r.right + gap + w < W) { x = r.right + gap; y = clampY(r.top); }
        else if (r.bottom + gap + h < H) { x = left; y = r.bottom + gap; }
        else if (r.top - gap - h > 0) { x = left; y = r.top - gap - h; }
        else { x = clampX(r.right - w - gap); y = clampY(r.top + gap); }
      }
      const key = [x, y, r?.x, r?.y, r?.width, r?.height, shown].map((n) => (typeof n === "number" ? Math.round(n) : n)).join();
      if (key === was) return;
      was = key;
      setAt({ x: Math.round(x), y: Math.round(y), ring: shown && !question ? r : null, radius: el ? parseFloat(getComputedStyle(el).borderRadius) || 4 : 0 });
    };
    place();
    return () => cancelAnimationFrame(raf);
  }, [target, question, above, last]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === "Escape" && !document.querySelector(".menu, .modal, .pop")) end(); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
  const ring = at?.ring;
  return html`${ring && html`<div class="mark-ring" style=${{ left: `${ring.x - 4}px`, top: `${ring.y - 4}px`, width: `${ring.width + 8}px`, height: `${ring.height + 8}px`, borderRadius: `${at.radius + 4}px` }}></div>`}
    <div class="mark" ref=${box} role="dialog" aria-label=${last ? tr("新手引导，最后一步") : tr("新手引导")} style=${at ? { left: `${at.x}px`, top: `${at.y}px` } : { visibility: "hidden" }}>${children}</div>`;
}

/** The transcription the library has, and its model's download, one click away. */
function SetupASR() {
  const [s, setS] = useState<PublicSettings | null>(null);
  const [engine, setEngine] = useState<SpeechModels | null>(null);
  useEffect(() => {
    const load = () => { Library.settings().then(setS).catch(() => {}); Library.speechModels().then(setEngine).catch(() => {}); };
    load();
    const off = events.speechDownload.on((d) => {
      if (d.state === "done") load();
      else setEngine((e) => e && { ...e, models: e.models.map((m) => (m.id === d.id || m.download.id === d.id ? { ...m, download: d } : m)) });
    });
    // A choice made in the page below shows here too.
    const iv = setInterval(load, 2000);
    return () => { off(); clearInterval(iv); };
  }, []);
  if (!s?.asr.provider || !engine) return html`<b>${tr("选择转写服务")}</b>`;
  if (s.asr.reach.where === "invalid") return html`<${Signal} tone="error" text=${tr("地址无效")} />`;
  if (s.asr.provider !== "builtin") return html`<${Signal} tone=${reachTone(s.asr.reach)} text=${s.asr.provider === "omlx" && reachTone(s.asr.reach) === "good" ? tr("将使用本机的 oMLX 转写") : tr("转写服务已设置")} />`;
  if (!engine.available) return html`<b>${tr("选择转写服务")}</b>`;
  const m = engine.models.find(x => x.id === s.asr.model || x.name.toLowerCase() === (s.asr.model || engine.default).toLowerCase());
  if (!m || m.present) return html`<${Signal} tone="good" text=${tr("内置转写已就绪")} />${m && html`<div class="dim trim" title=${m.id}>${builtinModelLabel(m.id)}</div>`}`;
  const pack = m.name === "TinyASR" ? engine.packs.find(x => x.id === engine.suggested) : undefined;
  if (m.name === "TinyASR" && !pack) return html`<b>${tr("请选择语言包")}</b>`;
  const d = m.download;
  return html`<b>${tr("内置转写需要下载模型")}</b><div class="dim">${builtinModelLabel(m.id)}${pack && " · " + pack.label}</div>
    ${d.state === "downloading" ? html`<div class="mark-load"><span class="bar" role="progressbar" aria-valuenow=${pct(d.fraction)} aria-valuemin="0" aria-valuemax="100"><i style=${{ width: `${pct(d.fraction)}%` }}></i></span><span class="dim">${d.fraction > 0 ? `${pct(d.fraction)}%` : tr("连接中")}</span></div>`
      : html`<button class="btn sm mark-do" data-tone=${d.state === "failed" ? "error" : undefined} onClick=${() => Library.downloadSpeechModel(pack?.name || m.name).catch(fail)}>
          <${Icon} of=${d.state === "failed" ? I.error : I.download} />${d.state === "failed" ? tr("下载失败，重试") : tr`下载 · ${Math.round(m.size / 1e6)} MB`}</button>`}`;
}

/** The AI service, naming one that already runs here. */
function SetupLLM() {
  const [found, setFound] = useState<Found[]>([]);
  const [names, setNames] = useState<Record<string, string>>({});
  const [configured, setConfigured] = useState<"none" | "review" | "local" | "remote">("none");
  useEffect(() => {
    Library.providers().then((ps) => setNames(Object.fromEntries(ps.filter((p) => p.chat).map((p) => [p.id, p.name])))).catch(() => {});
    Library.detectServices().then(setFound).catch(() => {});
    const look = () => Library.settings().then((s) => {
      const model = s.llms.find(v => v.id === s.llm_uses.notes) || s.llms[0];
      setConfigured(!model ? "none" : !model.consent ? "review" : reachTone(model.reach) === "good" ? "local" : "remote");
    }).catch(() => {});
    look();
    const iv = setInterval(look, 1500);
    return () => clearInterval(iv);
  }, []);
  if (configured === "local" || configured === "remote") return html`<${Signal} tone=${configured === "local" ? "good" : "info"} text=${tr("实时总结和纪要将使用同一个模型")} />`;
  if (configured === "review") return html`<${Signal} tone="info" text=${tr("确认原文发送给哪个模型")} />`;
  const up = found.filter((f) => f.up && names[f.provider] && (f.provider === "claude-cli" || f.models.chat.length > 0)).slice(0, 2);
  return html`<b>${up.length ? tr`可用服务 · ${listed(up.map((f) => names[f.provider]!))}` : tr("选择纪要模型")}</b>`;
}

/** Where the AI is needed and none is chosen: the way to choose one. */
export function NoLLM() {
  return html`<div class="empty sm"><${Signal} tone="info" text=${tr("未设置大模型")} /><button class="btn" onClick=${() => nav("#/settings?tab=models", { root: true })}>${tr("前往设置")}</button></div>`;
}

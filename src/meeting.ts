import { html } from "htm/preact";
import { memo } from "preact/compat";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { Library, type LiveDocument, type LiveLine, type LivePoint, type LivePreview } from "./mygo";
import { live, LiveCard } from "./record";
import { tr } from "./i18n";
import { back, clock, fail, marked, nav, onMac, useDismiss } from "./ui";
import { builtinModelLabel, reachTone, toneIcon } from "./service";
import { I, Icon } from "./icons";
import { isMagpie, Logo } from "./logos";
import { Avatar } from "./avatar";
import { SpeakerTracks } from "./tracks";
import { TopicTree, samePoint, through, type Jump } from "./topics";

const speaker = (l: LiveLine) => l.name || (l.speaker < 0 ? tr("未识别") : tr`说话人${l.speaker + 1}`);
const emptyLines: LiveLine[] = [];

// Merge consecutive lines with the same attribution. Unknown passages stay
// anonymous even between two turns from the same speaker. Keep the spans
// so a point can still take us to one exact sentence inside a paragraph.
function paragraphs(lines: LiveLine[]) {
  const blocks: LiveLine[][] = [];
  let size = 0, prev: LiveLine | undefined;
  for (const line of lines) {
    if (!prev || line.speaker !== prev.speaker || line.name !== prev.name || line.index !== prev.index + 1 ||
      line.start - prev.end > 5 || size >= 180) {
      blocks.push([]); size = 0;
    }
    blocks[blocks.length - 1]!.push(line);
    size += line.text.length;
    prev = line;
  }
  return blocks;
}

function matches(text: string, term: string) {
  if (!term) return text;
  const lower = text.toLowerCase(), ranges: number[][] = [];
  for (let at = lower.indexOf(term); at >= 0; at = lower.indexOf(term, at + term.length)) ranges.push([at, at + term.length]);
  return marked(text, ranges);
}

const Transcript = memo(function Transcript({ lines, selected, term }: { lines: LiveLine[]; selected: LivePoint | null; term: string }) {
  return html`${paragraphs(lines).map(block => {
    const first = block[0]!;
    return html`<article class="turn" key=${first.index}>
      ${first.speaker < 0 && !first.name ? html`<span class="turn-icon"><${Icon} of=${I.user} /></span>`
        : html`<${Avatar} name=${speaker(first)} size=${24} />`}
      <div class="turn-content">
        <div class="turn-author"><b>${speaker(first)}</b><time>${clock(first.start)}</time></div>
        <p class="selectable">${block.map((l, i) => {
          const hit = selected && l.index >= selected.index && l.index <= through(selected);
          const offset = hit && selected.index === through(selected) ? l.text.indexOf(selected.text) : -1;
          return html`${i && /^[a-zA-Z0-9]/.test(l.text) ? " " : ""}<span key=${l.index} data-turn=${l.index}
            class=${hit && offset < 0 ? "selected" : ""}>${offset >= 0 && selected
              ? marked(l.text, [[offset, offset + selected.text.length]], "selected") : matches(l.text, term)}</span>`;
        })}</p>
      </div>
    </article>`;
  })}`;
});

function StreamStatus({ state, system, model, paused, notice }: { notice: string; state: string; system: boolean; model: string; paused: boolean }) {
  const setup = state === "missing" || state === "system_unavailable";
  const message = state === "failed" ? tr("实时转写中断，录音不受影响") : state === "system_unavailable" ? tr("系统转写不可用")
    : state === "missing" ? notice || tr("尚未下载转写模型") : state === "changed" ? tr("已切换服务，实时转写已停止")
    : state === "connecting" ? tr("连接中") : system ? tr("系统转写") : tr("本机转写");
  const issue = setup || state === "failed" || state === "changed";
  const tone = state === "connecting" || state === "changed" ? "info" : issue ? "error" : "good";
  return html`<div class=${issue ? "stream-error" : "stream-source"} data-tone=${tone} role="status">
    <${Icon} of=${state === "connecting" ? I.loader : toneIcon[tone]} spin=${state === "connecting"} />${!system && state === "listening" && model ? html`<span class="trim" title=${model}>${message} · ${builtinModelLabel(model)}</span>` : message}
    ${setup && html`<button class="btn sm" onClick=${() => nav("#/settings?tab=models")}>${tr("前往设置")}</button>`}
    ${!paused && (setup || state === "failed") && html`<button class="btn sm" onClick=${() => Library.retryLivePreview().catch(fail)}>${tr("重试")}</button>`}
  </div>`;
}

function FindSpeaker({ lines, who, choose, jump }: { lines: LiveLine[]; who: number | null; choose: (id: number | null) => void; jump: Jump }) {
  const [open, show] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useDismiss(ref, () => show(false));
  const names = useMemo(() => new Map(lines.map(l => [l.speaker, speaker(l)])), [lines]);
  if (!names.size && who == null) return null;
  const label = tr("按说话人筛选");
  const select = (id: number | null) => { choose(id); show(false); };
  return html`<div ref=${ref} class="speaker-switch">
    <button class=${who == null ? "ibtn" : "chip on chosen-speaker"} title=${label} aria-label=${label}
      aria-haspopup="dialog" aria-expanded=${String(open)} onClick=${() => show(!open)}>
      <${Icon} of=${I.person} />${who != null && html`<span>${names.get(who) || tr("未识别")}</span>`}
    </button>
    ${open && html`<div class="pop speaker-panel" role="dialog" aria-label=${label}>
      <div class="track-header"><b>${tr("发言时间轴")}</b><span class="grow"></span>
        <button class=${who == null ? "chip on" : "chip"} onClick=${() => select(null)}>${tr("全部")}</button>
      </div>
      <${SpeakerTracks} lines=${lines} name=${speaker} filter=${select} chosen=${who}
        seek=${(line: LiveLine) => { show(false); jump(line); }} />
    </div>`}
  </div>`;
}

// Follow each pane separately. A reader looking back in the transcript can
// still see the map grow. Resizing or switching tabs must also reveal the tail.
function useTail() {
  const ref = useRef<HTMLDivElement>(null);
  const [following, follow] = useState(true);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !following) return;
    const bottom = () => { if (el.clientHeight) el.scrollTop = el.scrollHeight; };
    bottom();
    const observer = new ResizeObserver(bottom);
    observer.observe(el);
    observer.observe(el.firstElementChild!);
    return () => observer.disconnect();
  }, [following]);
  const onScroll = () => {
    const el = ref.current;
    if (el?.clientHeight) follow(el.scrollHeight - el.scrollTop - el.clientHeight < 16);
  };
  return { ref, following, follow, onScroll };
}

function Latest({ run }: { run: () => void }) {
  return html`<button class="btn sm return-live" onClick=${run}><${Icon} of=${I.down} />${tr("回到最新")}</button>`;
}

// Recording only reports the source. The model editor owns consent.
function SummarySource({ doc }: { doc: LiveDocument | null }) {
  if (!doc) return null;
  if (!doc.model) return html`<span class="summary-source" data-tone="good" role="status"><${Icon} of=${I.done} />${tr("本机提取")}</span>`;
  const r = doc.reach;
  const dest = r.where === "here" ? (r.host ? tr`本机接口 · ${r.host}` : tr("本机")) : r.where === "relay" ? tr`经 ${r.host} 上传` : tr`上传到 ${r.host}`;
  const state = doc.waiting ? tr("排队") : doc.updating ? tr("整理中") : doc.failed ? tr("暂用本机提取") : !doc.lines.length ? tr("等待发言")
    : doc.summarized < doc.lines.length ? tr("待更新") : tr("已更新");
  const tone = doc.failed ? "error" : reachTone(r);
  const magpie = isMagpie(r);
  const status = html`<${Icon} of=${doc.updating ? I.loader : toneIcon[tone]} spin=${doc.updating} />`;
  return html`<span class="summary-source" data-tone=${tone} role="status" title=${[doc.model, dest, state].join(" · ")}>
    ${magpie ? html`<${Logo} id="magpie" />` : status}
    <span class="trim">${doc.model}</span>${magpie ? status : "·"}<span>${state}</span></span>`;
}

// This is a second reading of the same evidence, never a separate AI request.
// It does not create tasks, infer owners, or modify the saved notes.
function Highlights({ doc, selected, jump }: { doc: LiveDocument; selected: LivePoint | null; jump: Jump }) {
  const groups: [string, string, typeof I.check][] = [
    ["decision", tr("决定@@导图"), I.done], ["action", tr("待办@@导图"), I.todos],
    ["question", tr("问题@@导图"), I.interrogate], ["", tr("其他要点"), I.note],
  ];
  const points = doc.topics.flatMap(branch => branch.points.map(p => ({ p, title: branch.title })));
  const seen = new Set<string>();
  const rows = points.filter(({ p, title }) => {
    const key = JSON.stringify([title, p.kind, p.text, doc.lines[p.index]?.speaker]);
    if (p.kind === "subject" || seen.has(key)) return false;
    seen.add(key); return true;
  }).sort((a, b) => a.p.index - b.p.index);
  if (!rows.length) return html`<div class="meeting-empty"><${Icon} of=${I.note} />${tr("等待发言")}</div>`;
  return html`<div class="highlights">${groups.map(([kind, label, icon]) => {
    const items = rows.filter(({ p }) => (p.kind || "") === kind);
    if (!items.length) return null;
    return html`<section key=${kind}>
      <h3><${Icon} of=${icon} />${label}<span class="count">${items.length}</span></h3>
      ${items.map(({ p, title }) => {
        const line = doc.lines[p.index];
        return html`<button class=${"highlight-point" + (samePoint(p, selected) ? " selected" : "")} onClick=${() => jump(p)}>
          <span>${p.label && html`<b class="point-kind">${p.label}</b>`}${p.text}</span>
          <span class="point-by">${line && html`<span>${speaker(line)}</span>`}<span>${title}</span><time>${clock(p.start)}</time></span>
        </button>`;
      })}
    </section>`;
  })}</div>`;
}

const MapContent = memo(function MapContent({ doc, paused, selected, jump, summary }: {
  doc: LiveDocument | null; paused: boolean; selected: LivePoint | null; jump: Jump; summary: boolean;
}) {
  const topics = doc?.topics || [];
  if (summary && doc && topics.length) return html`<${Highlights} doc=${doc} selected=${selected} jump=${jump} />`;
  const source = (p: LivePoint) => {
    const l = doc?.lines?.[p.index];
    const quote = doc?.lines?.slice(p.index, through(p) + 1).map(row => row.text).join(" ");
    return l ? `${speaker(l)}  ${clock(l.start)}\n${quote}` : clock(p.start);
  };
  return topics.length ? html`<${TopicTree} topics=${topics} selected=${selected} live=${!paused} jump=${jump} source=${source} />`
    : html`<div class="meeting-empty"><${Icon} of=${I.branches} />${tr("等待首个议题")}</div>`;
});

// While typing, an incoming speaker name or transcript must
// not overwrite text being composed with an input method.
function RecordingTitle({ doc }: { doc: LiveDocument }) {
  const [value, set] = useState(doc.title);
  useEffect(() => { set(doc.title); }, [doc.title]);
  const commit = async () => {
    const title = value.trim();
    set(title);
    if (title === doc.title) return;
    try { await Library.renameLive(doc.session, title); } catch (e) { set(doc.title); fail(e); }
  };
  return html`<input class="live-name" placeholder=${tr("新录音")} aria-label=${tr("录音标题")} maxlength="160"
    value=${value} onInput=${(e: Event) => set((e.target as HTMLInputElement).value)} onBlur=${commit}
    onKeyDown=${(e: KeyboardEvent) => {
      if (e.isComposing) return;
      const input = e.currentTarget as HTMLInputElement;
      if (e.key === "Enter") input.blur();
      if (e.key === "Escape") { e.stopPropagation(); set(doc.title); requestAnimationFrame(() => input.blur()); }
    }} />`;
}

// Receive only caption changes here. Input levels and the clock redraw just
// the bottom controls, even in a meeting with thousands of sentences.
const Reading = memo(function Reading({ session, revision, pending, draft, state, system, builtin_model, pack_notice, paused }: LivePreview & { paused: boolean }) {
  const [doc, setDoc] = useState<LiveDocument | null>(null);
  const [map, showMap] = useState(false);
  const [summary, summarize] = useState(false);
  const [wide, expand] = useState(false);
  const [point, mark] = useState<LivePoint | null>(null);
  const at = point?.index ?? -1;
  const [finding, find] = useState(false), [query, search] = useState("");
  const [who, choose] = useState<number | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const turns = useTail(), graph = useTail();
  const lines = doc?.lines || emptyLines, interim = draft || pending;
  const term = query.trim().toLowerCase(), filtered = !!term || who != null;
  const visible = useMemo(() => filtered ? lines.filter(l => (who == null || who === l.speaker) && l.text.toLowerCase().includes(term)) : lines, [lines, term, who]);
  useEffect(() => {
    let current = true;
    Library.liveDocument(session).then(d => { if (current && d.session === session) setDoc(d); }).catch(fail);
    return () => { current = false; };
  }, [session, revision]);
  const latest = () => { turns.follow(true); mark(null); };
  const dismiss = () => { find(false); search(""); latest(); };
  const openFind = () => { find(true); showMap(false); expand(false); requestAnimationFrame(() => input.current?.select()); };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.defaultPrevented || document.querySelector(".modal-bg,.menu-layer,.speaker-panel")) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") { e.preventDefault(); openFind(); }
      if (!e.isComposing && e.key === "Escape") {
        if (wide) expand(false);
        else if (finding) dismiss();
        else if (who != null) choose(null);
        else if (at >= 0) latest();
      }
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [wide, finding, who, at]);
  const jump = useCallback((item: LivePoint) => {
    find(false); search(""); choose(null); expand(false); showMap(false);
    turns.follow(false); mark(item);
    requestAnimationFrame(() => {
      const pane = turns.ref.current, to = pane?.querySelector<HTMLElement>(`[data-turn="${item.index}"]`);
      if (!pane || !to) return;
      const box = to.getBoundingClientRect();
      pane.scrollTop += box.top - pane.getBoundingClientRect().top - (pane.clientHeight - box.height) / 2;
    });
  }, []);
  const findLabel = onMac ? tr("在原文中查找（⌘F）") : tr("在原文中查找（Ctrl+F）");
  const focusLabel = wide ? tr("还原布局") : summary ? tr("展开要点") : tr("展开导图");
  const setView = (points: boolean) => {
    showMap(true); summarize(points);
    graph.follow(!points);
    if (points && graph.ref.current) graph.ref.current.scrollTop = 0;
  };
  const available = state === "listening" || state === "connecting";
  const status = html`<${StreamStatus} notice=${pack_notice} state=${state} system=${system} model=${builtin_model} paused=${paused} />`;
  return html`<div class=${"meeting-body" + (map ? " showing-map" : "") + (wide ? " map-only" : "")}>
    <nav class="meeting-tabs">
      <button class="ibtn" aria-label=${tr("返回")} onClick=${back}><${Icon} of=${I.back} /></button>
      <button class=${map ? "chip" : "chip on"} onClick=${() => showMap(false)}>${tr("原文")}</button>
      <button class=${map && !summary ? "chip on" : "chip"} onClick=${() => setView(false)}>${tr("思维导图")}</button>
      <button class=${map && summary ? "chip on" : "chip"} onClick=${() => setView(true)}>${tr("要点")}</button>
    </nav>
    <section class="turn-column" aria-label=${tr("实时转写")}>
      <div class="meeting-title">
        <button class="ibtn meeting-back" title=${tr("返回")} aria-label=${tr("返回")} onClick=${back}><${Icon} of=${I.back} /></button>
        ${doc && html`<${RecordingTitle} doc=${doc} />`}
      </div>
      <header class="meeting-heading">
        ${finding ? html`<div class="meeting-find"><${Icon} of=${I.search} />
          <input ref=${input} aria-label=${tr("在原文中查找")} placeholder=${tr("在原文中查找")} value=${query}
            onInput=${(e: Event) => { search((e.target as HTMLInputElement).value); latest(); }} />
          ${term && html`<span class="dim">${visible.length}</span>`}
          <button class="ibtn" aria-label=${tr("关闭查找")} onClick=${dismiss}><${Icon} of=${I.close} /></button></div>`
          : html`${available && who == null && status}<span class="grow"></span>`}
        <${FindSpeaker} lines=${lines} who=${who} jump=${jump} choose=${(id: number | null) => { choose(id); latest(); }} />
        ${!finding && html`<button class="ibtn" aria-label=${findLabel} title=${findLabel} onClick=${openFind}><${Icon} of=${I.search} /></button>`}
      </header>
      ${!available && status}
      ${available && pack_notice && html`<div class="stream-error" role="status">${pack_notice}
        <button class="btn sm" onClick=${() => nav("#/settings?tab=models")}>${tr("模型")}</button></div>`}
      <div class="meeting-scroll" ref=${turns.ref} onScroll=${at < 0 ? turns.onScroll : undefined}>
        <div class="turn-flow">
          <${Transcript} lines=${visible} term=${term} selected=${point} />
          ${!filtered && interim && html`<article class="turn draft"><span class="turn-icon"><${Icon} of=${I.voices} /></span>
            <div class="turn-content"><div class="turn-author">${paused ? tr("已暂停") : tr("转写中")}</div>
              <p class="selectable" aria-live="polite">${interim}</p></div></article>`}
          ${!visible.length && (filtered || !interim) && html`<div class="meeting-empty"><${Icon} of=${filtered ? I.search : I.voices} />
            ${filtered ? tr("无匹配发言") : paused ? tr("已暂停") : state === "connecting" ? tr("连接中") : tr("等待发言")}</div>`}
        </div>
      </div>
      ${(!turns.following || at >= 0) && html`<${Latest} run=${latest} />`}
    </section>
    <section class=${"map-column" + (summary ? " as-list" : "")}>
      <header class="meeting-heading">
        <h2><${Icon} of=${I.note} />${tr("实时总结")}</h2><span class="grow"></span>
        <${SummarySource} doc=${doc} />
        <div class="map-views">
          <button class="ibtn" aria-label=${tr("思维导图")} title=${tr("思维导图")} aria-pressed=${String(!summary)} onClick=${() => setView(false)}><${Icon} of=${I.branches} /></button>
          <button class="ibtn" aria-label=${tr("要点")} title=${tr("要点")} aria-pressed=${String(summary)} onClick=${() => setView(true)}><${Icon} of=${I.todos} /></button>
        </div>
        <button class="ibtn expand-map" title=${focusLabel} aria-label=${focusLabel} aria-pressed=${String(wide)} onClick=${() => expand(!wide)}>
          <${Icon} of=${wide ? I.shrink : I.expand} /></button>
      </header>
      ${!summary && html`<svg class="map-paper" aria-hidden="true" width="100%" height="100%">
        <defs><pattern id="live-dots" width="20" height="20" patternUnits="userSpaceOnUse"><circle cx="10" cy="10" r="1" fill="currentColor" /></pattern></defs>
        <rect width="100%" height="100%" fill="url(#live-dots)" />
      </svg>`}
      <div class="meeting-scroll" ref=${graph.ref} onScroll=${summary ? undefined : graph.onScroll}>
        <div class="map-flow"><${MapContent} doc=${doc} paused=${paused} selected=${point} jump=${jump} summary=${summary} /></div>
      </div>
      ${!graph.following && !summary && html`<${Latest} run=${() => graph.follow(true)} />`}
    </section>
    <${LiveCard} full />
  </div>`;
});

export function MeetingPage() {
  const s = live.use();
  const wasActive = useRef(false);
  useEffect(() => {
    if (s.recording || s.saving) wasActive.current = true;
    else if (wasActive.current) back();
  }, [s.recording, s.saving]);
  return html`<div class="page meeting-page">
    ${s.preview ? html`<${Reading} key=${s.preview.session} ...${s.preview} paused=${s.paused} />` : html`<${LiveCard} full />`}
  </div>`;
}

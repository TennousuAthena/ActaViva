import { html } from "htm/preact";
import { render } from "preact";
import { lazy, Suspense } from "preact/compat";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { onFileDrop, runtime } from "mygo-runtime";
import {
  Library, events,
  type Brief, type Detail, type DetailLine, type HitLine, type HitRec, type Insight, type Notes, type Ref,
  type SearchResult, type FindResult, type SpeakerInfo, type TodoRow, type Turn, type Topic,
} from "./mygo";
import { I, Icon, type IconType } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { Avatar } from "./avatar";
import {
  back, backLabel, baseKind, clock, confirmBox, notice, ContextHost, Confirm, copyText, debounce, dueLabel, errText, fail, kindList, kindName, listed,
  loadPeople, loadStatus, longDate, marked, md, minutes, Modal, monthOf, nav, onMac, openContext, parseDate, patchStatus, overall, pct, personHash, score, seconds,
  selectionItems, shortDate, soundClass, status as statusStore, takeRestore, Toast, toast, trunc, useDismiss,
  usePeople, useRoute, value, weekday, type Route,
} from "./ui";
import { shouldRefreshStatusNow, showNoAudio } from "./queue_state";
import { PersonPage, reidentify, VoicesPage, watchVoiceJob } from "./voices";
import { NewKindModal } from "./words";
import { Faces, KindBadge, kindIconOf, kindInk, kindOf, loadTags, Tag, tagNames, useTags } from "./looks";
import { AskName, type Editing, ParagraphEditor, saveLines, type Who, whoItems } from "./edit";
import { AddToFolder, folderItems, folderHash, folderLabel, FolderList, leaf, loadFolders, NewFolder, openFolder, parentOf, useFolders } from "./folders";
import { separator, textOf } from "./transcript";
import { loudness, speakerAt, talkWith } from "./talk";
import { LiveCard, RecordButton, watchLive } from "./record";
import { MeetingPage } from "./meeting";
import { TopicTree } from "./topics";
import { SpeakerTracks } from "./tracks";
import appIcon from "../resources/icon.svg";
import { Guide, NoLLM, watchGuide } from "./guide";
import { useUpdateBadge, watchUpdates } from "./updates";
import { builtinModelLabel, Signal } from "./service";
import { tr, UNNAMED } from "./i18n";

// The look follows DESIGN.md: neutral surfaces, one accent, no explanations,
// and the manners of a Mac app: no web view menus, links or history.

const CONCL: Record<string, string> = { meeting: tr("结论"), call: tr("结论"), lecture: tr("要点回顾"), media: tr("要点回顾"), interview: tr("要点回顾"), memo: tr("主要想法") };
const QUEST: Record<string, string> = { meeting: tr("待定问题"), call: tr("待定问题"), interview: tr("待定问题"), lecture: tr("复习题"), media: tr("复习题"), memo: tr("遗留问题") };
const INSIGHT: Record<string, string> = { sprout: tr("发芽"), critique: tr("点评"), interrogate: tr("拷问"), polish: tr("润色") };
// Shown only as tooltips.
const INSIGHT_HINT: Record<string, string> = {
  sprout: tr("关联旧录音，延伸新想法"),
  critique: tr("指出问题与不足"),
  interrogate: tr("提出关键追问"),
  polish: tr("整理为可发布的文稿"),
};
const INSIGHT_ICON: Record<string, IconType> = { sprout: I.sprout, critique: I.critique, interrogate: I.interrogate, polish: I.polish };
/** Whether an AI service is chosen; taken to be until the status is in. */
const useLLM = () => statusStore.use()?.llm?.configured !== false;

/** Describes the next request, not the model that wrote an older answer. */
function TextDestination({ use }: { use: "notes" | "ask" | "insight" }) {
  const target = statusStore.use()?.llm?.destinations[use];
  if (!target || (!target.text && !target.warning)) return null;
  return html`<div class="text-destination" role="status">
    ${target.text && html`<${Signal} tone=${target.local ? "good" : "info"} text=${target.text} />`}
    ${target.warning && html`<${Signal} tone="error" text=${target.warning} />`}
  </div>`;
}

/** What notes write for a to-do that is no one's. */
const NOBODYS = /^(未指定|對方|对方|待定|无|無|不详|不詳|unassigned|unspecified|unknown|tbd|none|n\/a)$/i; // i18n:off
const nobody = (name: string) => !name || UNNAMED.test(name) || name === tr("未识别") || name === "未识别" || name === "未知"; // i18n:off

// MARK: - Shell

const SettingsPage = lazy(() => import("./settings").then(({ SettingsPage }) => ({ default: SettingsPage })));

function App() {
  const route = useRoute();
  const [drag, setDrag] = useState(false);
  useEffect(() => {
    loadStatus();
    loadPeople();
    loadTags();
    loadFolders();
    const later = debounce(() => { loadStatus(); loadFolders(); }, 600);
    const off = events.recordingChanged.on((c) => {
      const immediate = shouldRefreshStatusNow(statusStore.get(), c);
      patchStatus(c);
      if (immediate) {
        loadStatus();
        loadFolders();
      } else {
        later();
      }
    });
    const offLibrary = events.libraryChanged.on(debounce(() => { loadFolders(); loadTags(); }, 100));
    const offPeople = events.peopleChanged.on(debounce(loadPeople, 200));
    const offJob = watchVoiceJob();
    const offLive = watchLive();
    const offGuide = watchGuide();
    const offUpdates = watchUpdates();
    const iv = setInterval(loadStatus, 15000);
    const followNav = (r: string) => {
      if (r.includes("focus=search")) {
        nav("#/", { root: true });
        setTimeout(() => document.querySelector<HTMLInputElement>(".search input")?.focus(), 80);
      } else nav(r, { root: true });
    };
    let receivedNav = false;
    const offNav = events.navigate.on((r) => { receivedNav = true; followNav(r); });
    Library.takeNavigation().then((r) => { if (r && !receivedNav) followNav(r); }).catch(fail);
    // A Mac app's right-click: its own menus where it has them, the text
    // field's in text fields, and nothing anywhere else.
    const ctx = (e: MouseEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input, textarea, [contenteditable='true']")) return;
      e.preventDefault();
      const sel = getSelection()?.toString().trim();
      if (sel && t.closest(".selectable")) openContext(e, selectionItems(sel));
    };
    // Citations are moments to go to, not links.
    const click = (e: MouseEvent) => {
      const el = (e.target as HTMLElement).closest<HTMLElement>("[data-go]");
      if (el?.dataset.go) { e.preventDefault(); nav(el.dataset.go); }
    };
    const key = (e: KeyboardEvent) => {
      if (!onMac && e.ctrlKey && e.key.toLowerCase() === "q") { e.preventDefault(); Library.quit().catch(fail); return; }
      const el = (e.target as HTMLElement).closest?.<HTMLElement>("[data-go]");
      if (el?.dataset.go && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); nav(el.dataset.go); }
    };
    document.addEventListener("contextmenu", ctx);
    document.addEventListener("click", click);
    document.addEventListener("keydown", key);
    return () => {
      off(); offLibrary(); offPeople(); offJob(); offLive(); offGuide(); offUpdates(); offNav(); clearInterval(iv);
      document.removeEventListener("contextmenu", ctx);
      document.removeEventListener("click", click);
      document.removeEventListener("keydown", key);
    };
  }, []);
  useEffect(() => {
    let depth = 0;
    const has = (e: DragEvent) => [...(e.dataTransfer?.types || [])].includes("Files");
    const enter = (e: DragEvent) => { if (has(e)) { depth++; setDrag(true); } };
    const leave = () => { depth = Math.max(0, depth - 1); if (!depth) setDrag(false); };
    const over = (e: DragEvent) => { if (has(e)) e.preventDefault(); };
    const drop = (e: DragEvent) => { e.preventDefault(); depth = 0; setDrag(false); };
    addEventListener("dragenter", enter); addEventListener("dragleave", leave); addEventListener("dragover", over); addEventListener("drop", drop);
    const off = onFileDrop(async ({ paths }) => {
      depth = 0;
      setDrag(false);
      if (!paths.length) return;
      try { afterImport(await Library.import(paths, openFolder()), true); } catch (e) { fail(e); }
    });
    return () => { off(); removeEventListener("dragenter", enter); removeEventListener("dragleave", leave); removeEventListener("dragover", over); removeEventListener("drop", drop); };
  }, []);
  const main = useRef<HTMLElement>(null);
  // A new page starts at the top; going back puts the page where it was,
  // once its rows are in.
  useEffect(() => {
    const m = main.current;
    if (!m) return;
    const to = takeRestore();
    if (to == null) { m.scrollTo(0, 0); return; }
    let tries = 0;
    const put = () => {
      m.scrollTo(0, to);
      if (Math.abs(m.scrollTop - to) > 4 && tries++ < 20) setTimeout(put, 50);
    };
    put();
  }, [route.raw.split("?")[0], route.page, route.id, route.name, route.params.tab]);
  const pages: Record<string, () => unknown> = {
    live: () => html`<${MeetingPage} />`,
    library: () => html`<${LibraryPage} route=${route} />`,
    rec: () => html`<${RecordingPage} key=${route.id} id=${route.id!} t=${route.t} raw=${route.raw} />`,
    search: () => html`<${SearchPage} key=${route.params.q} q=${route.params.q || ""} />`,
    ask: () => html`<${AskPage} />`,
    todos: () => html`<${TodosPage} />`,
    voices: () => html`<${VoicesPage} />`,
    person: () => html`<${PersonPage} key=${route.name} name=${route.name!} />`,
    settings: () => html`<${Suspense} fallback=${html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`}><${SettingsPage} tab=${route.params.tab || "general"} /></${Suspense}>`,
  };
  return html`<div class="shell">
    <${Side} route=${route} />
    <main class="main" ref=${main}><div class="dragbar"></div><div class="content">${(pages[route.page] || pages.library!)()}</div></main>
    ${drag && html`<div class="drop"><div class="drop-in"><${Icon} of=${I.inbox} />${tr("松开以导入")}</div></div>`}
    <${Guide} hash=${route.raw} />
    <${Toast} /><${Confirm} /><${ContextHost} />
  </div>`;
}

/**
 * Says what an import did. Files already in the library aren't added again:
 * one such file opens; new ones are shown in the library (toLibrary).
 */
function afterImport(r: { ids: string[]; new: number; refused: number; problems?: string[] }, toLibrary: boolean) {
  if (!r.ids.length) return;
  if (r.problems?.length) notice(tr`导入失败 · ${r.problems.length} 个文件`, r.problems.join("\n"));
  const known = r.ids.length - r.new;
  if (!r.new) {
    toast(known > 1 ? tr`均已在录音库中 · ${known} 条` : tr("已在录音库中"));
    if (known === 1) nav("#/r/" + r.ids[0]);
    return;
  }
  toast(tr`已导入 ${r.new} 个文件${known ? tr` · ${known} 个已存在` : ""}${r.refused ? tr` · ${r.refused} 个需要安装 FFmpeg` : ""}`);
  if (toLibrary && !/^#?\/?(\?|$)/.test(location.hash)) nav("#/", { root: true });
}

function Side({ route }: { route: Route }) {
  const hasUpdate = useUpdateBadge();
  const status = statusStore.use();
  const active = route.page === "rec" || route.page === "search" ? "library" : route.page === "person" ? "voices" : route.page;
  const q = status?.queue || [];
  const running = q.filter((x) => x.status === "processing");
  const waiting = q.length - running.length;
  const owner = status?.owner || tr("我");
  const items: [string, string, IconType, string, number][] = [
    ["library", "#/", I.playlist, tr("全部录音"), 0], ["ask", "#/ask", I.ask, tr("问答"), 0], ["todos", "#/todos", I.todos, tr("待办"), status?.todos_mine || 0],
    ["voices", "#/voices", I.voices, tr("声纹"), 0], ["settings", hasUpdate ? "#/settings?tab=about" : "#/settings", I.settings, tr("设置"), 0],
  ];
  const folder = route.page === "library" ? route.params.folder || "" : "";
  const meOn = route.page === "person" && route.name === owner;
  const selected = meOn || folder ? "" : active;
  return html`<aside class="side">
    <div class="side-brand"><img src=${appIcon} alt="" width="28" height="28" />ActaViva</div>
    <${RecordButton} folder=${folder} />
    <div class="side-body">
      <nav class="navs">
        ${items.map(([page, href, icon, label, badge]) => html`<button data-page=${page} class=${"nav" + (selected === page ? " on" : "")} aria-current=${selected === page ? "page" : undefined}
          onClick=${() => nav(href, { root: true })}><${Icon} of=${icon} /><span class="grow">${label}</span>${badge ? html`<span class="count">${badge}</span>` : ""}
          ${page === "settings" && hasUpdate && html`<span class="update-dot" role="img" aria-label=${tr("有新版本")}></span>`}</button>`)}
      </nav>
      <${FolderList} on=${folder} />
      <div class="side-foot">
        ${running.slice(0, 2).map((r) => html`<button class="side-job" onClick=${() => nav("#/r/" + r.id)}>
          <span class="side-job-t">${r.title || r.source_name}</span>
          <span class="side-job-s"><span>${r.stage_label || tr("处理中")}</span><b>${pct(overall(r.stage, r.progress))}%</b></span>
          <span class="bar"><i style=${`width:${pct(overall(r.stage, r.progress))}%`}></i></span>
        </button>`)}
        ${waiting > 0 && html`<div class="side-note">${tr`排队 ${waiting} 条`}</div>`}
        ${status && status.asr && !status.asr.up && html`<button class="side-note" data-tone=${status.asr.provider ? "error" : "info"} onClick=${() => nav("#/settings?tab=models", { root: true })}><${Icon} of=${status.asr.provider ? I.error : I.info} />${status.asr.provider ? tr("转写服务未运行") : tr("未设置转写服务")}</button>`}
        ${status && !status.llm?.configured && html`<button class="side-note" data-tone="info" onClick=${() => nav("#/settings?tab=models", { root: true })}><${Icon} of=${I.info} />${tr("未设置大模型")}</button>`}
        ${status && !status.processing && html`<div class="side-note" title=${tr("新录音由其处理")}><${Icon} of=${I.alert} />${tr("另一个「记得」正在处理")}</div>`}
      </div>
    </div>
    <button class=${"me-row" + (meOn ? " on" : "")} onClick=${() => nav(personHash(owner), { root: true })}><${Avatar} name=${owner} size=${32} /><span class="grow">${owner}</span></button>
  </aside>`;
}

// MARK: - Library

function SearchBox({ initial = "" }: { initial?: string }) {
  const [q, setQ] = useState(initial);
  useEffect(() => setQ(initial), [initial]);
  return html`<form class="search" role="search" onSubmit=${(e: Event) => { e.preventDefault(); if (q.trim()) nav(`#/search?q=${encodeURIComponent(q.trim())}`); }}>
    <${Icon} of=${I.search} />
    <input class="input" value=${q} placeholder=${tr("搜索")} aria-label=${tr("搜索")} onInput=${(e: Event) => setQ(value(e))} />
  </form>`;
}

/** What can be done to a recording, from its ⋯ and its right-click menus. */
function recordingItems(r: { id: string; kind: string; status: string; imported?: boolean; silent_sample: boolean; tags: string[]; folder: string }, act: {
  open?: () => void; rename: () => void; setKind: (k: string) => void; newKind: () => void; newTag: () => void; newFolder: () => void; reload?: () => void;
}): MenuItem[] {
  const busy = r.status === "queued" || r.status === "processing";
  const again = (from: "notes" | "transcribe") => reprocess(r.id, from, act.reload);
  const items: MenuItem[] = [];
  if (act.open) items.push({ label: tr("打开"), icon: I.note, run: act.open });
  items.push(
    { label: tr("改名…"), icon: I.rename, run: act.rename },
    { label: tr("类型"), icon: kindIconOf(kindOf(r.kind)?.icon || "folder"), items: [
      ...kindList().map((k) => ({ label: k.name, icon: kindIconOf(k.icon || "folder"), checked: r.kind === k.id, run: () => { if (r.kind !== k.id) act.setKind(k.id); } })),
      { label: tr("新类型…"), icon: I.add, gap: true, run: act.newKind },
    ] },
    { label: tr("标签"), icon: I.tag, items: [
      ...allTags().map((t) => ({ label: t, checked: r.tags.includes(t), run: () => setTagsOf(r.id, r.tags.includes(t) ? r.tags.filter((x) => x !== t) : [...r.tags, t], act.reload) })),
      { label: tr("新标签…"), icon: I.add, gap: allTags().length > 0, run: act.newTag },
    ] },
    { label: tr("文件夹"), icon: I.folder, items: folderItems([r.id], r.folder, act.newFolder, act.reload) },
    { label: tr("重新处理"), icon: I.redo, disabled: busy, items: [
      { label: tr("重新生成纪要"), run: () => again("notes") },
      ...(r.imported || r.silent_sample ? [] : [{ label: tr("重新转写"), run: () => again("transcribe") }]),
      ...(r.silent_sample ? [] : [{ label: tr("重新识别说话人"), icon: I.scan, run: () => reidentify([r.id]) }]),
    ] },
    { label: tr("导出"), icon: I.export, disabled: busy, items: [
      { label: tr("复制纪要"), icon: I.copy, run: () => { Library.copyNotes(r.id).then(() => toast(tr("已复制")), fail); } },
      { label: tr("存储为 Markdown…"), icon: I.note, run: async () => { try { const p = await Library.saveMarkdown(r.id); if (p) toast(tr("已保存：") + p); } catch (e) { fail(e); } } },
    ] },
    { label: tr("显示原文件"), icon: I.folder, run: () => { Library.reveal(r.id).catch(fail); } },
    { label: tr("删除…"), icon: I.trash, gap: true, run: async () => {
      try { if (await Library.delete(r.id)) { toast(tr("已删除")); if (location.hash.startsWith("#/r/" + r.id)) back(); else act.reload?.(); } } catch (e) { fail(e); }
    } },
  );
  return items;
}

/** Takes back a transcript's last change by hand. */
async function undoEdit(rec: Detail, reload: () => void) {
  try { await Library.undo(rec.id, rec.undoable); toast(tr("已撤销")); } catch (e) { fail(e); }
  reload();
}

/** Ask before replacing notes or the current transcript. */
async function reprocess(id: string, from: "notes" | "transcribe", reload?: () => void) {
  const ok = from === "notes"
    ? await confirmBox(tr("重新生成纪要？"), tr("重新生成"), tr("将替换现有纪要，已完成的待办不受影响"))
    : await confirmBox(tr("重新转写？"), tr("重新转写"), tr("将重新生成原文和纪要，当前版本会保留在历史记录中"), true);
  if (!ok) return;
  try { await Library.reprocess(id, from); toast(from === "notes" ? tr("正在重新生成纪要") : tr("正在重新转写")); reload?.(); } catch (e) { fail(e); }
}

const allTags = tagNames;

async function setTagsOf(id: string, tags: string[], reload?: () => void) {
  try { await Library.setTags(id, tags); await loadTags(); reload?.(); } catch (e) { fail(e); }
}

/** Names a new tag and puts it on the recording. */
function NewTag({ tags, close, done }: { tags: string[]; close: () => void; done: (tags: string[]) => void }) {
  const [v, setV] = useState("");
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => { input.current?.focus(); }, []);
  const tag = v.trim().replace(/^[#＃]+/, "").trim(), remaining = 12 - Array.from(tag).length;
  const add = () => { if (!tag || remaining < 0) return; done(tags.includes(tag) ? tags : [...tags, tag]); close(); };
  return html`<${Modal} title=${tr("新标签")} onClose=${close}>
    <input class="input" ref=${input} placeholder=${tr("项目、课程、客户…")} aria-label=${tr("标签名")} aria-describedby="tag-limit" aria-invalid=${remaining < 0} value=${v} onInput=${(e: Event) => setV(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && add()} />
    <div id="tag-limit" class="dim" aria-live="polite" data-tone=${remaining < 0 ? "error" : undefined}>${remaining < 0 ? tr`最多 12 个字，已超出 ${-remaining} 个` : tr`最多 12 个字，还可输入 ${remaining} 个`}</div>
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!tag || remaining < 0} onClick=${add}>${tr("添加")}</button></div>
  </${Modal}>`;
}

/** Drags a recording to a folder in the sidebar, under a small label. */
function dragRec(e: DragEvent, r: Brief) {
  if (!e.dataTransfer) return;
  e.dataTransfer.setData("text/x-actaviva-rec", r.id);
  e.dataTransfer.effectAllowed = "move";
  const chip = document.createElement("div");
  chip.className = "drag-chip";
  chip.textContent = trunc(r.title || r.source_name, 20);
  document.body.append(chip);
  e.dataTransfer.setDragImage(chip, 12, 16);
  setTimeout(() => chip.remove());
}

async function setKindOf(id: string, k: string, reload?: () => void) {
  try {
    await Library.setKind(id, k);
    toast(tr`已改为「${kindName(k)}」`, { action: { label: tr("重新生成纪要"), fn: async () => { try { await Library.reprocess(id, "notes"); reload?.(); } catch (e) { fail(e); } } } });
    reload?.();
  } catch (e) { fail(e); }
}

function LibraryPage({ route }: { route: Route }) {
  const status = statusStore.use();
  const [all, setAll] = useState<Brief[] | null>(null);
  const [renaming, setRenaming] = useState<Brief | null>(null);
  const [kindFor, setKindFor] = useState<string | null>(null);
  const [tagFor, setTagFor] = useState<Brief | null>(null);
  const [folderFor, setFolderFor] = useState<string[] | null>(null);
  const [adding, setAdding] = useState(false);
  const [tagMenu, setTagMenu] = useState<HTMLElement | null>(null);
  const tags = useTags();
  const kind = route.params.kind || "";
  const person = route.params.person || "";
  const tag = route.params.tag || "";
  const folder = route.params.folder || "";
  const load = useCallback(() => { Library.recordings("", person, tag, folder).then(setAll).catch(fail); }, [person, tag, folder]);
  const recs = useMemo(() => all && (kind ? all.filter((r) => r.kind === kind) : all), [all, kind]);
  useEffect(() => { load(); }, [load, status?.kind_list?.length]);
  useEffect(() => {
    const later = debounce(load, 400);
    return events.recordingChanged.on((c) => {
      setAll((rs) => rs && rs.map((r) => (r.id === c.id && !c.deleted ? { ...r, status: c.status, stage: c.stage, stage_label: c.stage_label, progress: c.progress, title: c.title || r.title } : r)));
      later();
    });
  }, [load]);
  const importFiles = async () => {
    try { afterImport(await Library.chooseAndImport(folder), false); } catch (e) { fail(e); }
  };
  const setFilter = (k: string, v: string) => {
    const p = new URLSearchParams(route.params);
    if (v) p.set(k, v); else p.delete(k);
    p.delete("focus");
    nav("#/?" + p.toString(), { replace: true });
  };
  const groups = useMemo(() => {
    const g: { label: string; items: Brief[] }[] = [];
    for (const r of recs || []) {
      const d = parseDate(r.recorded_at);
      const label = d ? monthOf(d) : tr("日期不详");
      const last = g[g.length - 1];
      if (!last || last.label !== label) g.push({ label, items: [r] });
      else last.items.push(r);
    }
    return g;
  }, [recs]);
  const filtered = !!(kind || person || tag);
  // Only kinds some recording here has, and the one picked.
  const chips = kindList().filter((k) => k.id === kind || all?.some((r) => r.kind === k.id));
  const menu = (r: Brief) => recordingItems(r, {
    open: () => nav("#/r/" + r.id), rename: () => setRenaming(r), setKind: (k) => setKindOf(r.id, k, load), newKind: () => setKindFor(r.id),
    newTag: () => setTagFor(r), newFolder: () => setFolderFor([r.id]), reload: load,
  });
  // An empty library has nothing to search or filter: it says how to bring recordings in.
  const first = recs !== null && !recs.length && !filtered;
  return html`<div class="page">
    <header class=${"head" + (folder ? " in-fold" : "")}><h1 class="trim">${parentOf(folder) && html`<button class="crumb" onClick=${() => nav(folderHash(parentOf(folder)), { root: true })}>${parentOf(folder)}</button><${Icon} of=${I.sub} />`}${folder ? leaf(folder) : tr("全部录音")}</h1><div class="row">
      ${folder && html`<button class="btn" onClick=${() => setAdding(true)}><${Icon} of=${I.newFolder} />${tr("添加录音")}</button>`}
      <button class="btn" onClick=${importFiles}><${Icon} of=${I.add} />${tr("导入")}</button></div></header>
    <${LiveCard} />
    ${!first && html`<${SearchBox} />`}
    ${!first && html`<div class="filters">
      <button class=${"chip" + (!kind ? " on" : "")} onClick=${() => setFilter("kind", "")}>${tr("全部")}</button>
      ${chips.map((k) => html`<button class=${"chip kind-chip" + (kind === k.id ? " on" : "")} style=${`--k-fg:${kindInk(k.color)}`} onClick=${() => setFilter("kind", kind === k.id ? "" : k.id)}>
        <${Icon} of=${kindIconOf(k.icon || "folder")} />${k.name}</button>`)}
      ${(person || tag || tags.length > 0) && html`<span class="filters-gap"></span>`}
      ${tag ? html`<button class="chip on" aria-label=${tr`取消筛选「${tag}」`} onClick=${() => setFilter("tag", "")}><${Icon} of=${I.tag} />${tag}<${Icon} of=${I.close} /></button>`
        : tags.length > 0 && html`<button class="chip" aria-haspopup="menu" aria-expanded=${tagMenu ? "true" : "false"} onClick=${(e: MouseEvent) => setTagMenu(tagMenu ? null : (e.currentTarget as HTMLElement))}>
          <${Icon} of=${I.tag} />${tr("标签")}<${Icon} of=${I.down} /></button>`}
      ${tagMenu && html`<${Menu} anchor=${tagMenu} align="start" onClose=${() => setTagMenu(null)} items=${tags.map((t) => ({ label: t.name, note: String(t.count), icon: I.tag, run: () => setFilter("tag", t.name) }))} />`}
      ${person && html`<button class="chip on" aria-label=${tr`取消筛选「${person}」`} onClick=${() => setFilter("person", "")}>
        <${Avatar} name=${person} size=${20} />${person}<${Icon} of=${I.close} /></button>`}
    </div>`}
    ${recs === null ? html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`
      : !recs.length ? html`<div class="empty">${filtered ? html`<span>${tr("无符合条件的录音")}</span>`
          : folder ? html`<b class="empty-h">${tr("暂无录音")}</b><span>${tr("点按「添加录音」，或将录音拖到侧栏的文件夹")}</span>`
          : html`<b class="empty-h">${tr("暂无录音")}</b><span>${tr("点按「录音」，或将文件拖入窗口")}</span>`}</div>`
      : groups.map((g) => html`<section class="group"><h2 class="month">${g.label}</h2>${g.items.map((r) => html`<${RecItem} r=${r} key=${r.id} menu=${menu} folder=${folder} />`)}</section>`)}
    ${renaming && html`<${RenameRec} title=${renaming.title || renaming.source_name} close=${() => setRenaming(null)}
      apply=${async (t: string) => { try { await Library.rename(renaming.id, t); toast(tr("已重命名")); setRenaming(null); load(); } catch (e) { fail(e); } }} />`}
    ${kindFor && html`<${NewKindModal} close=${() => setKindFor(null)} done=${(k: string) => setKindOf(kindFor, k, load)} />`}
    ${folderFor && html`<${NewFolder} ids=${folderFor} close=${() => setFolderFor(null)} done=${load} />`}
    ${adding && html`<${AddToFolder} folder=${folder} close=${() => setAdding(false)} done=${load} />`}
    ${tagFor && html`<${NewTag} tags=${tagFor.tags} close=${() => setTagFor(null)} done=${(t: string[]) => setTagsOf(tagFor.id, t, load)} />`}
  </div>`;
}

function RenameRec({ title, close, apply }: { title: string; close: () => void; apply: (t: string) => void }) {
  const [v, setV] = useState(title);
  return html`<${Modal} title=${tr("改名")} onClose=${close}>
    <input class="input" autofocus value=${v} aria-label=${tr("录音名")} onInput=${(e: Event) => setV(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && v.trim() && apply(v.trim())} />
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!v.trim() || v.trim() === title} onClick=${() => apply(v.trim())}>${tr("改名")}</button></div>
  </${Modal}>`;
}

function RecItem({ r, menu, folder }: { r: Brief; menu: (r: Brief) => MenuItem[]; folder: string }) {
  const d = parseDate(r.recorded_at);
  const busy = r.status === "queued" || r.status === "processing";
  const open = () => nav("#/r/" + r.id);
  return html`<div class="item" data-rec=${r.id} role="link" tabIndex=${0} draggable onDragStart=${(e: DragEvent) => dragRec(e, r)} onClick=${open} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && open()}
      onContextMenu=${(e: MouseEvent) => openContext(e, menu(r))}>
    <div class="day">${d ? html`<b>${d.getDate()}</b><span>${weekday(d)}</span>` : html`<b>—</b>`}</div>
    <div>
      <div class="item-title">${r.title || r.source_name}</div>
      <div class="item-meta"><${KindBadge} id=${r.kind} />${r.tags.map((t) => html`<${Tag} name=${t} key=${t} />`)}
        ${r.folder && r.folder !== folder && html`<span class="in-folder"><${Icon} of=${I.folder} />${folder ? leaf(r.folder) : folderLabel(r.folder)}</span>`}<span>${minutes(r.duration)}</span>
        ${r.silent_sample && html`<span>${tr("示例录音无声")}</span>`}
        ${r.people.length > 0 && html`<span class="people-line"><${Faces} names=${r.people} max=${4} named /><span class="names">${listed(r.people)}</span></span>`}</div>
      ${r.summary && html`<div class="item-sum">${r.summary}</div>`}
    </div>
    <div class="item-side">
      ${busy && html`<span class="state live" title=${r.error || ""}>${r.status === "processing" && html`<${Icon} of=${I.loader} spin />`}
        ${r.status === "queued" ? (r.error ? tr("等转写") : tr("排队")) : `${r.stage_label || tr("处理中")} ${pct(overall(r.stage, r.progress))}%`}</span>`}
      ${r.status === "failed" && html`<span class="state" data-tone="error"><${Icon} of=${I.error} />${tr("失败")}</span>`}
      ${!busy && r.status !== "failed" && r.notes_status === "failed" && html`<span class="state" data-tone="error"><${Icon} of=${I.error} />${tr("纪要生成失败")}</span>`}
      ${r.todos_open > 0 && html`<span class="state" title=${tr("未完成的待办")}><${Icon} of=${I.todos} />${r.todos_open}</span>`}
    </div>
  </div>`;
}

// MARK: - Recording

type Handle = { tick?: (t: number) => void; reveal?: (t: number) => void };

function RecordingPage({ id, t, raw }: { id: string; t?: number | null; raw: string }) {
  const status = statusStore.use();
  const [rec, setRec] = useState<Detail | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [left, setLeft] = useState("notes");
  const [liveTopics, setLiveTopics] = useState<import("./mygo").LiveBranch[]>([]);
  useEffect(() => {
    let active = true;
    setLiveTopics([]);
    Library.recordingMap(id).then(rows => { if (active) setLiveTopics(rows || []); }).catch(fail);
    return () => { active = false; };
  }, [id]);
  const [busyInsight, setBusyInsight] = useState("");
  const [menuAt, setMenuAt] = useState<HTMLElement | null>(null);
  const [newKind, setNewKind] = useState(false);
  const [newTag, setNewTag] = useState(false);
  const [newFolder, setNewFolder] = useState(false);
  const [folderAt, setFolderAt] = useState<HTMLElement | null>(null);
  const folders = useFolders();
  const [kindAt, setKindAt] = useState<HTMLElement | null>(null);
  const [tagAt, setTagAt] = useState<HTMLElement | null>(null);
  const allTagsNow = useTags();
  const llm = useLLM();
  const audioRef = useRef<HTMLAudioElement>(null);
  const titleRef = useRef<HTMLInputElement>(null);
  const handle = useRef<Handle>({});
  const owner = status?.owner || tr("我");

  const load = useCallback(() => Library.recording(id).then((d) => { setRec(d); setErr(null); }).catch((e) => setErr(errText(e))), [id]);
  useEffect(() => { load(); }, [load]);
  useEffect(() => events.recordingChanged.on((c) => {
    if (c.id !== id) return;
    if (c.deleted) { back(); return; }
    setRec((r) => {
      if (!r) return r;
      if (c.outside || r.export_error !== c.export_error || r.status !== c.status || r.stage !== c.stage || r.notes_status !== c.notes_status || r.title !== c.title) { load(); return r; }
      return { ...r, progress: c.progress, error: c.error };
    });
  }), [id, load]);
  useEffect(() => events.peopleChanged.on(debounce(load, 300)), [load]);

  // until stops playing there (hearing one line of a speaker).
  const stopAt = useRef<(() => void) | null>(null);
  const seek = useCallback((time: number, play = true, until?: number) => {
    const a = audioRef.current;
    if (a && rec?.has_audio) {
      stopAt.current?.();
      a.currentTime = time;
      if (play) playAudio(a);
      if (until != null) {
        // A jump elsewhere (the seek bar, another line) lets it play on.
        const tick = () => { const t = a.currentTime; if (t < time - 1 || t > until + 1) off(); else if (t >= until) { a.pause(); off(); } };
        const off = () => { a.removeEventListener("timeupdate", tick); a.removeEventListener("pause", off); stopAt.current = null; };
        a.addEventListener("timeupdate", tick);
        a.addEventListener("pause", off);
        stopAt.current = off;
      }
    }
    handle.current.reveal?.(time);
  }, [rec?.has_audio]);
  useEffect(() => { if (t != null && rec) setTimeout(() => seek(t), 60); }, [raw, rec?.id]);

  // A citation of this recording plays it here instead of opening it again.
  const onClickCapture = (e: MouseEvent) => {
    const el = (e.target as HTMLElement).closest?.<HTMLElement>("[data-go]");
    const m = el?.dataset.go?.match(/^#\/r\/([^@]+)@(\d+)/);
    if (m && m[1] === id) { e.preventDefault(); e.stopPropagation(); seek(+m[2]!); }
  };
  const makeInsight = async (kind: string) => {
    setLeft("insights");
    setBusyInsight(kind);
    try { await Library.makeInsight(id, kind); await load(); } catch (e) { fail(e); }
    setBusyInsight("");
  };
  const undoFixes = async () => {
    if (!rec) return;
    try { const n = await Library.undoCorrections(rec.auto_fixes); toast(tr`已撤销 ${n} 处`); load(); } catch (e) { fail(e); }
  };

  if (err) return html`<div class="page"><button class="back" onClick=${back}><${Icon} of=${I.back} />${backLabel()}</button><div class="empty">${err}</div></div>`;
  if (!rec) return html`<div class="page"><div class="empty"><${Icon} of=${I.loader} spin /></div></div>`;
  const busy = rec.status === "queued" || rec.status === "processing";
  const imported = rec.stages?.transcribe === "imported";
  const topics = rec.notes?.topics || [];
  const menu = recordingItems({ id, kind: rec.kind, status: rec.status, imported, silent_sample: rec.silent_sample, tags: rec.tags, folder: rec.folder }, {
    rename: () => { titleRef.current?.focus(); titleRef.current?.select(); }, setKind: (k) => setKindOf(id, k, load), newKind: () => setNewKind(true),
    newTag: () => setNewTag(true), newFolder: () => setNewFolder(true), reload: load,
  });
  const locate = () => Library.locateSource(id).then(ok => { if (ok) load(); }).catch(fail);
  if (!busy && !rec.has_audio && !rec.silent_sample) menu.splice(-1, 0, { label: tr("选择原文件…"), icon: I.folder, run: locate });
  if (rec.track_count > 1) menu.splice(-1, 0, {
    label: tr("音轨"), icon: I.play, items: Array.from({ length: rec.track_count }, (_, track) => ({
      label: tr`音轨 ${track + 1}`, checked: track === rec.audio_track, disabled: track === rec.audio_track,
      run: async () => { try { const other = await Library.importTrack(id, track); nav("#/r/" + other); } catch (e) { fail(e); } },
    })),
  });
  const meta = [rec.silent_sample ? tr("示例录音无声") : "", longDate(rec.recorded_at), rec.track_count > 1 ? tr`音轨 ${rec.audio_track + 1} / ${rec.track_count}` : "", minutes(rec.duration), rec.system_asr ? tr("系统转写") : builtinModelLabel(rec.builtin_model), showNoAudio(rec) ? tr("无音频") : ""].filter(Boolean).join(" · ");
  const kindItems: MenuItem[] = [
    ...kindList().map((k) => ({ label: k.name, icon: kindIconOf(k.icon || "folder"), checked: rec.kind === k.id, run: () => { if (rec.kind !== k.id) setKindOf(id, k.id, load); } })),
    { label: tr("新类型…"), icon: I.add, gap: true, run: () => setNewKind(true) },
  ];
  const otherTags = allTagsNow.filter((t) => !rec.tags.includes(t.name));
  const addTag = (e: MouseEvent) => { if (otherTags.length) setTagAt(tagAt ? null : (e.currentTarget as HTMLElement)); else setNewTag(true); };
  // Clicking a button here must not keep focus on it, so Space stays play/pause.
  const keepFocus = (e: MouseEvent) => {
    const el = e.target as Element;
    if (el.closest("button") && !el.closest(".modal, .pop, .menu")) e.preventDefault();
  };
  return html`<div class="page" onClickCapture=${onClickCapture} onMouseDownCapture=${keepFocus}>
    <header class="rec-head intent">
      <button class="back" onClick=${back}><${Icon} of=${I.back} />${backLabel()}</button>
      <div class="title-row">
        <input class="title-edit" ref=${titleRef} value=${rec.title} aria-label=${tr("录音名")} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          onBlur=${async (e: Event) => { const v = value(e).trim(); if (v && v !== rec.title) { try { await Library.rename(id, v); toast(tr("已重命名")); load(); } catch (x) { fail(x); } } }} />
        <button class=${"ibtn reveal" + (menuAt ? " keep" : "")} aria-label=${tr("更多")} aria-haspopup="menu" aria-expanded=${menuAt ? "true" : "false"}
          onClick=${(e: MouseEvent) => setMenuAt(menuAt ? null : (e.currentTarget as HTMLElement))}><${Icon} of=${I.more} /></button>
        ${menuAt && html`<${Menu} anchor=${menuAt} items=${menu} onClose=${() => setMenuAt(null)} />`}
      </div>
      <div class="meta" title=${rec.builtin_model || undefined}>${meta}</div>
      <div class="facets">
        ${kindOf(rec.kind) ? html`<${KindBadge} id=${rec.kind} title=${tr("更改类型")} onClick=${(e: MouseEvent) => setKindAt(kindAt ? null : (e.currentTarget as HTMLElement))} />`
          : html`<button class="badge add" onClick=${(e: MouseEvent) => setKindAt(kindAt ? null : (e.currentTarget as HTMLElement))}><${Icon} of=${I.add} />${tr("类型")}</button>`}
        ${rec.tags.map((t) => html`<${Tag} name=${t} key=${t} remove=${() => setTagsOf(id, rec.tags.filter((x) => x !== t), load)} />`)}
        <button class="badge add" aria-haspopup="menu" onClick=${addTag}><${Icon} of=${I.add} />${tr("标签@@按钮")}</button>
        <button class=${"badge " + (rec.folder ? "pick folder" : "add")} title=${rec.folder ? tr("移动到其他文件夹") : ""} aria-haspopup="menu"
          onClick=${(e: MouseEvent) => { if (folders.length) setFolderAt(folderAt ? null : (e.currentTarget as HTMLElement)); else setNewFolder(true); }}>
          ${rec.folder ? html`<${Icon} of=${I.folder} />${folderLabel(rec.folder)}<${Icon} of=${I.down} />` : html`<${Icon} of=${I.add} />${tr("文件夹")}`}</button>
        ${folderAt && html`<${Menu} anchor=${folderAt} align="start" onClose=${() => setFolderAt(null)} items=${[
          ...(rec.folder ? [{ label: tr`打开「${trunc(leaf(rec.folder), 12)}」`, icon: I.folder, run: () => nav(folderHash(rec.folder)) }] : []),
          ...folderItems([id], rec.folder, () => setNewFolder(true), load).map((x, i) => (rec.folder && !i ? { ...x, gap: true } : x)),
        ]} />`}
        ${rec.people.length > 0 && html`<span class="facets-gap"></span>${rec.people.map((n) => html`<button class="who-chip" key=${n} title=${tr`${n} 的声纹页`} onClick=${() => nav(personHash(n))}>
          <${Avatar} name=${n} size=${20} talk />${n}</button>`)}`}
        ${kindAt && html`<${Menu} anchor=${kindAt} align="start" items=${kindItems} onClose=${() => setKindAt(null)} />`}
        ${tagAt && html`<${Menu} anchor=${tagAt} align="start" onClose=${() => setTagAt(null)} items=${[
          ...otherTags.map((t) => ({ label: t.name, icon: I.tag, note: String(t.count), run: () => setTagsOf(id, [...rec.tags, t.name], load) })),
          { label: tr("新标签…"), icon: I.add, gap: true, run: () => setNewTag(true) },
        ]} />`}
      </div>
      ${rec.auto_fixed > 0 && html`<div class="fixed intent"><span>${tr`已按词表更正 ${rec.auto_fixed} 处`}</span>
        <button class="btn sm quiet reveal" onClick=${undoFixes}><${Icon} of=${I.undo} />${tr("撤销")}</button></div>`}
      ${rec.notes_stale && !busy && html`<div class="fixed intent"><span>${tr("原文已修改")}</span>
        ${llm && html`<button class="btn sm quiet" onClick=${() => reprocess(id, "notes", load)}><${Icon} of=${I.redo} />${tr("重新生成纪要")}</button>`}
        ${rec.undoable > 0 && html`<button class="btn sm quiet reveal" onClick=${() => undoEdit(rec, load)}><${Icon} of=${I.undo} />${tr("撤销上次修改")}</button>`}</div>`}
      ${busy && html`<div class="status"><${Icon} of=${I.loader} spin />
        <span>${rec.status === "queued" ? (rec.error || tr("排队")) : rec.stage_label || tr("处理中")}</span>${rec.status === "processing" && html`<b>${pct(overall(rec.stage, rec.progress))}%</b>`}</div>`}
      ${!busy && rec.asr_notice && html`<div class="status" role="status"><span class="grow">${rec.asr_notice}</span>
        <button class="btn sm" onClick=${() => nav("#/settings?tab=models")}>${tr("模型")}</button>
        <button class="btn sm" onClick=${() => reprocess(id, "transcribe", load)}>${tr("重试")}</button></div>`}
      ${rec.export_error && html`<div class="status bad" role="alert"><${Icon} of=${I.error} /><span class="grow">${rec.export_error}</span><button class="btn sm" onClick=${() => Library.retryExport(id).then(load).catch(fail)}>${tr("重试")}</button></div>`}
      ${rec.status === "failed" && html`<div class="status bad" role="alert"><${Icon} of=${I.error} /><span class="grow">${rec.error}</span>${rec.stage === "transcribe" && status?.asr.provider === "builtin" && html`<button class="btn sm" onClick=${() => nav("#/settings?tab=models")}>${tr("模型")}</button>`}${rec.stage === "prepare" && html`<button class="btn sm" onClick=${locate}>${tr("选择原文件…")}</button>`}<button class="btn sm" onClick=${async () => { try { await Library.reprocess(id, rec.stage || "prepare"); load(); } catch (e) { fail(e); } }}>${tr("重试")}</button></div>`}
      ${!busy && rec.status !== "failed" && rec.notes_status === "failed" && html`<div class="status bad" role="alert"><${Icon} of=${I.error} /><span class="grow">${rec.error || tr("纪要生成失败")}</span><button class="btn sm" onClick=${async () => { try { await Library.reprocess(id, "notes"); load(); } catch (e) { fail(e); } }}>${tr("重试")}</button></div>`}
    </header>
    <div class="cols">
      <section>
        <div class="tabs" role="tablist">
          <button class=${"chip" + (left === "notes" ? " on" : "")} role="tab" aria-selected=${left === "notes"} onClick=${() => setLeft("notes")}>${tr("纪要")}</button>
          ${liveTopics.length > 0 && html`<button class=${"chip" + (left === "map" ? " on" : "")} role="tab" aria-selected=${left === "map"} onClick=${() => setLeft("map")}>${tr("思维导图")}</button>`}
          <button class=${"chip" + (left === "insights" ? " on" : "")} role="tab" aria-selected=${left === "insights"} onClick=${() => setLeft("insights")}>${tr("洞察")}${rec.insights.length ? html`<span class="count">${rec.insights.length}</span>` : ""}</button>
          <button class=${"chip" + (left === "ask" ? " on" : "")} role="tab" aria-selected=${left === "ask"} onClick=${() => setLeft("ask")}>${tr("问答")}</button>
        </div>
        ${left === "notes" && html`<${NotesView} rec=${rec} seek=${seek} reload=${load} owner=${owner} />`}
        ${left === "map" && html`
          ${rec.lines.length > 0 && rec.speakers.length > 0 && html`<details class="replay-tracks" open>
            <summary>${tr("发言时间轴")}</summary>
            <${SpeakerTracks} lines=${rec.lines} until=${rec.duration} name=${(line: DetailLine) => line.who || tr("未识别")} seek=${(line: DetailLine) => seek(line.start)} />
          </details>`}
          <${TopicTree} topics=${liveTopics} jump=${(p: { start: number }) => seek(p.start)} />`}
        ${left === "insights" && html`<${Insights} rec=${rec} busy=${busyInsight} make=${makeInsight} reload=${load} />`}
        ${left === "ask" && html`<${AskOne} rec=${rec} />`}
      </section>
      <${Transcript} rec=${rec} seek=${seek} reload=${load} handle=${handle} owner=${owner} />
    </div>
    ${rec.has_audio && html`<${Player} src=${rec.audio_url} duration=${rec.duration} topics=${topics} audioRef=${audioRef} onTick=${(x: number) => handle.current.tick?.(x)}
      recId=${id} lines=${rec.speakers.length ? rec.lines : []} />`}
    ${newKind && html`<${NewKindModal} close=${() => setNewKind(false)} done=${(k: string) => setKindOf(id, k, load)} />`}
    ${newFolder && html`<${NewFolder} ids=${[id]} close=${() => setNewFolder(false)} done=${load} />`}
    ${newTag && html`<${NewTag} tags=${rec.tags} close=${() => setNewTag(false)} done=${(t: string[]) => setTagsOf(id, t, load)} />`}
  </div>`;
}

function T({ t, seek, ghost, play }: { t?: number | null; seek: (t: number) => void; ghost?: boolean; play?: boolean }) {
  if (t == null) return null;
  return html`<button type="button" class=${"t" + (ghost ? " ghost" : "") + (play ? " listen" : "")} title=${play ? tr("播放原话") : undefined}
    onClick=${(e: MouseEvent) => { e.stopPropagation(); seek(t); }}>${play && html`<${Icon} of=${I.play} />`}${clock(t)}</button>`;
}

/** Takes a to-do that wasn't one off the lists; the toast can put it back. */
async function dismissTodo(td: TodoRow, reload: () => void) {
  try {
    await Library.setTodo(td.id, "dismissed");
    reload();
    toast(tr("已移出待办"), { action: { label: tr("撤销"), fn: async () => { try { await Library.setTodo(td.id, td.status); reload(); } catch (e) { fail(e); } } } });
  } catch (e) { fail(e); }
}

function TodoLine({ td, owner, toggle, dismiss, time, open }: { td: TodoRow; owner: string; toggle: (t: TodoRow) => void; dismiss: (t: TodoRow) => void; time?: unknown; open?: () => void }) {
  const done = td.status === "done";
  const due = dueLabel(td.due);
  const items: MenuItem[] = [
    { label: done ? tr("标为未完成") : tr("标为已完成"), icon: done ? I.open : I.done, run: () => toggle(td) },
    ...(open ? [{ label: tr("播放原话"), icon: I.play, run: open }] : []),
    { label: tr("复制"), icon: I.copy, run: () => copyText(td.text) },
    { label: tr("移出待办"), icon: I.no, gap: true, run: () => dismiss(td) },
  ];
  return html`<div class=${"todo" + (done ? " done" : "")} onContextMenu=${(e: MouseEvent) => openContext(e, items)}>
    <button type="button" class=${"check" + (done ? " on" : "")} role="checkbox" aria-checked=${done ? "true" : "false"} aria-label=${td.text} onClick=${() => toggle(td)}>
      <${Icon} of=${done ? I.done : I.open} filled=${done} /></button>
    <div class="todo-main"><span class="txt selectable">${td.text.replace(/[。.]$/, "")}</span><span class="todo-meta">
      ${td.owner && html`<span class=${"owner" + (td.owner === owner ? " me" : "")}><${Faces} names=${td.owner.split(/[、,，/]/).map((x) => x.trim()).filter((x) => x && !NOBODYS.test(x))} max=${3} />${td.owner}</span>`}${due.text && html`<span class="due" title=${due.said ? tr`原话：「${due.said}」` : ""}>${due.text}</span>`}${time}</span></div>
  </div>`;
}

function NotesView({ rec, seek, reload, owner }: { rec: Detail; seek: (t: number) => void; reload: () => void; owner: string }) {
  const n: Notes | null = rec.notes;
  const [fixing, setFixing] = useState("");
  const llm = useLLM();
  if (!n) {
    if (rec.status === "queued" || rec.status === "processing") return html`<div class="empty sm"><${Icon} of=${I.loader} spin /></div>`;
    if (rec.notes_status === "failed") return html`<div class="empty sm"><${Signal} tone="error" text=${tr("纪要生成失败")} /></div>`;
    if (!llm) return html`<${NoLLM} />`;
    return html`<div class="empty sm"><span>${tr("暂无纪要")}</span>
      ${rec.status === "ready" && html`<${TextDestination} use="notes" />`}
      ${rec.status === "ready" && html`<button class="btn" onClick=${async () => { try { await Library.reprocess(rec.id, "notes"); reload(); } catch (e) { fail(e); } }}>${tr("生成纪要@@按钮")}</button>`}</div>`;
  }
  const kind = baseKind(rec.kind) || n.kind || "meeting";
  const toggle = async (todo: TodoRow) => {
    try { await Library.setTodo(todo.id, todo.status === "done" ? "open" : "done"); reload(); } catch (e) { fail(e); }
  };
  const fixTerm = async (term: { name: string; heard: string[] }) => {
    setFixing(term.name);
    let total = 0;
    try {
      for (const h of term.heard) total += (await Library.correct(rec.id, h, term.name, true)).lines;
      toast(tr`已更正 ${total} 处，并加入词表`);
      reload();
    } catch (e) { fail(e); }
    setFixing("");
  };
  return html`<div class="selectable">
    ${n.summary && html`<section class="sec"><p class="summary">${n.summary}</p></section>`}
    ${n.polished && html`<section class="sec"><h2 class="sec-h">${tr("整理稿")}</h2><div class="md" dangerouslySetInnerHTML=${{ __html: md(n.polished) }}></div></section>`}
    ${n.topics?.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("议题")}</h2>
      ${n.topics.map((tp: Topic) => html`<div class="topic">
        <div class="topic-h"><${T} t=${tp.start} seek=${seek} /><span>${tp.title}</span></div>
        ${tp.summary && html`<p class="topic-s">${tp.summary}</p>`}
        ${tp.points?.length > 0 && html`<ul class="points">${tp.points.map((p) => html`<li>${p.text}<${T} t=${p.t} seek=${seek} ghost /></li>`)}</ul>`}
        ${tp.fishbone && html`<div class="fish"><p class="fish-q"><span class="fish-tag">${tr("拆解")}</span>${tp.fishbone.question}</p>
          <ul class="points">${tp.fishbone.branches.map((b) => html`<li><b>${b.label}</b> ${b.detail}<${T} t=${b.t} seek=${seek} ghost /></li>`)}</ul></div>`}
      </div>`)}</section>`}
    ${n.conclusions?.length > 0 && html`<section class="sec"><h2 class="sec-h">${CONCL[kind] || tr("结论")}</h2>
      <ol class="points">${n.conclusions.map((c) => html`<li>${c.text}<${T} t=${c.t} seek=${seek} ghost /></li>`)}</ol></section>`}
    ${rec.todos.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("待办")}</h2>
      ${rec.todos.map((td) => html`<${TodoLine} td=${td} owner=${owner} toggle=${toggle} dismiss=${(t: TodoRow) => dismissTodo(t, reload)} time=${html`<${T} t=${td.t} seek=${seek} ghost play />`}
        open=${td.t != null ? () => seek(td.t!) : undefined} />`)}</section>`}
    ${n.questions?.length > 0 && html`<section class="sec"><h2 class="sec-h">${QUEST[kind] || tr("待定问题")}</h2>
      <ul class="points">${n.questions.map((c) => html`<li>${c.text}<${T} t=${c.t} seek=${seek} ghost /></li>`)}</ul></section>`}
    ${n.terms?.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("术语和人名")}</h2><div class="terms">
      ${n.terms.map((tm) => html`<div class="term intent">
        <b>${tm.name}</b>${tm.heard.length > 0 && html`<span class="term-heard">${tr`误识为 ${listed(tm.heard)}`}</span>`}${tm.note && html`<span class="dim">${tm.note}</span>`}
        ${tm.heard.length > 0 && html`<button class=${"btn sm quiet reveal" + (fixing === tm.name ? " keep" : "")} disabled=${!!fixing} onClick=${() => fixTerm(tm)}>
          ${fixing === tm.name && html`<${Icon} of=${I.loader} spin />`}${tr("更正原文")}</button>`}</div>`)}
    </div></section>`}
  </div>`;
}

function Insights({ rec, busy, make, reload }: { rec: Detail; busy: string; make: (k: string) => void; reload: () => void }) {
  const del = async (i: Insight) => {
    if (!(await confirmBox(tr`删除这条「${INSIGHT[i.kind] || i.kind}」？`, tr("删除"), "", true))) return;
    try { await Library.deleteInsight(i.id); reload(); } catch (e) { fail(e); }
  };
  const copy = (i: Insight) => copyText(i.content.replace(/\[\[cite:[^\]]+\]\]/g, ""));
  // One of a kind is enough unless asked twice: a second click shows the one there is.
  const again = async (k: string, v: string) => {
    const had = rec.insights.find((i) => i.kind === k);
    if (had && !(await confirmBox(tr`再生成一份「${v}」？`, tr("生成"), tr("已有一份")))) {
      document.getElementById("insight-" + had.id)?.scrollIntoView({ behavior: "smooth", block: "start" });
      return;
    }
    make(k);
  };
  const llm = useLLM();
  if (!llm && !rec.insights.length) return html`<${NoLLM} />`;
  return html`<div>
    <div class="make">${Object.entries(INSIGHT).map(([k, v]) => html`<button class="btn sm" disabled=${!!busy || !llm || !rec.lines.length} title=${INSIGHT_HINT[k]} onClick=${() => again(k, v)}>
      <${Icon} of=${busy === k ? I.loader : INSIGHT_ICON[k]!} spin=${busy === k} />${v}</button>`)}</div>
    ${llm && html`<${TextDestination} use="insight" />`}
    ${rec.insights.map((i) => html`<article class="insight intent" id=${"insight-" + i.id} onContextMenu=${(e: MouseEvent) => {
        const sel = getSelection()?.toString().trim();
        openContext(e, sel ? selectionItems(sel) : [{ label: tr("复制全文"), icon: I.copy, run: () => copy(i) }, { label: tr("删除…"), icon: I.trash, gap: true, run: () => del(i) }]);
      }}>
      <div class="insight-h"><h2>${INSIGHT[i.kind] || i.kind}</h2><span class="dim">${shortDate(i.created_at)} ${(i.created_at || "").slice(11, 16)}</span><span class="grow"></span>
        <button class="ibtn reveal" aria-label=${tr("复制")} title=${tr("复制")} onClick=${() => copy(i)}><${Icon} of=${I.copy} /></button>
        <button class="ibtn reveal" aria-label=${tr("删除")} title=${tr("删除")} onClick=${() => del(i)}><${Icon} of=${I.trash} /></button></div>
      <div class="md selectable" dangerouslySetInnerHTML=${{ __html: md(i.content, i.refs, rec.id) }}></div>
    </article>`)}
  </div>`;
}

type Msg = { role: "user" | "ai"; text: string; refs?: Record<string, Ref>; recs?: { id: string; title: string; recorded_at: string; why: string }[] };

function Composer({ value: v, set, busy, send, placeholder }: { value: string; set: (s: string) => void; busy: boolean; send: () => void; placeholder: string }) {
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(160, Math.max(32, el.scrollHeight))}px`;
  }, [v]);
  return html`<form class="composer" onSubmit=${(e: Event) => { e.preventDefault(); send(); }}>
    <textarea ref=${box} rows="1" placeholder=${placeholder} value=${v} onInput=${(e: Event) => set((e.target as HTMLTextAreaElement).value)}
      onKeyDown=${(e: KeyboardEvent) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(); } }}></textarea>
    <button class="send" aria-label=${tr("发送")} disabled=${busy || !v.trim()}><${Icon} of=${I.send} /></button>
  </form><${TextDestination} use="ask" />`;
}

// Conversations stay while the window is open: going to a cited recording
// and back keeps them.
const askOne = new Map<string, Msg[]>();

function AskOne({ rec }: { rec: Detail }) {
  const [msgs, setMsgsState] = useState<Msg[]>(askOne.get(rec.id) || []);
  const setMsgs = (f: (m: Msg[]) => Msg[]) => setMsgsState((m) => { const n = f(m); askOne.set(rec.id, n); return n; });
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const ask = async (question?: string) => {
    const text = (question || q).trim();
    if (!text || busy) return;
    const history: Turn[] = msgs.map((m) => ({ role: m.role, text: m.text }));
    setMsgs((m) => [...m, { role: "user", text }]);
    setQ("");
    setBusy(true);
    try {
      const r = await Library.askRecording(rec.id, text, history);
      setMsgs((m) => [...m, { role: "ai", text: r.answer, refs: r.refs }]);
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const base = baseKind(rec.kind);
  const sugg = base === "lecture" ? [tr("本节课最重要的三个概念是什么？"), tr("布置了哪些作业？"), tr("哪些内容可能是考点？")]
    : base === "memo" ? [tr("主要想法是什么？"), tr("列出提到的所有想法")] : [tr("我承诺了哪些事项？"), tr("哪些分歧尚无结论？"), tr("最关键的意见由谁提出？")];
  if (!useLLM() && !msgs.length) return html`<${NoLLM} />`;
  return html`<div class="chat">
    ${!msgs.length && html`<div class="suggest">${sugg.map((s) => html`<button class="btn sm" onClick=${() => ask(s)}>${s}</button>`)}</div>`}
    ${msgs.map((m) => m.role === "user" ? html`<div class="msg-u selectable">${m.text}</div>`
      : html`<div class="msg-a"><div class="md selectable" dangerouslySetInnerHTML=${{ __html: md(m.text, m.refs, rec.id) }}></div></div>`)}
    ${busy && html`<div class="busy"><${Icon} of=${I.loader} spin />${tr("正在分析录音")}</div>`}
    <${Composer} value=${q} set=${setQ} busy=${busy} send=${() => ask()} placeholder=${tr("针对此录音提问")} />
  </div>`;
}

type Block = { speaker: number; who: string; start: number; lines: DetailLine[]; /** Goes on from the paragraph before, by the same speaker. */ more: boolean };
/** A paragraph of one voice ends after this many characters, at a sentence's end. */
const LONG = 240;
function blocksOf(lines: DetailLine[]) {
  const voices = lines.some((l) => l.speaker >= 0);
  const out: Block[] = [];
  let size = 0;
  for (const l of lines) {
    const last = out[out.length - 1];
    const prev = last && last.lines[last.lines.length - 1];
    const turn = !last || (voices && l.speaker !== last.speaker);
    const long = voices ? !!prev && size >= LONG && /[。？！.?!…]["”』」）)]?$/.test(prev.text) : !!last && last.lines.length >= 6;
    if (turn || !prev || long || l.start - prev.end > 4) {
      out.push({ speaker: l.speaker, who: l.who, start: l.start, lines: [l], more: !turn && voices });
      size = 0;
    } else last!.lines.push(l);
    size += l.text.length;
  }
  return { blocks: out, voices };
}

const within = (b: Block, idx: number) => b.lines[0]!.idx <= idx && b.lines[b.lines.length - 1]!.idx >= idx;

// Space kept clear under the transcript: the player (64) and its 24 margins.
const UNDER_TRANSCRIPT = 112;

function Transcript({ rec, seek, reload, handle, owner }: { rec: Detail; seek: (t: number, play?: boolean, until?: number) => void; reload: () => Promise<unknown>; handle: { current: Handle }; owner: string }) {
  const box = useRef<HTMLDivElement>(null);
  const els = useRef<Record<number, HTMLElement>>({});
  const cur = useRef(-1);
  const userScroll = useRef(0);
  const [find, setFind] = useState("");
  const [hits, setHits] = useState<HitLine[] | null>(null);
  const [hitAt, setHitAt] = useState(0);
  const [near, setNear] = useState(false);
  const [finding, setFinding] = useState(false);
  const findInput = useRef<HTMLInputElement>(null);
  const [who, setWho] = useState<{ s: SpeakerInfo; x: number; y: number } | null>(null);
  const [sel, setSel] = useState<{ text: string; x: number; y: number } | null>(null);
  const [fix, setFix] = useState<string | null>(null);
  const [remember, setRemember] = useState<SpeakerInfo | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [whoseAt, setWhoseAt] = useState<{ el: HTMLElement; b: Block } | null>(null);
  const [naming, setNaming] = useState<Block | null>(null);
  const saveEdit = useRef<(() => Promise<boolean>) | null>(null);
  const people = [...usePeople().keys()];
  const { blocks, voices } = useMemo(() => blocksOf(rec.lines), [rec.lines]);
  const starts = useMemo(() => rec.lines.map((l) => l.start), [rec.lines]);
  const hitMap = useMemo(() => Object.fromEntries((hits || []).map((h) => [h.idx, h])) as Record<number, HitLine>, [hits]);
  const head = useRef<HTMLDivElement>(null);

  // The transcript scrolls on its own and always ends above the player.
  useEffect(() => {
    const b = box.current;
    if (!b) return;
    const narrow = matchMedia("(max-width: 1020px)");
    const fit = () => {
      if (narrow.matches) { b.style.maxHeight = ""; return; }
      const room = innerHeight - b.getBoundingClientRect().top - (rec.has_audio ? UNDER_TRANSCRIPT : 48);
      b.style.maxHeight = `${Math.max(240, Math.floor(room / 4) * 4)}px`;
    };
    fit();
    const main = b.closest(".main");
    main?.addEventListener("scroll", fit, { passive: true });
    addEventListener("resize", fit);
    return () => { main?.removeEventListener("scroll", fit); removeEventListener("resize", fit); };
  }, [rec.has_audio]);

  const idxAt = (t: number) => {
    let lo = 0, hi = starts.length - 1, ans = -1;
    while (lo <= hi) { const mid = (lo + hi) >> 1; if (starts[mid]! <= t + 0.05) { ans = mid; lo = mid + 1; } else hi = mid - 1; }
    return ans;
  };
  const editRef = useRef(editing);
  editRef.current = editing;
  const scrollTo = (el?: HTMLElement) => {
    const b = box.current;
    if (!b || !el?.isConnected || editRef.current) return;
    const r = el.getBoundingClientRect(), br = b.getBoundingClientRect();
    if (b.scrollHeight > b.clientHeight + 4) {
      if (r.top < br.top + 40 || r.bottom > br.bottom - 40) b.scrollTo({ top: b.scrollTop + r.top - br.top - b.clientHeight / 3, behavior: "smooth" });
    } else {
      el.scrollIntoView({ block: "center", behavior: "smooth" });
    }
  };
  useEffect(() => {
    handle.current.tick = (t) => {
      const i = idxAt(t);
      if (i === cur.current) return;
      els.current[cur.current]?.classList.remove("cur");
      cur.current = i;
      const el = els.current[i];
      if (el) {
        el.classList.add("cur");
        if (Date.now() - userScroll.current > 4000) scrollTo(el);
      }
    };
    handle.current.reveal = (t) => {
      const el = els.current[idxAt(t)];
      if (!el) return;
      scrollTo(el);
      el.classList.remove("flash");
      void el.offsetWidth;
      el.classList.add("flash");
    };
  }, [starts]);
  useEffect(() => {
    if (!find.trim()) { setHits(null); return; }
    const timer = setTimeout(() => Library.findIn(rec.id, find.trim()).then((lines) => {
      setHits(lines);
      setHitAt(0);
      if (lines[0]) setTimeout(() => scrollTo(els.current[lines[0]!.idx]), 30);
    }).catch(fail), 250);
    return () => clearTimeout(timer);
  }, [find, rec.lines]);
  // Scrolling the transcript counts as intent: the find box shows for a while.
  const nearTimer = useRef<ReturnType<typeof setTimeout>>();
  const onWheel = () => {
    userScroll.current = Date.now();
    setNear(true);
    clearTimeout(nearTimer.current);
    nearTimer.current = setTimeout(() => setNear(false), 2400);
  };
  useEffect(() => () => clearTimeout(nearTimer.current), []);
  // ⌘F opens the find box.
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "f") { e.preventDefault(); findInput.current?.focus(); findInput.current?.select(); }
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
  const step = (d: number) => {
    if (!hits?.length) return;
    const k = (hitAt + d + hits.length) % hits.length;
    setHitAt(k);
    scrollTo(els.current[hits[k]!.idx]);
  };
  const selected = () => {
    const s = getSelection();
    const text = s?.toString().trim();
    if (!s || !text || !box.current || !s.rangeCount || !box.current.contains(s.getRangeAt(0).commonAncestorContainer)) return "";
    return text;
  };
  const onMouseUp = (e: MouseEvent) => {
    if ((e.target as HTMLElement).closest(".editing")) return;
    const text = selected();
    if (!text || text.length > 24 || text.includes("\n") || !box.current) { setSel(null); return; }
    const r = getSelection()!.getRangeAt(0).getBoundingClientRect();
    const br = box.current.getBoundingClientRect();
    setSel({ text, x: r.left - br.left + box.current.scrollLeft, y: r.bottom - br.top + box.current.scrollTop + 8 });
  };
  // A click plays from a sentence, a double click edits its paragraph: the
  // first waits to see whether a second comes.
  const clicked = useRef<ReturnType<typeof setTimeout>>();
  useEffect(() => () => clearTimeout(clicked.current), []);
  const onLine = (e: MouseEvent, l: DetailLine) => {
    clearTimeout(clicked.current);
    if (e.detail > 1 || getSelection()?.toString()) return;
    clicked.current = setTimeout(() => seek(l.start), 260);
  };
  const busy = rec.status === "processing";
  const startEdit = async (b: Block, caret = 0) => {
    clearTimeout(clicked.current);
    if (busy) { toast(tr("正在处理，完成后可修改原文")); return; }
    getSelection()?.removeAllRanges();
    setSel(null);
    const first = b.lines[0]!, open = editRef.current;
    if (!open) { setEditing({ from: first.idx, lines: b.lines, caret }); return; }
    // The paragraph open now is saved first, which can move this one's lines.
    if (saveEdit.current && !(await saveEdit.current())) return;
    pendingEdit.current = { start: first.start, text: textOf(b.lines), caret };
    setAgain((n) => n + 1);
  };
  const pendingEdit = useRef<{ start: number; text: string; caret: number } | null>(null);
  const [again, setAgain] = useState(0);
  useEffect(() => {
    const p = pendingEdit.current;
    if (!p) return;
    pendingEdit.current = null;
    const b = blocks.find((x) => x.lines[0]!.start === p.start && textOf(x.lines) === p.text);
    if (b) setEditing({ from: b.lines[0]!.idx, lines: b.lines, caret: p.caret });
  }, [again]);
  const onDouble = (e: MouseEvent, b: Block) => {
    if (!(e.target as HTMLElement).closest(".blk-p")) return;
    startEdit(b, caretAt(e, b));
  };
  /** Where in a paragraph's text the pointer is. */
  const caretAt = (e: MouseEvent, b: Block) => {
    const r = document.caretRangeFromPoint(e.clientX, e.clientY);
    const ln = (r?.startContainer.parentElement as HTMLElement | null)?.closest<HTMLElement>(".ln");
    const i = ln ? b.lines.findIndex((l) => l.idx === +ln.dataset.idx!) : -1;
    if (!r || !ln || i < 0) return textOf(b.lines).length;
    const upTo = document.createRange();
    upTo.selectNodeContents(ln);
    upTo.setEnd(r.startContainer, r.startOffset);
    return textOf(b.lines.slice(0, i)).length + separator(b.lines[i - 1]?.text, b.lines[i]!.text).length + upTo.toString().length;
  };
  // Gives a paragraph to another voice, as it stands.
  const giveTo = (b: Block, w: Who, name: string) => saveLines(rec, b.lines[0]!.idx, b.lines, [{ ...w, text: textOf(b.lines) }], reload, tr`已改为「${name}」`);
  const whose = (b: Block) => whoItems(rec, people, { speaker: b.speaker, name: "" }, (w) => giveTo(b, w, w.name || rec.speakers.find((s) => s.speaker === w.speaker)?.name || ""), () => setNaming(b));
  const doFix = async (word: string, learn: boolean) => {
    if (!fix) return;
    try {
      const r = await Library.correct(rec.id, fix, word, learn);
      setFix(null);
      setSel(null);
      toast(tr`已更正 ${r.lines} 处${learn ? tr("，并加入词表") : ""}`, { action: { label: tr("撤销"), fn: async () => { await Library.undo(rec.id, r.id); reload(); } } });
      reload();
    } catch (e) { fail(e); }
  };
  const addWord = async (text: string) => {
    try { await Library.addVocab(text); toast(tr`「${trunc(text, 10)}」已加入词表`, { action: { label: tr("查看词表"), fn: () => nav("#/settings?tab=words") } }); } catch (e) { fail(e); }
  };
  // Voices that don't fit the row wait behind a "+N" chip: the row stays one
  // line, level with the tabs across from it.
  const whos = useRef<HTMLDivElement>(null);
  const [hiddenWho, setHiddenWho] = useState(0);
  const [moreWho, setMoreWho] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    const row = whos.current, box = head.current;
    if (!row || !box) return;
    const count = () => {
      row.style.maxWidth = "";
      const chips = [...row.children] as HTMLElement[];
      const top = chips[0]?.offsetTop ?? 0;
      const shown = chips.filter((c) => c.offsetTop === top);
      const last = shown[shown.length - 1];
      // The row ends at its last chip, so "+N" comes right after it.
      if (last && shown.length < chips.length) {
        row.style.maxWidth = `${Math.ceil(last.getBoundingClientRect().right - row.getBoundingClientRect().left) + 1}px`;
      }
      setHiddenWho(chips.length - shown.length);
    };
    count();
    const watch = new ResizeObserver(count);
    watch.observe(box);
    watch.observe(row);
    return () => watch.disconnect();
  }, [rec.speakers]);
  const openWho = (s: SpeakerInfo, el: HTMLElement) => {
    const h = head.current!.getBoundingClientRect(), r = el.getBoundingClientRect();
    // Under the chip, but never past the row's right edge (the popover is 320 wide).
    setWho({ s, x: Math.max(0, Math.min(r.left - h.left, h.width - 320)), y: r.bottom - h.top + 8 });
  };
  const speakerItems = (s: SpeakerInfo, el: HTMLElement): MenuItem[] => {
    const v = s.voice;
    const others = rec.speakers.filter((o) => o.speaker !== s.speaker);
    const items: MenuItem[] = [{ label: tr("改名…"), icon: I.rename, run: () => openWho(s, el) }];
    if (s.name !== owner) items.push({ label: tr("设为我"), icon: I.person, run: () => renameSpeaker(rec, s, owner, reload) });
    if (v && !v.accepted && v.best && v.best !== v.rejected && v.best !== s.name) items.push({ label: tr`确认为 ${v.best}`, icon: I.yes, run: () => confirmVoice(rec, s, v.best, reload) });
    if (v?.accepted) items.push({ label: tr`不是 ${s.name}`, icon: I.no, run: () => rejectVoice(rec, s, reload) });
    if (!rec.silent_sample) {
      if (s.named && !nobody(s.name)) {
        items.push({ label: s.has_voiceprint ? tr("添加到声纹") : tr("录入声纹"), icon: I.newVoice, run: () => rememberVoice(rec, s, s.name, reload) });
      } else items.push({ label: tr("录入声纹…"), icon: I.newVoice, run: () => setRemember(s) });
    }
    if (others.length) items.push({ label: tr("合并到"), icon: I.merge, items: others.map((o) => ({ label: o.name, run: () => renameSpeaker(rec, s, o.name, reload) })) });
    if (s.named && !nobody(s.name)) items.push({ label: tr`${s.name} 的声纹页`, icon: I.voices, gap: true, run: () => nav(personHash(s.name)) });
    return items;
  };
  const onContext = (e: MouseEvent) => {
    const text = selected();
    if (text) {
      const extra: MenuItem[] = [];
      if (text.length <= 24 && !text.includes("\n")) extra.push({ label: tr("更正文字…"), icon: I.rename, run: () => setFix(text) });
      if (text.length <= 40 && !text.includes("\n")) extra.push({ label: tr("添加到词表"), icon: I.words, run: () => addWord(text) });
      openContext(e, selectionItems(text, extra));
      return;
    }
    const ln = (e.target as HTMLElement).closest<HTMLElement>(".ln");
    const blk = (e.target as HTMLElement).closest<HTMLElement>(".blk");
    const line = ln ? rec.lines.find((l) => l.idx === +ln.dataset.idx!) : undefined;
    const block = blk ? blocks[+blk.dataset.b!] : undefined;
    const items: MenuItem[] = [];
    if ((e.target as HTMLElement).closest(".editing")) return;
    if (line) items.push({ label: tr("从此处播放"), icon: I.play, run: () => seek(line.start) }, { label: tr("复制本句"), icon: I.copy, run: () => copyText(line.text) });
    if (block) {
      const caret = line ? caretAt(e, block) : 0;
      items.push({ label: tr("复制本段"), icon: I.copy, run: () => copyText(textOf(block.lines)) },
        { label: tr("修改本段"), icon: I.rename, gap: true, disabled: busy, run: () => startEdit(block, caret) });
      if (voices) items.push({ label: tr("更改说话人"), icon: I.person, disabled: busy, items: whose(block) });
    }
    if (rec.undoable > 0) items.push({ label: tr("撤销上次修改"), icon: I.undo, gap: true, disabled: busy, run: () => undoEdit(rec, reload) });
    openContext(e, items);
  };
  return html`<section class="tr-col intent">
    <div class="tr-head" ref=${head}>
      ${voices && html`<div class="whos" ref=${whos}>${rec.speakers.map((s) => html`<button class=${"chip who" + (who?.s.speaker === s.speaker ? " on" : "")} aria-haspopup="dialog"
          onClick=${(e: MouseEvent) => openWho(s, e.currentTarget as HTMLElement)}
          onContextMenu=${(e: MouseEvent) => openContext(e, speakerItems(s, e.currentTarget as HTMLElement))}
          title=${tr`发言 ${minutes(s.seconds)}` + (s.voice?.accepted ? tr(" · 由声纹识别") : "")}>
          <${Avatar} name=${s.name} size=${20} talk />${s.name}</button>`)}</div>
        ${hiddenWho > 0 && html`<button class=${"chip" + (moreWho ? " on" : "")} aria-haspopup="menu" aria-expanded=${moreWho ? "true" : "false"}
          title=${tr("其他说话人")} onClick=${(e: MouseEvent) => setMoreWho(moreWho ? null : e.currentTarget as HTMLElement)}>+${hiddenWho}</button>`}
        ${moreWho && html`<${Menu} anchor=${moreWho} align="start" onClose=${() => setMoreWho(null)}
          items=${rec.speakers.slice(-hiddenWho).map((s): MenuItem => ({ label: s.name, note: minutes(s.seconds), run: () => openWho(s, moreWho) }))} />`}`}
      <div class=${"find reveal" + (find || near || finding ? " keep" : "") + (find || finding ? " open" : "")}>
        <label class="find-box" title=${onMac ? tr("在原文中查找（⌘F）") : tr("在原文中查找（Ctrl+F）")}><${Icon} of=${I.search} />
          <input class="input" ref=${findInput} placeholder=${tr("在原文中查找")} aria-label=${tr("在原文中查找")} value=${find} onInput=${(e: Event) => setFind(value(e))}
            onFocus=${() => setFinding(true)} onBlur=${() => setFinding(false)}
            onKeyDown=${(e: KeyboardEvent) => { if (e.key === "Enter") step(e.shiftKey ? -1 : 1); if (e.key === "Escape") { setFind(""); (e.target as HTMLInputElement).blur(); } }} /></label>
        ${hits && html`<span class="count">${hits.length ? `${hitAt + 1}/${hits.length}` : "0"}</span>
          <button class="ibtn" aria-label=${tr("上一处")} onClick=${() => step(-1)}><${Icon} of=${I.up} /></button>
          <button class="ibtn" aria-label=${tr("下一处")} onClick=${() => step(1)}><${Icon} of=${I.down} /></button>`}
        ${find && html`<button class="ibtn" aria-label=${tr("关闭查找")} title=${tr("关闭查找（esc）")} onClick=${() => { setFind(""); setFinding(false); }}><${Icon} of=${I.close} /></button>`}
      </div>
      ${who && html`<${SpeakerPop} rec=${rec} who=${who} owner=${owner} close=${() => setWho(null)} reload=${reload} remember=${() => { setRemember(who.s); setWho(null); }} seek=${seek} />`}
    </div>
    <div class="tr selectable" ref=${box} onMouseUp=${onMouseUp} onWheel=${onWheel} onContextMenu=${onContext}
      onMouseDown=${(e: MouseEvent) => { if (e.detail > 1 && (e.target as HTMLElement).closest(".blk-p")) e.preventDefault(); }}>
      ${!rec.lines.length && html`<div class="empty sm">${rec.status === "queued" || rec.status === "processing" ? html`<${Icon} of=${I.loader} spin />` : rec.status === "failed" ? tr("转写失败") : tr("暂无原文")}</div>`}
      ${blocks.map((b, bi) => editing && b.lines[0]!.idx > editing.from && b.lines[0]!.idx < editing.from + editing.lines.length ? "" : editing && within(b, editing.from) ? html`<${ParagraphEditor} key=${"edit" + editing.from}
        rec=${rec} at=${editing} voices=${voices} close=${() => setEditing(null)} reload=${reload} play=${(a: number, z: number) => seek(a, true, z)} ask=${saveEdit} />` : html`<div class=${"blk" + (b.more ? " more" : "")} data-b=${bi} key=${b.lines[0]!.idx} onDblClick=${(e: MouseEvent) => onDouble(e, b)}>
        <div class="blk-h">${voices && !b.more && html`<button class="blk-who" title=${tr("更改本段说话人")} aria-haspopup="menu" disabled=${busy}
            onClick=${(e: MouseEvent) => setWhoseAt(whoseAt ? null : { el: e.currentTarget as HTMLElement, b })}>
            ${b.speaker >= 0 && html`<${Avatar} name=${b.who} size=${24} />`}<span>${b.who || tr("未识别")}</span></button>`}<span class="tt">${clock(b.start)}</span></div>
        <p class="blk-p">${b.lines.map((l, i) => {
          const h = hitMap[l.idx];
          const isCur = hits && hits[hitAt] && hits[hitAt]!.idx === l.idx;
          return html`${separator(b.lines[i - 1]?.text, l.text)}<span class="ln" data-idx=${l.idx} ref=${(el: HTMLElement | null) => { if (el) els.current[l.idx] = el; }} title=${clock(l.start)}
            onClick=${(e: MouseEvent) => onLine(e, l)}>${h ? marked(l.text, h.spans, soundClass(h.match) + (isCur ? " cur" : "")) : l.text}</span>`;
        })}</p>
      </div>`)}
      ${sel && html`<div class="selfix" style=${`left:${Math.max(0, sel.x)}px;top:${sel.y}px`}>
        <button class="btn sm" onMouseDown=${(e: MouseEvent) => e.preventDefault()} onClick=${() => setFix(sel.text)}>${tr("更正文字")}</button></div>`}
    </div>
    ${whoseAt && html`<${Menu} anchor=${whoseAt.el} align="start" items=${whose(whoseAt.b)} onClose=${() => setWhoseAt(null)} />`}
    ${naming && html`<${AskName} close=${() => setNaming(null)} done=${(name: string) => giveTo(naming, { speaker: -1, name }, name)} />`}
    ${fix && html`<${FixModal} heard=${fix} close=${() => { setFix(null); setSel(null); }} apply=${doFix} />`}
    ${remember && html`<${NameVoice} s=${remember} close=${() => setRemember(null)} apply=${(name: string) => { setRemember(null); rememberVoice(rec, remember, name, reload); }} />`}
  </section>`;
}

function FixModal({ heard, close, apply }: { heard: string; close: () => void; apply: (w: string, learn: boolean) => void }) {
  const [word, setWord] = useState("");
  const [learn, setLearn] = useState(true);
  return html`<${Modal} title=${tr`将「${trunc(heard, 12)}」更正为`} onClose=${close}>
    <input class="input" autofocus value=${word} aria-label=${tr("正确写法")} onInput=${(e: Event) => setWord(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && word.trim() && apply(word.trim(), learn)} />
    <label class="toggle-row" title=${tr("今后自动更正")}><input type="checkbox" class="toggle" checked=${learn} onChange=${(e: Event) => setLearn((e.target as HTMLInputElement).checked)} />${tr("加入词表")}</label>
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!word.trim()} onClick=${() => apply(word.trim(), learn)}>${tr("全部更正")}</button></div>
  </${Modal}>`;
}

/** Asks who an unnamed voice is before remembering it. */
function NameVoice({ s, close, apply }: { s: SpeakerInfo; close: () => void; apply: (name: string) => void }) {
  const all = usePeople();
  const [name, setName] = useState("");
  return html`<${Modal} title=${tr`为「${s.name}」录入声纹`} onClose=${close}>
    <input class="input" autofocus placeholder=${tr("名字")} aria-label=${tr("名字")} list="voice-names" value=${name} onInput=${(e: Event) => setName(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && name.trim() && apply(name.trim())} />
    <datalist id="voice-names">${[...all.keys()].map((n) => html`<option value=${n} />`)}</datalist>
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!name.trim()} onClick=${() => apply(name.trim())}>${tr("录入声纹")}</button></div>
  </${Modal}>`;
}

async function renameSpeaker(rec: Detail, s: SpeakerInfo, name: string, reload: () => void) {
  try {
    const r = await Library.renameSpeaker(rec.id, s.speaker, name);
    toast(!r.merged ? tr`已改为「${name}」` : nobody(name) && !nobody(s.name) ? tr`「${name}」已合并到「${s.name}」` : tr`已合并到「${name}」`);
    reload();
    loadPeople();
  } catch (e) { fail(e); }
}
async function confirmVoice(rec: Detail, s: SpeakerInfo, name: string, reload: () => void) {
  try {
    const r = await Library.confirmVoice(rec.id, s.speaker, name);
    toast(r.voice ? tr`已改为「${name}」，并更新声纹` : tr`已改为「${name}」`);
    reload();
  } catch (e) { fail(e); }
}
async function rejectVoice(rec: Detail, s: SpeakerInfo, reload: () => void) {
  try { await Library.rejectVoice(rec.id, s.speaker); toast(tr`已取消识别为「${s.name}」`); reload(); } catch (e) { fail(e); }
}
async function rememberVoice(rec: Detail, s: SpeakerInfo, name: string, reload: () => void) {
  try {
    const r = await Library.rememberVoice(rec.id, s.speaker, name);
    if (r.voice) { toast(r.created ? tr`已录入「${name}」的声纹` : tr`已为「${name}」添加 ${seconds(r.seconds)}声音样本`); reload(); }
  } catch (e) { fail(e); }
}

function SpeakerPop({ rec, who, owner, close, reload, remember, seek }: {
  rec: Detail; who: { s: SpeakerInfo; x: number; y: number }; owner: string; close: () => void; reload: () => void; remember: () => void;
  seek: (t: number, play?: boolean, until?: number) => void;
}) {
  const s = who.s, v = s.voice;
  const [name, setName] = useState(s.named ? s.name : "");
  const [people, setPeople] = useState<string[]>([]);
  const [busy, setBusy] = useState("");
  const [mergeAt, setMergeAt] = useState<HTMLElement | null>(null);
  const pop = useRef<HTMLDivElement>(null);
  useDismiss(pop, close);
  useEffect(() => { Library.people().then((ps) => setPeople(ps.map((p) => p.name))).catch(() => {}); }, []);
  const others = rec.speakers.filter((o) => o.speaker !== s.speaker);
  const suggest = v && !v.accepted && v.best && v.best !== v.rejected && v.best !== s.name && v.score >= 0.4 ? v : null;
  const run = async (what: string, fn: () => Promise<void>) => { setBusy(what); await fn(); setBusy(""); close(); };
  const named = s.named && !nobody(s.name);
  // To tell who it is, hear the longest thing they say (up to 12 seconds).
  const sample = useMemo(() => rec.lines.filter((l) => l.speaker === s.speaker).sort((a, b) => (b.end - b.start) - (a.end - a.start))[0], [rec.lines, s.speaker]);
  const merge = (o: SpeakerInfo) => run("merge", () => renameSpeaker(rec, s, o.name, reload));
  return html`<div class="pop" ref=${pop} role="dialog" aria-label=${s.name} style=${`left:${who.x}px;top:${who.y}px`}>
    <div class="pop-h"><${Avatar} name=${s.name} size=${40} talk /><span class="grow"><b>${s.name}</b><span class="dim">${tr`发言 ${minutes(s.seconds)}`}</span></span>
      ${sample && rec.has_audio && !rec.silent_sample && html`<button class="ibtn" aria-label=${tr("试听")} title=${tr("试听")} onClick=${() => seek(sample.start, true, Math.min(sample.end, sample.start + 12))}><${Icon} of=${I.play} /></button>`}
      <button class="ibtn" aria-label=${tr("关闭")} onClick=${close}><${Icon} of=${I.close} /></button></div>
    ${v?.accepted && html`<div class="pop-row"><span class="grow dim" title=${tr`相似度 ${score(v.score)}`}>${tr("由声纹识别")}</span>
      <button class="btn sm quiet" disabled=${!!busy} onClick=${() => run("no", () => rejectVoice(rec, s, reload))}><${Icon} of=${I.no} />${tr("识别有误")}</button></div>`}
    ${suggest && html`<div class="pop-row"><${Avatar} name=${suggest.best} size=${24} /><span class="grow" title=${tr`相似度 ${score(suggest.score)}`}>${tr("可能是")} <b>${suggest.best}</b></span>
      <button class="btn sm" disabled=${!!busy} onClick=${() => run("yes", () => confirmVoice(rec, s, suggest.best, reload))}>
        ${busy === "yes" ? html`<${Icon} of=${I.loader} spin />` : html`<${Icon} of=${I.yes} />`}${tr("确认")}</button></div>`}
    <input class="input" list="ppl" placeholder=${tr("名字")} aria-label=${tr("名字")} value=${name} onInput=${(e: Event) => setName(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && name.trim() && run("rename", () => renameSpeaker(rec, s, name.trim(), reload))} />
    <datalist id="ppl">${[...new Set([owner, ...people])].map((p) => html`<option value=${p} />`)}</datalist>
    <div class="row wrap">
      <button class="btn sm primary" disabled=${!!busy || !name.trim() || name.trim() === s.name} onClick=${() => run("rename", () => renameSpeaker(rec, s, name.trim(), reload))}>${named ? tr("改名") : tr("命名")}</button>
      ${s.name !== owner && html`<button class="btn sm" disabled=${!!busy} onClick=${() => run("me", () => renameSpeaker(rec, s, owner, reload))}>${tr("设为我")}</button>`}
      ${!rec.silent_sample && named && html`<button class="btn sm" disabled=${!!busy} title=${s.has_voiceprint ? tr("提高识别准确率") : tr("今后自动识别此人")}
        onClick=${() => run("voice", () => rememberVoice(rec, s, s.name, reload))}>
        ${busy === "voice" ? html`<${Icon} of=${I.loader} spin />` : html`<${Icon} of=${I.newVoice} />`}${s.has_voiceprint ? tr("添加声音样本") : tr("录入声纹")}</button>`}
      ${!rec.silent_sample && !named && html`<button class="btn sm" disabled=${!!busy} onClick=${remember}><${Icon} of=${I.newVoice} />${tr("录入声纹…")}</button>`}
    </div>
    ${others.length === 1 && html`<div class="row wrap"><button class="btn sm quiet" disabled=${!!busy} onClick=${() => merge(others[0]!)}>${tr`合并到 ${others[0]!.name}`}</button></div>`}
    ${others.length > 1 && html`<div class="row wrap"><button class="btn sm quiet" disabled=${!!busy} aria-haspopup="menu" aria-expanded=${mergeAt ? "true" : "false"}
      onClick=${(e: MouseEvent) => setMergeAt(mergeAt ? null : e.currentTarget as HTMLElement)}>${tr("合并到其他说话人")}<${Icon} of=${I.down} /></button></div>
      ${mergeAt && html`<${Menu} anchor=${mergeAt} align="start" onClose=${() => setMergeAt(null)} items=${others.map((o): MenuItem => ({ label: o.name, note: minutes(o.seconds), run: () => merge(o) }))} />`}`}
    ${named && html`<button class="pop-link" onClick=${() => { close(); nav(personHash(s.name)); }}>${tr`${s.name} 的声纹页`}<${Icon} of=${I.sub} /></button>`}
  </div>`;
}

// A decoder error may arrive during preload, or as a rejected play()
// after a click, a keyboard shortcut or a jump from a citation.
function playbackError(a: HTMLAudioElement, cause?: DOMException) {
  if (!a.isConnected || cause?.name === "AbortError" || a.error?.code === 1) return;
  const unsupported = a.error?.code === 3 || a.error?.code === 4 || cause?.name === "NotSupportedError";
  fail(unsupported && runtime().platform === "linux"
    ? tr("无法播放录音，请检查 GStreamer 的 AAC 解码器")
    : tr("无法播放录音，请检查音频文件"));
}

function playAudio(a: HTMLAudioElement) {
  a.play().catch((e) => playbackError(a, e));
}

function Player({ src, duration, topics, audioRef, onTick, recId, lines }: {
  src: string; duration: number; topics: Topic[]; audioRef: { current: HTMLAudioElement | null }; onTick: (t: number) => void; recId: string; lines: DetailLine[];
}) {
  const [time, setTime] = useState(0);
  const [dur, setDur] = useState(duration || 0);
  const [playing, setPlaying] = useState(false);
  const [rate, setRate] = useState(1);
  const bar = useRef<HTMLDivElement>(null);
  const rates = [1, 1.25, 1.5, 2];
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea, select, button")) return;
      const a = audioRef.current;
      if (!a) return;
      if (e.code === "Space") { e.preventDefault(); if (a.paused) playAudio(a); else a.pause(); }
      if (e.code === "ArrowLeft" && e.altKey) a.currentTime = Math.max(0, a.currentTime - 15);
      if (e.code === "ArrowRight" && e.altKey) a.currentTime = a.currentTime + 15;
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
  // Whoever speaks moves their mouth with the sound (src/talk.ts); the
  // loudness is asked for the first time the recording plays.
  const whoAt = useMemo(() => speakerAt(lines), [lines]);
  const loud = useRef<Uint8Array | null>(null);
  useEffect(() => {
    const el = audioRef.current;
    if (!el) return;
    let asked = false;
    const ask = () => { if (!asked) { asked = true; loudness("rec", recId).then((l) => { loud.current = l; }); } };
    el.addEventListener("play", ask);
    const stop = talkWith(el, () => loud.current, whoAt);
    return () => { el.removeEventListener("play", ask); stop(); };
  }, [recId, whoAt]);
  // Who speaks at the playhead, once it has played; between lines, the one before, quiet.
  const lastWho = useRef<string | null>(null);
  const whoNow = whoAt(time);
  if (whoNow) lastWho.current = whoNow;
  const [started, setStarted] = useState(false);
  const shown = whoNow || lastWho.current || "";
  const [preview, setPreview] = useState<number | null>(null);
  const [more, setMore] = useState<HTMLElement | null>(null);
  const drag = useRef<number | null>(null);
  const a = () => audioRef.current!;
  const clamp = (t: number) => Math.min(dur, Math.max(0, t));
  const position = (e: PointerEvent) => {
    const r = bar.current!.getBoundingClientRect();
    return clamp(Math.round((e.clientX - r.left) * dur * 1000 / Math.max(r.width, 1)) / 1000);
  };
  const begin = (e: PointerEvent) => {
    if (!e.isPrimary || e.button !== 0 || !dur) return;
    bar.current!.setPointerCapture(e.pointerId);
    drag.current = e.pointerId;
    setPreview(position(e));
  };
  const end = (e: PointerEvent) => {
    if (drag.current !== e.pointerId) return;
    drag.current = null;
    if (e.type === "pointerup") {
      const target = position(e);
      a().currentTime = target;
      setTime(target);
    }
    setPreview(null);
  };
  const step = (e: KeyboardEvent) => {
    if (e.altKey || e.metaKey || e.ctrlKey || !dur) return;
    const t = a().currentTime;
    const next = ({ ArrowLeft: t - 5, ArrowRight: t + 5, Home: 0, End: dur } as Record<string, number>)[e.key];
    if (next == null) return;
    e.preventDefault();
    a().currentTime = clamp(next);
  };
  const shownTime = preview ?? time;
  const at = dur ? (clamp(shownTime) / dur) * 100 : 0;
  return html`<div class="dock"><div class="player">
    <audio ref=${audioRef} src=${src} preload="metadata"
      onError=${(e: Event) => { setPlaying(false); playbackError(e.target as HTMLAudioElement); }}
      onTimeUpdate=${(e: Event) => { const el = e.target as HTMLAudioElement; setTime(el.currentTime); onTick(el.currentTime); }}
      onLoadedMetadata=${(e: Event) => { const el = e.target as HTMLAudioElement; if (isFinite(el.duration)) setDur(el.duration); el.playbackRate = rate; }}
      onPlay=${() => { setPlaying(true); setStarted(true); }} onPause=${() => setPlaying(false)} />
    <button class="ibtn skip" aria-label=${tr("后退 15 秒")} title=${onMac ? tr("后退 15 秒（⌥←）") : tr("后退 15 秒（Alt+←）")} onClick=${() => { a().currentTime -= 15; }}><${Icon} of=${I.back15} /></button>
    <button class="play" aria-label=${playing ? tr("暂停") : tr("播放")} onClick=${() => (a().paused ? playAudio(a()) : a().pause())}><${Icon} of=${playing ? I.pause : I.play} filled /></button>
    <button class="ibtn skip" aria-label=${tr("前进 15 秒")} title=${onMac ? tr("前进 15 秒（⌥→）") : tr("前进 15 秒（Alt+→）")} onClick=${() => { a().currentTime += 15; }}><${Icon} of=${I.ahead15} /></button>
    ${lines.length > 0 && started && html`<span class=${"now-who" + (whoNow ? "" : " quiet")} title=${shown}>${shown
      ? html`<${Avatar} name=${shown} size=${40} talk key=${shown} /><span class="now-name">${shown}</span>`
      : html`<span class="avatar ghost" style="--s:40px" aria-hidden="true"></span>`}</span>`}
    <span class="clock">${clock(shownTime)}<span class="clock-all"> / ${clock(dur)}</span></span>
    <div class="seek" ref=${bar} tabIndex=${0} role="slider" aria-label=${tr("进度")} aria-valuemin="0" aria-valuemax=${Math.round(dur)}
      aria-valuenow=${Math.round(shownTime)} aria-valuetext=${clock(shownTime)} onKeyDown=${step} onPointerDown=${begin}
      onPointerMove=${(e: PointerEvent) => { if (drag.current === e.pointerId) setPreview(position(e)); }}
      onPointerUp=${end} onPointerCancel=${end} onLostPointerCapture=${end}>
      <div class="seek-track"></div><div class="seek-fill" style=${`width:${at}%`}></div>
      ${(topics || []).map((tp) => html`<div class="seek-mark" title=${`${clock(tp.start)} ${tp.title}`} style=${`left:${dur ? (tp.start / dur) * 100 : 0}%`}></div>`)}
      <div class="seek-knob" style=${`left:${at}%`}></div>
    </div>
    <button class="ibtn player-more" aria-label=${tr("更多")} aria-haspopup="menu" aria-expanded=${!!more}
      onClick=${(e: MouseEvent) => setMore(more ? null : e.currentTarget as HTMLElement)}><${Icon} of=${I.more} /></button>
    ${more && html`<${Menu} anchor=${more} onClose=${() => setMore(null)} items=${[
      { label: tr`剩余 ${clock(clamp(dur - shownTime))}`, note: clock(dur), disabled: true },
      { label: tr("后退 15 秒"), icon: I.back15, run: () => { a().currentTime = clamp(a().currentTime - 15); } },
      { label: tr("前进 15 秒"), icon: I.ahead15, run: () => { a().currentTime = clamp(a().currentTime + 15); } },
    ]} />`}
    <button class="btn sm quiet rate" title=${tr("播放速度")} onClick=${() => { const r = rates[(rates.indexOf(rate) + 1) % rates.length]!; setRate(r); a().playbackRate = r; }}>${rate}×</button>
  </div></div>`;
}

// MARK: - Search

const looksLikeDescription = (q: string) => q.length >= 9 || /什么|哪|谁|那次|那个|时候|吗|怎么|为什么|有没有|关于/.test(q);
// The last search's results, for coming back to it.
const lastSearch: { q: string; res: SearchResult | null; ai: FindResult | null } = { q: "", res: null, ai: null };

function HitRow({ to, lead, who, text }: { to: string; lead: unknown; who?: string; text: unknown }) {
  return html`<div class="hit" role="link" tabIndex=${0} onClick=${() => nav(to)} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && nav(to)}
      onContextMenu=${(e: MouseEvent) => openContext(e, [{ label: tr("打开"), icon: I.note, run: () => nav(to) }])}>
    <span>${lead}</span><span class="hit-txt">${who && html`<span class="w"><${Avatar} name=${who} size=${20} />${who}</span>`}${text}</span></div>`;
}

function SearchPage({ q }: { q: string }) {
  const cached = lastSearch.q === q;
  const [res, setRes] = useState<SearchResult | null>(cached ? lastSearch.res : null);
  const [aiRes, setAi] = useState<FindResult | null>(cached ? lastSearch.ai : null);
  const [aiBusy, setAiBusy] = useState(false);
  const llm = useLLM();
  const runAI = async () => {
    if (!llm) return;
    setAiBusy(true);
    try { const r = await Library.find(q); setAi(r); if (lastSearch.q === q) lastSearch.ai = r; } catch (e) { fail(e); }
    setAiBusy(false);
  };
  useEffect(() => {
    if (lastSearch.q === q && lastSearch.res) return;
    setRes(null);
    setAi(null);
    if (!q) return;
    lastSearch.q = q; lastSearch.res = null; lastSearch.ai = null;
    let current = true;
    Library.searchPage(q, "", 0, 0).then((r) => {
      if (!current) return;
      setRes(r);
      lastSearch.res = r;
      if (looksLikeDescription(q) || r.recordings.length === 0) runAI();
    }).catch((e) => { if (current) fail(e); });
    return () => { current = false; };
  }, [q]);
  const [paging, setPaging] = useState(false);
  const more = async (hit?: HitRec) => {
    if (!res || paging) return;
    setPaging(true);
    try {
      const page = await Library.searchPage(q, hit?.id || "", hit ? 0 : res.recordings.length, hit ? Math.max(hit.lines.length, hit.notes.length) : 0);
      if (lastSearch.res !== res) return;
      const next = page.recordings[0];
      if (hit && !next) return;
      const updated = hit && next ? {
        ...res, recordings: res.recordings.map((r) => r.id === hit.id
          ? { ...next, lines: [...r.lines, ...next.lines], notes: [...r.notes, ...next.notes] } : r),
      } : { ...res, total: page.total, recordings: [...res.recordings, ...page.recordings] };
      lastSearch.res = updated;
      setRes(updated);
    } catch (e) { fail(e); } finally { setPaging(false); }
  };
  const line = (id: string, l: { start: number; who?: string; text: string; spans?: number[][]; match?: string }) =>
    html`<${HitRow} to=${`#/r/${id}@${Math.floor(l.start)}`} lead=${html`<span class="t">${clock(l.start)}</span>`} who=${l.who} text=${marked(l.text, l.spans, soundClass(l.match))} />`;
  const title = (id: string, t: unknown) => html`<button class="hit-title" onClick=${() => nav("#/r/" + id)}>${t}</button>`;
  // Nothing found either way is one line; an empty half isn't shown.
  const found = res ? res.recordings.length : 0, aiFound = aiRes ? aiRes.recordings.length : 0;
  const nothing = res !== null && !found && !aiBusy && !aiFound;
  return html`<div class="page narrow">
    <button class="back" onClick=${back}><${Icon} of=${I.back} />${backLabel()}</button>
    <${SearchBox} initial=${q} />
    ${nothing && html`<div class="empty">${tr`未找到「${trunc(q, 20)}」`}</div>`}
    ${(aiBusy || (!!aiRes && (aiFound > 0 || found > 0))) && html`<section class="sec">
      <h2 class="sec-h">${tr("AI 结果")}${aiRes && html`<span class="n">${aiFound}</span>`}</h2>
      ${aiBusy && html`<div class="busy"><${Icon} of=${I.loader} spin />${tr("正在查找")}</div>`}
      ${aiRes && !aiFound && html`<p class="dim">${tr("无其他结果")}</p>`}
      ${aiRes?.recordings.map((r) => html`<div class="hit-rec">
        <div class="hit-head">${title(r.id, r.title)}<span class="dim">${longDate(r.recorded_at)}</span></div>
        ${r.why && html`<p class="hit-why">${r.why}</p>`}
        ${(r.lines || []).slice(0, 3).map((l) => line(r.id, l))}
      </div>`)}
    </section>`}
    ${res === null ? (q ? html`<div class="empty"><${Icon} of=${I.loader} spin /></div>` : "") : found > 0 && html`<section class="sec">
      <div class="sec-row"><h2 class="sec-h">${tr`含「${trunc(q, 12)}」`}<span class="n">${tr`${res.total} 条录音`}</span></h2>
        ${llm && !aiRes && !aiBusy && html`<button class="btn sm" onClick=${runAI}><${Icon} of=${I.ai} />${tr("AI 查找")}</button>`}</div>
      ${res.recordings.map((r) => html`<div class="hit-rec">
        <div class="hit-head">${title(r.id, marked(r.title, r.notes.find((n) => n.field === "title" && n.text === r.title)?.spans))}<span class="dim">${tr`${shortDate(r.recorded_at)} · ${r.total + r.note_total} 处`}</span></div>
        ${r.notes.filter((n) => n.field !== "title" || n.text !== r.title).map((nh) => html`<${HitRow} to=${`#/r/${r.id}${nh.t != null ? "@" + Math.floor(nh.t) : ""}`} lead=${html`<${Icon} of=${I.note} label=${tr("纪要")} />`} text=${marked(nh.text, nh.spans, soundClass(nh.match))} />`)}
        ${r.lines.map((l) => line(r.id, l))}
        ${(r.total > r.lines.length || r.note_total > r.notes.length) && html`<button class="more-hits" disabled=${paging} onClick=${() => more(r)}>${tr`还有 ${r.total + r.note_total - r.lines.length - r.notes.length} 处`}</button>`}
      </div>`)}
      ${res.total > found && html`<button class="more-hits" disabled=${paging} onClick=${() => more()}>${tr`还有 ${res.total - found} 条录音`}</button>`}
    </section>`}
  </div>`;
}

// MARK: - Ask the library

function Sources({ recs }: { recs: NonNullable<Msg["recs"]> }) {
  const [open, setOpen] = useState(false);
  return html`<div class="sources">
    <button class="btn sm quiet" aria-expanded=${open ? "true" : "false"} onClick=${() => setOpen(!open)}>${tr`${recs.length} 条录音`}<${Icon} of=${open ? I.up : I.down} /></button>
    ${open && html`<ul class="src-list">${recs.map((r) => html`<li><button class="link" onClick=${() => nav("#/r/" + r.id)}>${shortDate(r.recorded_at)} ${r.title}</button><span class="dim">${r.why}</span></li>`)}</ul>`}
  </div>`;
}

let askLibrary: Msg[] = [];

/** Questions to start with, from the library itself: its latest recording, who comes up most. */
function askIdeas(recs: Brief[], owner: string): string[] {
  const ready = recs.filter((r) => r.status === "ready").sort((a, b) => (b.recorded_at || "").localeCompare(a.recorded_at || ""));
  if (!ready.length) return [];
  const out = [tr("最近一周我承诺了哪些事项？")];
  if (ready[0]!.title) out.push(tr`「${trunc(ready[0]!.title, 14)}」有哪些结论？`);
  const seen = new Map<string, number>();
  for (const r of ready) for (const p of r.people) if (p !== owner) seen.set(p, (seen.get(p) || 0) + 1);
  const top = [...seen].sort((a, b) => b[1] - a[1])[0]?.[0];
  if (top) out.push(tr`${top}${/[A-Za-z0-9]$/.test(top) ? " " : ""}近期负责哪些事项？`);
  if (ready.length >= 3) out.push(tr("哪些问题多次讨论仍未解决？"));
  return out;
}

function AskPage() {
  const [msgs, setMsgsState] = useState<Msg[]>(askLibrary);
  const setMsgs = (f: (m: Msg[]) => Msg[]) => setMsgsState((m) => (askLibrary = f(m)));
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const ask = async (question?: string) => {
    const text = (question || q).trim();
    if (!text || busy) return;
    const history: Turn[] = msgs.map((m) => ({ role: m.role, text: m.text }));
    setMsgs((m) => [...m, { role: "user", text }]);
    setQ("");
    setBusy(true);
    try {
      const r = await Library.askLibrary(text, history);
      setMsgs((m) => [...m, { role: "ai", text: r.answer, refs: r.refs, recs: r.recordings }]);
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const status = statusStore.use();
  const [recs, setRecs] = useState<Brief[] | null>(null);
  useEffect(() => { Library.recordings("", "", "", "").then(setRecs).catch(() => setRecs([])); }, []);
  const sugg = useMemo(() => askIdeas(recs || [], status?.owner || ""), [recs, status?.owner]);
  if (!useLLM() && !msgs.length) return html`<div class="page narrow"><header class="head"><h1>${tr("问答")}</h1></header><${NoLLM} /></div>`;
  return html`<div class="page narrow">
    <header class="head"><h1>${tr("问答")}</h1>${msgs.length > 0 && html`<button class="btn sm quiet" onClick=${() => setMsgs(() => [])}>${tr("新对话")}</button>`}</header>
    <div class="chat">
      ${!msgs.length && recs !== null && (sugg.length ? html`<div class="suggest">${sugg.map((s) => html`<button class="btn sm" onClick=${() => ask(s)}>${s}</button>`)}</div>`
        : html`<div class="empty"><b class="empty-h">${tr("暂无录音")}</b><span>${tr("导入录音后即可提问")}</span></div>`)}
      ${msgs.map((m) => m.role === "user" ? html`<div class="msg-u selectable">${m.text}</div>` : html`<div class="msg-a">
        <div class="md selectable" dangerouslySetInnerHTML=${{ __html: md(m.text, m.refs) }}></div>
        ${(m.recs?.length || 0) > 0 && html`<${Sources} recs=${m.recs!} />`}
      </div>`)}
      ${busy && html`<div class="busy"><${Icon} of=${I.loader} spin />${tr("正在查找")}</div>`}
    </div>
    <div class="dock"><${Composer} value=${q} set=${setQ} busy=${busy} send=${() => ask()} placeholder=${tr("向录音库提问")} /></div>
  </div>`;
}

// MARK: - Todos

/** The people a to-do is on: 「嘉慧、浩然」 is both; 「对方」 and the like are no one. */
function ownersOf(o: string): string[] {
  const names = (o || "").split(/[、,，/]/).map((x) => x.trim()).filter((x) => x && !NOBODYS.test(x));
  return names.length ? names : [tr("未指定")];
}

function TodosPage() {
  const status = statusStore.use();
  const [tab, setTab] = useState("open");
  const [rows, setRows] = useState<TodoRow[] | null>(null);
  // Who to show: the owner's own at first, when there are any.
  const [picked, setWho] = useState<string | null>(null);
  const [ownerMenu, setOwnerMenu] = useState<HTMLElement | null>(null);
  const owner = status?.owner || tr("我");
  const who = picked ?? (status && status.todos_mine > 0 ? owner : "");
  const load = useCallback(() => { Library.todos(tab).then(setRows).catch(fail); }, [tab]);
  useEffect(() => { load(); }, [load]);
  const toggle = async (t: TodoRow) => {
    try { await Library.setTodo(t.id, t.status === "done" ? "open" : "done"); load(); } catch (e) { fail(e); }
  };
  // Owners by how many to-dos they hold, me first and 未指定 last.
  const tally = new Map<string, number>();
  for (const r of rows || []) for (const o of ownersOf(r.owner)) tally.set(o, (tally.get(o) || 0) + 1);
  const rank = (o: string) => (o === owner ? -1 : o === tr("未指定") ? 1 : 0);
  const owners = [...tally.keys()].sort((a, b) => rank(a) - rank(b) || tally.get(b)! - tally.get(a)!);
  const ownerItems: MenuItem[] = [{ label: tr("所有人"), checked: !who, note: String(rows?.length || 0), run: () => setWho("") },
    ...owners.map((o, i) => ({ label: o, checked: who === o, gap: i === 0, note: String(tally.get(o)), run: () => setWho(o) }))];
  const shown = (rows || []).filter((r) => !who || ownersOf(r.owner).includes(who));
  const groups: { rec_id: string; title: string; recorded_at: string; items: TodoRow[] }[] = [];
  for (const r of shown) {
    const last = groups[groups.length - 1];
    if (!last || last.rec_id !== r.rec_id) groups.push({ rec_id: r.rec_id, title: r.title || "", recorded_at: r.recorded_at || "", items: [r] });
    else last.items.push(r);
  }
  return html`<div class="page narrow">
    <header class="head"><h1>${tr("待办")}</h1></header>
    <div class="filters todo-filters">
      ${[["open", tr("未完成")], ["done", tr("已完成")], ["all", tr("全部")]].map(([k, v]) => html`<button class=${"chip" + (tab === k ? " on" : "")} onClick=${() => setTab(k!)}>${v}</button>`)}
      ${(owners.length > 1 || who) && html`<span class="filters-gap"></span>
        <button class=${"chip" + (who ? " on" : "")} aria-haspopup="menu" aria-expanded=${ownerMenu ? "true" : "false"}
          onClick=${(e: MouseEvent) => setOwnerMenu(ownerMenu ? null : (e.currentTarget as HTMLElement))}>${who && who !== tr("未指定") && html`<${Avatar} name=${who} size=${20} />`}${who || tr("负责人")}<${Icon} of=${I.down} /></button>
        ${ownerMenu && html`<${Menu} anchor=${ownerMenu} align="start" items=${ownerItems} onClose=${() => setOwnerMenu(null)} />`}`}
    </div>
    ${rows === null ? html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`
      : !shown.length ? html`<div class="empty">${status && !status.todos_all ? tr("暂无待办") : tab === "open" ? tr("全部已完成") : tab === "done" ? tr("暂无已完成事项") : tr("暂无待办")}</div>`
      : groups.map((g) => html`<section class="todo-group">
        <div class="group-h"><button class="group-title" onClick=${() => nav("#/r/" + g.rec_id)}>${g.title}</button><span class="dim">${shortDate(g.recorded_at)}</span></div>
        ${g.items.map((t) => html`<${TodoLine} td=${t} owner=${owner} toggle=${toggle} dismiss=${(x: TodoRow) => dismissTodo(x, load)}
          open=${t.t != null ? () => nav(`#/r/${t.rec_id}@${Math.floor(t.t!)}`) : undefined}
          time=${t.t != null && html`<span class="t ghost listen" role="link" tabIndex=${0} title=${tr("播放原话")} data-go=${`#/r/${t.rec_id}@${Math.floor(t.t)}`}><${Icon} of=${I.play} />${clock(t.t)}</span>`} />`)}
      </section>`)}
  </div>`;
}

export function mount(el: HTMLElement) {
  render(html`<${App} />`, el);
}

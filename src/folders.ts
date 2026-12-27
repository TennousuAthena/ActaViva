// Folders (DESIGN.md › 文件夹): the sidebar's list, which takes recordings
// dragged onto it, and what puts a recording in one. They go two levels deep
// and are named by their path, 父/子. A recording is in one folder or in
// none; taking a folder away leaves its recordings.
import { html } from "htm/preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import { Library, type Brief, type FolderInfo } from "./mygo";
import { I, Icon } from "./icons";
import type { MenuItem } from "./menu";
import { fail, minutes, Modal, nav, openContext, parseHash, shortDate, store, toast, value } from "./ui";
import { tr } from "./i18n";

const folders = store<FolderInfo[]>([]);
export const useFolders = () => folders.use() || [];
export const loadFolders = () => Library.folders().then((f) => folders.set(f)).catch(() => {});
export const folderHash = (path: string) => "#/?folder=" + encodeURIComponent(path);
/** The folder the window shows, "" for none: what's imported goes there. */
export const openFolder = () => { const r = parseHash(location.hash); return (r.page === "library" && r.params.folder) || ""; };
/** A folder's own name. */
export const leaf = (path: string) => path.slice(path.indexOf("/") + 1);
/** The folder it is in, "" for none. */
export const parentOf = (path: string) => (path.includes("/") ? path.slice(0, path.indexOf("/")) : "");
export const folderLabel = (path: string) => path.replace("/", " › ");

const undo = (fn: () => Promise<unknown>, reload?: () => void) => ({ label: tr("撤销"), fn: async () => { try { await fn(); loadFolders(); reload?.(); } catch (e) { fail(e); } } });

async function move(ids: string[], from: string, to: string, reload?: () => void) {
  try {
    await Library.moveToFolder(ids, to);
    toast(to ? tr`已移到「${leaf(to)}」` : tr("已移出文件夹"), { action: undo(() => Library.moveToFolder(ids, from), reload) });
    loadFolders();
    reload?.();
  } catch (e) { fail(e); }
}

/** The folders as a menu, for recordings that are in now (or in none). */
export function folderItems(ids: string[], now: string, create: () => void, reload?: () => void): MenuItem[] {
  const all = folders.get() || [];
  return [
    ...all.map((f): MenuItem => ({ label: f.name, icon: I.folder, checked: f.path === now, inside: !!f.parent, run: () => { if (f.path !== now) move(ids, now, f.path, reload); } })),
    { label: tr("新建文件夹…"), icon: I.newFolder, gap: all.length > 0, run: create },
    ...(now ? [{ label: tr("移出文件夹"), icon: I.unfile, run: () => move(ids, now, "", reload) }] : []),
  ];
}

function NameFolder({ title, ok, start = "", close, apply }: { title: string; ok: string; start?: string; close: () => void; apply: (name: string) => Promise<void> }) {
  const [v, setV] = useState(start);
  const go = async () => { if (!v.trim()) return; try { await apply(v.trim()); close(); } catch (e) { fail(e); } };
  return html`<${Modal} title=${title} onClose=${close}>
    <input class="input" autofocus placeholder=${tr("项目、课程、客户…")} aria-label=${tr("文件夹名称")} maxLength=${24} value=${v} onInput=${(e: Event) => setV(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && go()} />
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!v.trim() || v.trim() === start} onClick=${go}>${ok}</button></div>
  </${Modal}>`;
}

/** Makes a folder, inside parent when given, and puts ids in it; without any, opens it. */
export function NewFolder({ ids, parent = "", close, done }: { ids: string[]; parent?: string; close: () => void; done?: () => void }) {
  return html`<${NameFolder} title=${parent ? tr`在「${parent}」中新建文件夹` : tr("新建文件夹")} ok=${tr("新建")} close=${close} apply=${async (name: string) => {
    const path = await Library.newFolder(parent, name);
    if (ids.length) { await Library.moveToFolder(ids, path); toast(tr`已移到「${leaf(path)}」`); } else nav(folderHash(path), { root: true });
    await loadFolders();
    done?.();
  }} />`;
}

// The folders whose insides are hidden, kept between launches.
const closedKey = "folders.closed";
const closed = store<Set<string>>(new Set(JSON.parse(localStorage.getItem(closedKey) || "[]") as string[]));
function setClosed(path: string, on: boolean) {
  const s = new Set(closed.get());
  if (on) s.add(path); else s.delete(path);
  localStorage.setItem(closedKey, JSON.stringify([...s]));
  closed.set(s);
}

/** The sidebar's folders. */
export function FolderList({ on }: { on: string }) {
  const list = useFolders();
  const shut = closed.use();
  const [adding, setAdding] = useState<string | null>(null);
  const [renaming, setRenaming] = useState("");
  const [over, setOver] = useState("");
  // Opening a folder that is hidden shows it.
  useEffect(() => { const p = parentOf(on); if (p && closed.get().has(p)) setClosed(p, false); }, [on]);
  const inside = (path: string) => list.some((f) => f.parent === path);
  const follow = (old: string, now: string) => { if (on === old || on.startsWith(old + "/")) nav(folderHash(now + on.slice(old.length)), { replace: true }); };
  const remove = async (f: FolderInfo) => {
    try {
      const gone = await Library.deleteFolder(f.path);
      if (on === f.path || on.startsWith(f.path + "/")) nav(f.parent ? folderHash(f.parent) : "#/", { root: true });
      await loadFolders();
      const text = !Object.keys(gone.recordings).length ? tr`已删除文件夹「${f.name}」` : f.parent ? tr`已删除「${f.name}」，录音已移到「${f.parent}」` : tr`已删除文件夹「${f.name}」，录音已保留`;
      toast(text, { action: undo(() => Library.restoreFolder(gone)) });
    } catch (e) { fail(e); }
  };
  const place = async (f: FolderInfo, parent: string) => {
    try { const now = await Library.moveFolder(f.path, parent); await loadFolders(); follow(f.path, now); } catch (e) { fail(e); }
  };
  const items = (f: FolderInfo): MenuItem[] => {
    const into = list.filter((x) => !x.parent && x.path !== f.path && x.path !== f.parent);
    return [
      { label: tr("打开"), icon: I.folder, run: () => nav(folderHash(f.path), { root: true }) },
      ...(f.parent ? [] : [{ label: tr("新建子文件夹…"), icon: I.newFolder, run: () => setAdding(f.path) }]),
      { label: tr("改名…"), icon: I.rename, run: () => setRenaming(f.path) },
      // Two levels: one that has folders inside goes in no other.
      ...(f.parent || (into.length && !inside(f.path)) ? [{ label: tr("移到"), icon: I.moveInto, items: [
        ...(f.parent ? [{ label: tr("最外层"), icon: I.unfile, run: () => place(f, "") }] : []),
        ...into.map((x, i): MenuItem => ({ label: x.name, icon: I.folder, gap: !!f.parent && !i, run: () => place(f, x.path) })),
      ] }] : []),
      { label: tr("删除文件夹"), icon: I.trash, gap: true, run: () => remove(f) },
    ];
  };
  // A recording dragged from the library lights the folder it is over.
  const isRec = (e: DragEvent) => !!e.dataTransfer?.types.includes("text/x-actaviva-rec");
  const drop = (e: DragEvent, path: string) => {
    if (!isRec(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setOver("");
    const id = e.dataTransfer!.getData("text/x-actaviva-rec");
    if (id) Library.recording(id).then((r) => { if (r.folder !== path) move([id], r.folder, path); }).catch(fail);
  };
  return html`<section class="folds intent" aria-label=${tr("文件夹")}>
    <div class="folds-h"><span class="grow">${tr("文件夹@@标题")}</span>
      <button class=${"ibtn reveal" + (list.length ? "" : " keep")} aria-label=${tr("新建文件夹")} title=${tr("新建文件夹")} onClick=${() => setAdding("")}><${Icon} of=${I.add} /></button></div>
    <div class="folds-l">
      ${list.filter((f) => !f.parent || !shut.has(f.parent)).map((f) => {
        const has = inside(f.path), hidden = shut.has(f.path);
        return html`<div key=${f.path} class=${"fold-row" + (f.parent ? " inside" : "") + (over === f.path ? " over" : "")}
          onDragOver=${(e: DragEvent) => { if (isRec(e)) { e.preventDefault(); e.dataTransfer!.dropEffect = "move"; if (over !== f.path) setOver(f.path); } }}
          onDragLeave=${() => setOver((o) => (o === f.path ? "" : o))} onDrop=${(e: DragEvent) => drop(e, f.path)}>
          <button class=${"nav fold" + (on === f.path ? " on" : "")} aria-current=${on === f.path ? "page" : undefined} title=${f.name}
            onClick=${() => nav(folderHash(f.path), { root: true })} onContextMenu=${(e: MouseEvent) => openContext(e, items(f))}>
            <${Icon} of=${I.folder} /><span class="grow trim">${f.name}</span>${f.count > 0 && html`<span class="count">${f.count}</span>`}</button>
          ${!f.parent && html`<button class="fold-add" aria-label=${tr`在「${f.name}」中新建文件夹`} title=${tr("新建子文件夹")} onClick=${() => setAdding(f.path)}><${Icon} of=${I.add} /></button>`}
          ${has && html`<button class="fold-open" aria-label=${hidden ? tr`展开「${f.name}」` : tr`收起「${f.name}」`} aria-expanded=${hidden ? "false" : "true"}
            onClick=${() => setClosed(f.path, !hidden)}><${Icon} of=${hidden ? I.sub : I.down} /></button>`}</div>`;
      })}
    </div>
    ${adding !== null && html`<${NewFolder} ids=${[]} parent=${adding} close=${() => setAdding(null)} />`}
    ${renaming && html`<${NameFolder} title=${tr("改名")} ok=${tr("改名")} start=${leaf(renaming)} close=${() => setRenaming("")} apply=${async (name: string) => {
      const now = await Library.renameFolder(renaming, name);
      await loadFolders();
      follow(renaming, now);
    }} />`}
  </section>`;
}

/** Picks recordings of the library to put in a folder. */
export function AddToFolder({ folder, close, done }: { folder: string; close: () => void; done: () => void }) {
  const [recs, setRecs] = useState<Brief[] | null>(null);
  const [q, setQ] = useState("");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  useEffect(() => { Library.recordings("", "", "", "").then((r) => setRecs(r.filter((x) => x.folder !== folder))).catch(fail); }, [folder]);
  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return (recs || []).filter((r) => { const t = [r.title, r.summary, r.folder, ...r.people, ...r.tags].join(" ").toLowerCase(); return words.every((w) => t.includes(w)); });
  }, [recs, q]);
  const toggle = (id: string) => setPicked((p) => { const s = new Set(p); if (!s.delete(id)) s.add(id); return s; });
  const add = async () => {
    try { await Library.moveToFolder([...picked], folder); toast(tr`已添加 ${picked.size} 条`); loadFolders(); done(); close(); } catch (e) { fail(e); }
  };
  return html`<${Modal} wide title=${tr`添加到「${leaf(folder)}」`} onClose=${close}>
    <div class="search sm"><${Icon} of=${I.search} /><input class="input" autofocus placeholder=${tr("标题、人物、标签")} aria-label=${tr("筛选录音")} value=${q} onInput=${(e: Event) => setQ(value(e))} /></div>
    <div class="add-list">
      ${recs && !shown.length && html`<div class="empty sm">${recs.length ? tr("无符合条件的录音") : tr("暂无可添加的录音")}</div>`}
      ${shown.map((r) => html`<button class=${"add-row" + (picked.has(r.id) ? " on" : "")} key=${r.id} role="checkbox" aria-checked=${picked.has(r.id) ? "true" : "false"} onClick=${() => toggle(r.id)}>
        <${Icon} of=${picked.has(r.id) ? I.done : I.open} filled=${picked.has(r.id)} />
        <span class="grow trim">${r.title || r.source_name}</span>
        ${r.folder && html`<span class="in-folder"><${Icon} of=${I.folder} />${folderLabel(r.folder)}</span>`}
        <span class="dim">${[shortDate(r.recorded_at), minutes(r.duration)].filter(Boolean).join(" · ")}</span></button>`)}
    </div>
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!picked.size} onClick=${add}>${picked.size ? tr`添加 ${picked.size} 条` : tr("添加")}</button></div>
  </${Modal}>`;
}

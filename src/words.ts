// The word list (词表), after Cicada's; the kinds of recording and the tags.
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Library, type KindInfo, type TagInfo, type VocabEntry, type VocabImport } from "./mygo";
import { I, Icon } from "./icons";
import { KindIcon, loadTags, LookPop, TagIcon, useTags } from "./looks";
import { BASES, baseLabel, confirmBox, copyText, debounce, fail, loadStatus, Modal, nav, openContext, toast, value } from "./ui";

const sourceLabel = (s: string) => (s === "learned" ? "改错字时记下" : "你加的");
const key = (s: string) => s.normalize("NFKC").toLowerCase().replace(/\s+/g, " ").trim();

// MARK: - Word list

export function VocabPanel({ autofix, setAutofix }: { autofix: boolean; setAutofix: (on: boolean) => void }) {
  const [words, setWords] = useState<VocabEntry[] | null>(null);
  const [hits, setHits] = useState<Record<string, number>>({});
  const [q, setQ] = useState("");
  const [line, setLine] = useState("");
  const [importing, setImporting] = useState(false);
  const load = () => {
    Library.vocab().then(setWords).catch(fail);
    Library.vocabHits().then(setHits).catch(() => {});
  };
  useEffect(load, []);
  const add = async () => {
    const t = line.trim();
    if (!t) return;
    try {
      const r = await Library.addVocab(t);
      if (r.skipped.length) toast("词最多 40 字", { bad: true });
      else { toast(r.added ? "加好了" : `加进「${t.split("=")[0]!.trim()}」了`); setLine(""); }
      load();
    } catch (e) { fail(e); }
  };
  const shown = useMemo(() => {
    const k = key(q);
    return (words || []).filter((w) => !k || key(w.word).includes(k) || w.heard.some((h) => key(h).includes(k)) || key(w.note).includes(k));
  }, [words, q]);
  return html`<div class="vocab">
    <label class="toggle-row first" title="按词表自动改，能撤销">
      <input type="checkbox" class="toggle" checked=${autofix} onChange=${(e: Event) => setAutofix((e.target as HTMLInputElement).checked)} />新录音按词表改正听错的词</label>
    <div class="vocab-bar">
      <input class="input grow" placeholder="正确写法 = 听错的写法" aria-label="词 = 听错的写法" value=${line}
        onInput=${(e: Event) => setLine(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && add()} />
      <button class="btn" disabled=${!line.trim()} onClick=${add}>添加</button>
    </div>
    <div class="vocab-tools">
      <span class="dim">${words?.length ? `${words.length} 个词` : ""}</span>
      ${(words?.length || 0) > 12 && html`<label class="find-inline"><${Icon} of=${I.search} /><input class="input" placeholder="找词" aria-label="在词表里找" value=${q} onInput=${(e: Event) => setQ(value(e))} /></label>`}
      <span class="grow"></span>
      <button class="btn sm quiet" onClick=${() => setImporting(true)}><${Icon} of=${I.paste} />粘贴导入…</button>
      ${(words?.length || 0) > 0 && html`<button class="btn sm quiet" onClick=${async () => copyText(await Library.vocabText(), "整个词表复制好了")}><${Icon} of=${I.copy} />复制全部</button>`}
    </div>
    ${words === null ? html`<div class="empty sm"><${Icon} of=${I.loader} spin /></div>`
      : !words.length ? html`<div class="empty sm">还没有词</div>`
      : !shown.length ? html`<div class="empty sm">没有找到</div>`
      : html`<div class="words">${shown.map((w) => html`<${WordRow} key=${w.word} w=${w} hits=${hits[w.word] || 0} reload=${load} />`)}</div>`}
    ${importing && html`<${ImportModal} close=${() => setImporting(false)} done=${load} />`}
  </div>`;
}

function WordRow({ w, hits, reload }: { w: VocabEntry; hits: number; reload: () => void }) {
  const [editing, setEditing] = useState<"" | "word" | "note">("");
  const [heard, setHeard] = useState("");
  const [conflict, setConflict] = useState<{ heard: string; owner: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => { if (editing) { input.current?.focus(); input.current?.select(); } }, [editing]);
  const rename = async (to: string) => {
    setEditing("");
    to = to.trim();
    if (!to || to === w.word) return;
    try { await Library.renameVocab(w.word, to); reload(); } catch (e) { fail(e); }
  };
  const note = async (to: string) => {
    setEditing("");
    if (to.trim() === w.note) return;
    try { await Library.setVocabNote(w.word, to.trim()); reload(); } catch (e) { fail(e); }
  };
  const addHeard = async (force = false, h = heard.trim()) => {
    if (!h) return;
    try {
      const owner = await Library.addHeard(w.word, h, force);
      if (owner) { setConflict({ heard: h, owner }); return; }
      setHeard("");
      setConflict(null);
      reload();
    } catch (e) { fail(e); }
  };
  const moveHeard = async (c: { heard: string; owner: string }) => {
    try { await Library.forgetHeard(c.owner, c.heard); await addHeard(true, c.heard); } catch (e) { fail(e); }
  };
  const forget = async (h: string) => { try { await Library.forgetHeard(w.word, h); reload(); } catch (e) { fail(e); } };
  const remove = async () => {
    try {
      const v = await Library.deleteVocab(w.word);
      reload();
      toast(`删掉了「${w.word}」`, { action: { label: "撤销", fn: async () => { try { await Library.restoreVocab(v); reload(); } catch (e) { fail(e); } } } });
    } catch (e) { fail(e); }
  };
  const apply = async () => {
    if (!(await confirmBox(`全库改正 ${hits} 处？`, "改正", "能撤销"))) return;
    setBusy(true);
    try {
      const r = await Library.applyVocab(w.word);
      reload();
      toast(`改了 ${r.lines} 处，在 ${r.recordings} 条录音里`, { action: { label: "撤销", fn: async () => { try { await Library.undoCorrections(r.corrections); reload(); } catch (e) { fail(e); } } } });
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const menu = () => [
    { label: "改写法", icon: I.rename, run: () => setEditing("word") },
    { label: w.note ? "改说明" : "加说明", icon: I.note, run: () => setEditing("note") },
    ...(hits ? [{ label: `全库改正 ${hits} 处…`, icon: I.redo, run: apply }] : []),
    { label: "删除", icon: I.trash, gap: true, run: remove },
  ];
  const usage = w.fixes > 0 ? `改过 ${w.fixes} 处` : "还没用上";
  return html`<div class="word intent" onContextMenu=${(e: MouseEvent) => openContext(e, menu())}>
    <div class="word-main">
      ${editing === "word" ? html`<input class="input sm word-input" ref=${input} value=${w.word} aria-label="正确写法"
          onKeyDown=${(e: KeyboardEvent) => { if (e.key === "Enter") rename(value(e)); if (e.key === "Escape") setEditing(""); }} onBlur=${(e: Event) => rename(value(e))} />`
        : html`<button class="word-name" title="改写法" onClick=${() => setEditing("word")}>${w.word}</button>`}
      ${editing === "note" ? html`<input class="input sm" ref=${input} value=${w.note} placeholder="是谁、是什么" aria-label="说明"
          onKeyDown=${(e: KeyboardEvent) => { if (e.key === "Enter") note(value(e)); if (e.key === "Escape") setEditing(""); }} onBlur=${(e: Event) => note(value(e))} />`
        : w.note && html`<button class="word-note" title="改说明" onClick=${() => setEditing("note")}>${w.note}</button>`}
    </div>
    <div class="heard">
      ${w.heard.map((h) => html`<span class="heard-chip" key=${h}>${h}<button class="heard-x" aria-label=${`不再把「${h}」当成「${w.word}」`} onClick=${() => forget(h)}><${Icon} of=${I.close} /></button></span>`)}
      <input class=${"heard-add" + (heard ? " keep" : " reveal")} placeholder="听成…" aria-label=${`「${w.word}」常被听成`} value=${heard}
        onInput=${(e: Event) => setHeard(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && addHeard()} />
    </div>
    <div class="word-side">
      <span class="dim">${sourceLabel(w.source)} · ${usage}</span>
      <span class="word-acts">
        ${hits > 0 && html`<button class=${"btn sm reveal" + (busy ? " keep" : "")} disabled=${busy} title="全库改正" onClick=${apply}>
          ${busy ? html`<${Icon} of=${I.loader} spin />` : ""}改正 ${hits} 处</button>`}
        <button class="ibtn reveal" aria-label=${`删除「${w.word}」`} title="删除" onClick=${remove}><${Icon} of=${I.trash} /></button>
      </span>
    </div>
    ${conflict && html`<div class="conflict"><span class="grow">“${conflict.heard}”已经记在 <b>${conflict.owner}</b> 下</span>
      <button class="btn sm" onClick=${() => moveHeard(conflict)}>改给 ${w.word}</button>
      <button class="btn sm quiet" onClick=${() => addHeard(true, conflict.heard)}>两个都留</button>
      <button class="ibtn" aria-label="算了" onClick=${() => { setConflict(null); setHeard(""); }}><${Icon} of=${I.close} /></button></div>`}
  </div>`;
}

function ImportModal({ close, done }: { close: () => void; done: () => void }) {
  const [text, setText] = useState("");
  const [preview, setPreview] = useState<VocabImport | null>(null);
  const [busy, setBusy] = useState(false);
  const now = useRef(text);
  now.current = text;
  const check = useMemo(() => debounce(() => {
    const t = now.current;
    if (!t.trim()) { setPreview(null); return; }
    Library.importVocab(t, false).then(setPreview).catch(() => {});
  }, 250), []);
  useEffect(check, [text]);
  const n = (preview?.added || 0) + (preview?.updated || 0);
  const go = async () => {
    setBusy(true);
    try {
      const r = await Library.importVocab(text, true);
      toast(`新增 ${r.added} 个，补充 ${r.updated} 个`);
      done();
      close();
    } catch (e) { fail(e); }
    setBusy(false);
  };
  return html`<${Modal} title="粘贴导入" onClose=${close}>
    <textarea class="input import-text" rows="8" autofocus aria-label="词 = 听错的写法，一行一个"
      placeholder=${"一行一个词\n张三 = 章三、张山\nKubernetes = 酷伯内特斯"} value=${text} onInput=${(e: Event) => setText((e.target as HTMLTextAreaElement).value)}></textarea>
    <p class="import-count dim">${preview ? `新增 ${preview.added} · 补充 ${preview.updated} · 跳过 ${preview.skipped.length}` : " "}
      ${preview && preview.skipped.length > 0 && html`<span class="sep">第 ${preview.skipped.join("、")} 行太长，加不进去</span>`}</p>
    <div class="acts"><button class="btn" onClick=${close}>取消</button>
      <button class="btn primary" disabled=${!n || busy} onClick=${go}>导入 ${n || ""} 个</button></div>
  </${Modal}>`;
}

// MARK: - Kinds of recording

export function KindsPanel() {
  const [kinds, setKinds] = useState<KindInfo[] | null>(null);
  const [name, setName] = useState("");
  const [removing, setRemoving] = useState<KindInfo | null>(null);
  const [looking, setLooking] = useState<{ k: KindInfo; el: HTMLElement } | null>(null);
  // The kind whose 纪要要求 is being written; a narrow list shows the field only then.
  const [noting, setNoting] = useState("");
  const load = () => Library.kinds().then(setKinds).catch(fail);
  const changed = () => { load(); loadStatus(); };
  useEffect(() => { load(); }, []);
  const add = async () => {
    const n = name.trim();
    if (!n) return;
    try { await Library.addKind(n, "other", ""); setName(""); changed(); } catch (e) { fail(e); }
  };
  const update = async (k: KindInfo, over: Partial<KindInfo>) => {
    const x = { ...k, ...over };
    if (x.name.trim() === k.name && x.base === k.base && x.hint.trim() === k.hint) return;
    try { await Library.updateKind(k.id, x.name, x.base, x.hint); changed(); } catch (e) { fail(e); load(); }
  };
  const remove = async (k: KindInfo) => {
    if (k.count > 0) { setRemoving(k); return; }
    if (!(await confirmBox(`删掉「${k.name}」？`, "删除", "", true))) return;
    try { await Library.deleteKind(k.id, "auto"); changed(); } catch (e) { fail(e); }
  };
  const move = async (k: KindInfo, by: number) => { try { await Library.moveKind(k.id, by); changed(); } catch (e) { fail(e); } };
  const restyle = async (k: KindInfo, icon: string, color: string) => {
    setLooking((l) => (l ? { ...l, k: { ...l.k, icon, color } } : l));
    try { await Library.setKindLook(k.id, icon, color); changed(); } catch (e) { fail(e); }
  };
  const note = (k: KindInfo) => {
    setNoting(k.id);
    setTimeout(() => document.querySelector<HTMLInputElement>(`[data-hint="${k.id}"]`)?.focus());
  };
  return html`<section class="set kinds">
    <h2 class="sec-h"><${Icon} of=${I.kinds} />类型</h2>
    <div class="vocab-bar">
      <input class="input grow" placeholder="新类型" aria-label="新类型" value=${name}
        onInput=${(e: Event) => setName(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && add()} />
      <button class="btn" disabled=${!name.trim()} onClick=${add}>添加</button>
    </div>
    ${kinds === null ? html`<div class="empty sm"><${Icon} of=${I.loader} spin /></div>` : html`<div class="kind-list">
      ${kinds.map((k, i) => html`<div class=${"kind intent" + (noting === k.id ? " noting" : "")} key=${k.id} onContextMenu=${(e: MouseEvent) => openContext(e, [
          { label: "图标和颜色…", icon: I.color, run: () => setLooking({ k, el: (e.currentTarget as HTMLElement).querySelector(".kind-look") as HTMLElement }) },
          { label: "纪要要求…", icon: I.note, run: () => note(k) },
          ...(i > 0 ? [{ label: "上移", icon: I.up, run: () => move(k, -1) }] : []),
          ...(i < kinds.length - 1 ? [{ label: "下移", icon: I.down, run: () => move(k, 1) }] : []),
          ...(kinds.length > 1 ? [{ label: "删除…", icon: I.trash, gap: true, run: () => remove(k) }] : []),
        ])}>
        <button class="kind-look" title="图标和颜色" aria-label=${`${k.name}的图标和颜色`} onClick=${(e: MouseEvent) => setLooking({ k, el: e.currentTarget as HTMLElement })}>
          <${KindIcon} icon=${k.icon} color=${k.color} size=${32} /></button>
        <input class="input sm kind-name" value=${k.name} aria-label="类型名" onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          onBlur=${(e: Event) => update(k, { name: value(e) })} />
        ${k.built_in ? html`<span class="kind-base"></span>`
          : html`<select class="input sm kind-base" value=${k.base} aria-label="纪要写法" title="纪要写法" onChange=${(e: Event) => update(k, { base: value(e) })}>
            ${BASES.map(([b]) => html`<option value=${b}>${baseLabel(b)}</option>`)}</select>`}
        <input class="input sm grow hint" data-hint=${k.id} value=${k.hint} placeholder="写纪要时要注意…" aria-label=${`${k.name}的纪要要求`}
          onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && (e.target as HTMLInputElement).blur()} onBlur=${(e: Event) => { setNoting(""); update(k, { hint: value(e) }); }} />
        <span class="dim kind-count">${k.count ? `${k.count} 条` : ""}</span>
        <span class="kind-acts">
          <button class="ibtn reveal" aria-label="上移" disabled=${i === 0} onClick=${() => move(k, -1)}><${Icon} of=${I.up} /></button>
          <button class="ibtn reveal" aria-label="下移" disabled=${i === kinds.length - 1} onClick=${() => move(k, 1)}><${Icon} of=${I.down} /></button>
          <button class="ibtn reveal" aria-label=${`删除「${k.name}」`} disabled=${kinds.length <= 1} onClick=${() => remove(k)}><${Icon} of=${I.trash} /></button>
        </span>
      </div>`)}
    </div>`}
    ${removing && kinds && html`<${RemoveKind} k=${removing} kinds=${kinds} close=${() => setRemoving(null)} done=${changed} />`}
    ${looking && html`<${LookPop} anchor=${looking.el} icon=${looking.k.icon || "folder"} color=${looking.k.color || "gray"}
      close=${() => setLooking(null)} pick=${(icon: string, color: string) => restyle(looking.k, icon, color)} />`}
  </section>`;
}

/** The tags in use: each one's color, a new name, and the recordings it's on. */
export function TagsPanel() {
  const tags = useTags();
  const [looking, setLooking] = useState<{ t: TagInfo; el: HTMLElement } | null>(null);
  useEffect(() => { loadTags(); }, []);
  const rename = async (t: TagInfo, to: string) => {
    to = to.trim();
    if (!to || to === t.name) return;
    try { const n = await Library.renameTag(t.name, to); toast(n ? `改好了 · ${n} 条录音` : "改好了"); loadTags(); } catch (e) { fail(e); loadTags(); }
  };
  const remove = async (t: TagInfo) => {
    if (!(await confirmBox(`删掉「${t.name}」？`, "删除", `从 ${t.count} 条录音上去掉`, true))) return;
    try { await Library.deleteTag(t.name); toast("删掉了"); loadTags(); } catch (e) { fail(e); }
  };
  const recolor = async (t: TagInfo, color: string) => {
    setLooking((l) => (l ? { ...l, t: { ...l.t, color } } : l));
    try { await Library.setTagColor(t.name, color); loadTags(); } catch (e) { fail(e); }
  };
  return html`<section class="set">
    <h2 class="sec-h"><${Icon} of=${I.tag} />标签${tags.length > 0 && html`<span class="n">${tags.length}</span>`}</h2>
    ${!tags.length ? html`<div class="empty sm"><${Icon} of=${I.tag} /><span>还没有标签</span></div>` : html`<div class="kind-list">
      ${tags.map((t) => html`<div class="kind intent" key=${t.name} onContextMenu=${(e: MouseEvent) => openContext(e, [
          { label: "颜色…", icon: I.color, run: () => setLooking({ t, el: (e.currentTarget as HTMLElement).querySelector(".kind-look") as HTMLElement }) },
          { label: "看这些录音", icon: I.library, run: () => nav("#/?tag=" + encodeURIComponent(t.name)) },
          { label: "删除…", icon: I.trash, gap: true, run: () => remove(t) },
        ])}>
        <button class="kind-look" title="颜色" aria-label=${`${t.name}的颜色`} onClick=${(e: MouseEvent) => setLooking({ t, el: e.currentTarget as HTMLElement })}>
          <${TagIcon} color=${t.color} size=${32} /></button>
        <input class="input sm kind-name" value=${t.name} aria-label="标签名" onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
          onBlur=${(e: Event) => rename(t, value(e))} />
        <span class="grow"></span>
        <button class="btn sm quiet kind-count" title="看这些录音" onClick=${() => nav("#/?tag=" + encodeURIComponent(t.name))}>${t.count} 条</button>
        <span class="kind-acts"><button class="ibtn reveal" aria-label=${`删除「${t.name}」`} onClick=${() => remove(t)}><${Icon} of=${I.trash} /></button></span>
      </div>`)}
    </div>`}
    ${looking && html`<${LookPop} anchor=${looking.el} color=${looking.t.color} close=${() => setLooking(null)} pick=${(_: string, color: string) => recolor(looking.t, color)} />`}
  </section>`;
}

function RemoveKind({ k, kinds, close, done }: { k: KindInfo; kinds: KindInfo[]; close: () => void; done: () => void }) {
  const others = kinds.filter((x) => x.id !== k.id);
  const [to, setTo] = useState(others.find((x) => x.base === k.base)?.id || others[0]?.id || "auto");
  const go = async () => {
    try { const n = await Library.deleteKind(k.id, to); toast(`删掉了 · ${n} 条换了类型`); done(); close(); } catch (e) { fail(e); }
  };
  return html`<${Modal} title=${`删掉「${k.name}」`} onClose=${close}>
    <p class="ask">它的 ${k.count} 条录音改成</p>
    <select class="input" value=${to} aria-label="改成的类型" onChange=${(e: Event) => setTo(value(e))}>
      ${others.map((x) => html`<option value=${x.id}>${x.name}</option>`)}<option value="auto">让 AI 判断</option></select>
    <div class="acts"><button class="btn" onClick=${close}>取消</button><button class="btn primary" onClick=${go}>删除</button></div>
  </${Modal}>`;
}

/** Adds a kind from a recording's menu, and gives it to the recording. */
export function NewKindModal({ close, done }: { close: () => void; done: (id: string) => void }) {
  const [name, setName] = useState("");
  const [base, setBase] = useState("meeting");
  const go = async () => {
    try { const k = await Library.addKind(name.trim(), base, ""); await loadStatus(); done(k.id); close(); } catch (e) { fail(e); }
  };
  return html`<${Modal} title="新类型" onClose=${close}>
    <input class="input" autofocus placeholder="名字" aria-label="类型名" value=${name} onInput=${(e: Event) => setName(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && name.trim() && go()} />
    <select class="input gap-top" value=${base} aria-label="按哪种来写纪要" onChange=${(e: Event) => setBase(value(e))}>
      ${BASES.map(([b]) => html`<option value=${b}>${baseLabel(b)}</option>`)}</select>
    <div class="acts"><button class="btn" onClick=${close}>取消</button><button class="btn primary" disabled=${!name.trim()} onClick=${go}>添加</button></div>
  </${Modal}>`;
}

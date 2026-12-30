// 设置 › 模型 › 大模型: the AI services, as many as the user sets up. The
// first is the default; notes, answers and insights may each have one of
// their own, and the next can stand in for one that can't answer. Adding
// offers four services, what runs on this computer, and any other by its
// address. Which key goes where is Go's to decide (internal/core/llms.go).
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Library, type LLMInput, type ModelNotice, type Provider, type PublicLLM, type PublicSettings } from "./mygo";
import { I, Icon } from "./icons";
import { isMagpie, Logo } from "./logos";
import { Menu, type MenuItem } from "./menu";
import { confirmBox, debounce, errText, fail, loadStatus, Modal, openContext, toast, value } from "./ui";
import { tr } from "./i18n";
import type { Scan } from "./models";
import { PickModel, Privacy, Signal, Where, useKeyPrompt, type Models } from "./service";

const USES: [string, string][] = [["notes", tr("纪要与实时总结")], ["ask", tr("问答")], ["insight", tr("洞察")]];
/** What a service is called where it writes text: GPT, not OpenAI. */
const brand = (p: Provider) => p.chat_name || p.name;
/** Keep the scheme and port when comparing a service with a saved key. */
const addressOf = (raw: string) => {
  const a = raw.trim();
  try { return new URL(a.includes("://") ? a : "https://" + a); } catch { return null; }
};
const isAddress = (raw: string) => {
  const url = addressOf(raw);
  if (!url || !["http:", "https:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) return false;
  return /^https?:\/\//i.test(raw.trim()) || url.hostname === "localhost" || /[.:]/.test(url.hostname) || !!url.port;
};

type SectionProps = { s: PublicSettings; providers: Provider[]; found: Scan; scan: () => void; saved: (p: PublicSettings) => void };

export function LLMSection({ s, providers, found, scan, saved }: SectionProps) {
  const [open, setOpen] = useState<PublicLLM | "new" | null>(null);
  const [menuAt, setMenuAt] = useState<{ el: HTMLElement; v: PublicLLM } | null>(null);
  const list = s.llms;
  const change = async (p: Promise<PublicSettings>, done = tr("已保存")) => {
    try { saved(await p); loadStatus(); toast(done); } catch (e) { fail(e); }
  };
  const sort = (v: PublicLLM, to: number, done?: string) => {
    const ids = list.map((x) => x.id).filter((id) => id !== v.id);
    ids.splice(to, 0, v.id);
    return change(Library.sortLLMs(ids), done);
  };
  const remove = async (v: PublicLLM) => {
    if (await confirmBox(tr`移除「${v.title}」？`, tr("移除"), v.has_key ? tr("保存的 API Key 会一并删除") : "", true)) change(Library.removeLLM(v.id), tr`已移除「${v.title}」`);
  };
  const items = (v: PublicLLM): MenuItem[] => {
    const i = list.indexOf(v);
    return [
      { label: tr("修改…"), icon: I.rename, run: () => setOpen(v) },
      ...(i > 0 ? [{ label: tr("设为默认"), icon: I.check, run: () => { sort(v, 0, tr`已将「${v.title}」设为默认`); } }] : []),
      // The order only matters to those that stand in.
      ...(i > 1 ? [{ label: tr("上移"), icon: I.up, run: () => { sort(v, i - 1); } }] : []),
      ...(i > 0 && i < list.length - 1 ? [{ label: tr("下移"), icon: I.down, run: () => { sort(v, i + 1); } }] : []),
      { label: tr("移除…"), icon: I.trash, gap: true, run: () => { remove(v); } },
    ];
  };
  const row = (v: PublicLLM, i: number) => {
    const p = providers.find((x) => x.id === v.provider), f = found?.[v.provider];
    const down = p && (p.where === "local" || p.where === "cli") && f && !f.up && (!v.base_url || v.base_url === p.base_url) ? tr("未运行") : p?.need_key && !v.has_key ? tr("未填写 API Key") : "";
    return html`<div class="llm intent" key=${v.id} onContextMenu=${(e: MouseEvent) => openContext(e, items(v))}>
      <button class="using" aria-label=${tr`${v.title}，更改`} onClick=${() => setOpen(v)}><${Logo} id=${isMagpie(v.reach) ? "magpie" : v.mark} />
        <span class="grow"><b><span class="trim">${v.title}</span>${i === 0 && list.length > 1 && html`<span class="llm-first">${tr("默认")}</span>`}</b><span class="dim trim">${v.model || tr("默认模型")}</span></span>
        <${Where} what="llm" reach=${v.reach} error=${down} review=${!v.consent} /></button>
      <button class=${"ibtn reveal" + (menuAt?.v.id === v.id ? " keep" : "")} aria-label=${tr("更多")} aria-haspopup="menu"
        onClick=${(e: MouseEvent) => setMenuAt({ el: e.currentTarget as HTMLElement, v })}><${Icon} of=${I.more} /></button>
    </div>`;
  };
  const named = (v: PublicLLM) => (v.model ? `${v.title} · ${v.model}` : v.title);
  return html`<section class="set" id="set-llm">
    <h2 class="sec-h"><${Icon} of=${I.ai} />${tr("大模型")}</h2>
    ${!list.length ? html`<button class="using none" onClick=${() => setOpen("new")}><${Icon} of=${I.add} /><span class="grow"><b>${tr("添加大模型")}</b></span><${Icon} of=${I.sub} /></button>`
      : html`<div class="llms">${list.map(row)}</div>
        <div class="row llm-add"><button class="btn" onClick=${() => setOpen("new")}><${Icon} of=${I.add} />${tr("添加大模型…")}</button></div>`}
    ${list.length > 1 && html`<div class="form using-more">
      ${USES.map(([use, label]) => html`<label class="lbl" for=${"use-" + use}>${label}</label>
        <select id=${"use-" + use} class="input" value=${s.llm_uses[use] || ""} onChange=${(e: Event) => change(Library.setLLMUse(use, value(e)))}>
          <option value="">${tr`默认（${list[0]!.title}）`}</option>${list.map((v) => html`<option value=${v.id}>${named(v)}</option>`)}</select>`)}
      <label class="lbl" for="llm-backup">${tr("自动切换")}</label>
      <div class="row"><input id="llm-backup" type="checkbox" class="toggle" checked=${s.llm_backup} onChange=${(e: Event) => change(Library.setLLMBackup((e.target as HTMLInputElement).checked))} />
        <span class="dim grow">${tr("服务不可用时依次改用其他服务，内容也会发送给它们。实时总结仅使用所选模型。")}</span></div>
    </div>`}
    ${menuAt && html`<${Menu} anchor=${menuAt.el} items=${items(menuAt.v)} onClose=${() => setMenuAt(null)} />`}
    ${open && html`<${Sheet} now=${open === "new" ? null : open} s=${s} providers=${providers} found=${found} scan=${scan} saved=${saved} close=${() => setOpen(null)} />`}
  </section>`;
}

// MARK: - Adding one, or changing it

// A local relay still sends text off this computer, even when its model count is known.
export function serviceTile(x: Provider, status: string, added: boolean, select: () => void) {
  const note = x.relay ? tr("文字会转发至云端") : status;
  return html`<button class="svc" key=${x.id} onClick=${select}><${Logo} id=${x.id} />
    <span class="grow"><b>${brand(x)}</b>${note && html`<span class="dim" data-tone=${x.relay ? "info" : undefined}>${note}</span>`}</span>${added && html`<span class="dim svc-has" title=${tr("已添加")}><${Icon} of=${I.check} /></span>`}</button>`;
}

function Sheet({ now, s, providers, found, scan, saved, close }: SectionProps & { now: PublicLLM | null; close: () => void }) {
  const [pid, setPid] = useState(now?.provider || "");
  const [key, setKey] = useState(""); // one pasted for another service comes along
  const main = providers.filter((p) => p.main), p = providers.find((x) => x.id === pid);
  if (p) {
    return html`<${Modal} wide onClose=${close}><${Connect} key=${pid} p=${p} now=${now} s=${s} main=${main} providers=${providers} up=${!!found?.[pid]?.up} scanning=${found === null} scan=${scan}
      pasted=${key} back=${() => { setKey(""); setPid(""); }} pick=${(id: string, k: string) => { setKey(k); setPid(id); }} saved=${saved} close=${close} /></${Modal}>`;
  }
  const has = (id: string) => s.llms.some((v) => v.provider === id);
  const tile = (x: Provider, note: string) => serviceTile(x, note, has(x.id), () => setPid(x.id));
  const here = providers.filter((x) => x.chat && (x.where === "local" || x.where === "cli") && found?.[x.id]?.up);
  const custom = providers.find((x) => x.id === "custom")!;
  return html`<${Modal} wide title=${tr("添加大模型")} onClose=${close}>
    <div class="svcs four">${main.map((x) => tile(x, s.keys[x.id] ? tr("已填写 API Key") : x.maker !== brand(x) ? x.maker || "" : ""))}</div>
    <div class="svcs one">${tile(custom, tr("兼容 OpenAI 或 Anthropic 接口"))}</div>
    <div class="svc-h"><${Icon} of=${I.local} /><b>${tr("本机")}</b><span class="dim grow">${found === null ? tr("检测中") : here.length ? "" : tr("未检测到正在运行的服务")}</span>
      <button class="ibtn" aria-label=${tr("重新检测")} title=${tr("重新检测")} disabled=${found === null} onClick=${scan}><${Icon} of=${found === null ? I.loader : I.redo} spin=${found === null} /></button></div>
    ${here.length > 0 && html`<div class="svcs">${here.map((x) => { const n = found?.[x.id]?.models.chat.length || 0; return tile(x, x.where === "local" && n ? tr`运行中 · ${n} 个模型` : tr("可用")); })}</div>`}
  </${Modal}>`;
}

type ConnectProps = {
  p: Provider; now: PublicLLM | null; s: PublicSettings; main: Provider[]; providers: Provider[]; up: boolean; scanning: boolean; scan: () => void;
  pasted: string; back: () => void; pick: (id: string, key: string) => void; saved: (p: PublicSettings) => void; close: () => void;
};

/** One service: what it needs, its models, and the button that tries and keeps it. */
function Connect({ p, now, s, main, providers, up, scanning, scan, pasted, back, pick, saved, close }: ConnectProps) {
  const custom = p.where === "custom";
  const [name, setName] = useState(now?.name || "");
  // The address counts once it is left, not letter by letter: nothing goes
  // to a host that is half typed.
  const [draft, setDraft] = useState(now?.base_url || p.base_url), [base, setBase] = useState(draft);
  const [api, setAPI] = useState(now?.api || "");
  const [model, setModel] = useState(now?.model || "");
  const [key, setKey] = useState(pasted);
  const [effort, setEffort] = useState(now?.reasoning_effort || "");
  const [models, setModels] = useState<Models>(null);
  const [guess, setGuess] = useState<{ key: string; ids: string[] }>({ key: "", ids: [] });
  const [identified, setIdentified] = useState<{ base: string; id: string } | null>(null);
  const [shown, setShown] = useState<(ModelNotice & { base: string; forInput: string }) | null>(null);
  const [more, setMore] = useState(false);
  const [test, setTest] = useState<{ busy?: boolean; ok?: string; error?: string }>({});
  const typed = key.trim(), host = addressOf(base)?.host || "";
  const origin = addressOf(draft)?.origin;
  const savedKey = now?.has_key && origin && addressOf(now.base_url || p.base_url)?.origin === origin ? now.key_hint
    : !custom && draft.trim().replace(/\/+$/, "") === p.base_url ? s.keys[p.id] || "" : "";
  // A typed key is tried only once its shape is known to fit one of the four:
  // one that is another's is never sent. A custom service takes any.
  const known = guess.key === typed, fits = known && (custom || guess.ids.length === 0 || guess.ids.includes(p.id));
  const settled = draft.trim() === base;
  const invalid = settled && ((!!base && !isAddress(base)) || (shown?.base === base && shown.reach.where === "invalid"));
  const ready = settled && shown?.base === base && !invalid && (custom ? !!base : !p.need_key || !!(typed ? fits : savedKey));
  const running = p.where !== "local" && p.where !== "cli" || up || base !== p.base_url;
  useEffect(() => {
    if (typed.length < 16) { setGuess({ key: typed, ids: [] }); return; }
    let on = true;
    const done = (ids: string[]) => { if (on) setGuess({ key: typed, ids }); };
    Library.guessKey(typed).then((g) => done(g.filter((x) => main.some((y) => y.id === x)))).catch(() => done([]));
    return () => { on = false; };
  }, [typed]);
  const protocol = custom ? api : "";
  const forInput = JSON.stringify([p.id, protocol, base, model]);
  const notice = shown?.forInput === forInput && settled ? shown : null;
  const input = (): LLMInput => ({ id: now?.id || "", provider: p.id, name, api: protocol, base_url: base, model, api_key: key, reasoning_effort: effort, consent: "" });
  const turn = useRef(0), trying = useRef(0);
  const [attempt, retry] = useState(0);
  const fetchModels = useMemo(() => debounce((i: LLMInput, n: number) => {
    if (n !== turn.current) return;
    Library.llmModels(i).then((r) => {
      if (n !== turn.current) return;
      if (custom && r.base_url && r.base_url !== i.base_url) { setBase(r.base_url); setDraft((d) => (d === i.base_url ? r.base_url : d)); }
      setModels({ list: r.chat, error: r.error });
    }).catch((e) => { if (n === turn.current) setModels({ list: [], error: errText(e) }); });
  }, 300), []);
  useEffect(() => {
    const n = ++turn.current;
    setModels(null);
    if (ready && running && !scanning && known && fits) fetchModels(input(), n);
    return () => { turn.current++; };
  }, [base, api, typed, known, fits, ready, running, scanning, attempt]);
  useEffect(() => { if (p.api === "claude-cli" && !now && !model && models?.list[0]) setModel(models.list[0].id); }, [models]);
  // A late response must never describe a different address or model.
  useEffect(() => {
    let current = true;
    Library.llmNotice(p.id, protocol, base, model).then(r => {
      if (current) setShown({ ...r, base, forInput });
    }).catch(e => { if (current) fail(e); });
    return () => { current = false; };
  }, [forInput]);
  useEffect(() => {
    if (!custom) return;
    let current = true;
    Library.guessURL(base).then(id => { if (current) setIdentified({ base, id }); }).catch(() => {});
    return () => { current = false; };
  }, [base]);

  // Keep the mark while checking a saved endpoint, never after its address changes.
  const destination = shown?.base === base ? shown.reach : now?.base_url === base ? now.reach : undefined;
  const owner = !custom || !settled || invalid ? "" : isMagpie(destination) ? "magpie" : identified?.base === base ? identified.id : "";
  const whose = providers.find((x) => x.id === owner), theirs = !now && main.some((x) => x.id === owner);
  const called = custom ? (whose && brand(whose)) || host : brand(p);
  const tuned = !now || base !== (now.base_url || p.base_url) || api !== now.api || model !== now.model || effort !== now.reasoning_effort || !!typed;
  const agree = !now?.consent || notice?.scope !== now.consent;
  const dirty = tuned || name.trim() !== now?.name || agree;
  const save = async () => {
    if (!can || !notice?.scope) return;
    try {
      const after = await Library.saveLLM({ ...input(), consent: notice.scope });
      saved(after);
      loadStatus();
      const v = after.llms[after.llms.length - 1]!;
      if (now) toast(tr("已保存"));
      else if (after.llms.length === 1) toast(tr`已添加「${v.title}」`);
      else {
        toast(tr`已添加「${v.title}」`, { action: { label: tr("设为默认"), fn: async () => {
          try { saved(await Library.sortLLMs([v.id])); loadStatus(); toast(tr`已将「${v.title}」设为默认`); } catch (e) { fail(e); }
        } } });
      }
      close();
    } catch (e) { fail(e); }
  };
  const run = async () => {
    if (!can) return;
    if (dirty && !tuned) { await save(); return; } // existing destination, no new credentials
    // Another model or key picked meanwhile makes this answer no one's.
    const n = ++trying.current, mine = () => n === trying.current;
    setTest({ busy: true });
    try {
      const r = await Library.testLLM(input());
      if (!mine()) return;
      if (!r.ok) { setTest({ error: r.error }); return; }
      if (dirty) { setTest({}); await save(); } else setTest({ ok: tr`测试通过 · ${r.seconds} 秒` });
    } catch (e) { if (mine()) setTest({ error: errText(e) }); }
  };
  useEffect(() => {
    setTest({});
    return () => { trying.current++; };
  }, [draft, base, api, model, typed, effort, name]);
  const { keyBad, promptKey, keyError } = useKeyPrompt(models, !!typed || !!savedKey);
  const others = known && typed && (custom ? !base.trim() : !fits) ? guess.ids : [];
  const missingKey = p.need_key && !typed && !savedKey;
  const hint = missingKey ? tr("请填写 API Key") : !running && !scanning ? tr`${p.name} 未运行` : "";
  const can = ready && running && !keyBad && !others.length && !!notice?.scope && (!!model || p.api === "claude-cli" && now);
  const submit = test.error ? tr("重试") : agree ? (now ? tr("同意并保存") : tr("同意并添加")) : dirty ? tr("保存") : tr("测试");
  const keyPage = p.key_url ? p : whose?.key_url ? whose : null;

  const leave = () => { const b = draft.trim(); setDraft(b); setBase(b); };
  const url = html`<label class="lbl" for="svc-url">${tr("地址")}</label>
    <input id="svc-url" class="input" aria-invalid=${invalid} placeholder="https://example.com/v1" spellcheck=${false} autofocus=${custom && !now} value=${draft} onInput=${(e: Event) => {
      const next = value(e);
      if (origin && addressOf(next)?.origin !== origin) setKey("");
      setDraft(next);
    }} onBlur=${leave}
      onPaste=${(e: ClipboardEvent) => setTimeout(() => { const b = (e.target as HTMLInputElement).value.trim(); setDraft(b); setBase(b); })}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && leave()} />`;
  const title = html`<label class="lbl" for="svc-name">${tr("名称")}</label>
    <input id="svc-name" class="input" placeholder=${called || tr("可不填")} maxLength=${40} value=${name} onInput=${(e: Event) => setName(value(e))} />`;
  return html`<header class="svc-top">${!now && html`<button class="back" onClick=${back}><${Icon} of=${I.back} />${tr("其他服务")}</button>`}
      <h3><${Logo} id=${custom ? owner || "custom" : p.id} />${name.trim() || (custom ? (now ? called : p.name) : brand(p))}</h3></header>
    ${p.where === "cli" && !running && !scanning ? html`<div class="svc-off"><${Signal} tone="error" text=${p.where === "cli" ? tr`未找到 ${p.name}` : tr`${p.name} 未运行`} />
        <span class="dim">${p.where === "cli" ? tr`请先安装 ${p.name}` : tr`请打开 ${p.name}，然后重新检测`}</span>
        <button class="btn" onClick=${scan}><${Icon} of=${I.redo} />${tr("重新检测")}</button></div>`
      : html`<div class="form svc-form">
      ${custom && html`${url}${theirs && html`<span></span><div class="guess"><span class="dim">${tr("此地址属于")}</span><button class="btn sm" onClick=${() => pick(owner, key)}><${Logo} id=${owner} />${brand(whose!)}</button></div>`}`}
      ${(p.need_key || custom || (p.where === "local" && (more || !!typed || !!savedKey || promptKey))) && html`
        <label class="lbl" for="svc-key">API Key</label>
        <div class="row"><input id="svc-key" class="input grow" type="password" aria-invalid=${keyBad || others.length > 0} autofocus=${p.need_key && !savedKey} placeholder=${savedKey || (p.need_key || promptKey ? tr("粘贴 API Key") : tr("可不填"))} value=${key} onInput=${(e: Event) => setKey(value(e))} />
          ${keyPage && html`<button class="btn quiet" title=${tr`在浏览器中打开 ${keyPage.name} 的 API Key 页面`} onClick=${() => Library.openKeyPage(keyPage.id).catch(fail)}><${Icon} of=${I.external} />${tr("获取")}</button>`}</div>
        ${others.length > 0 && html`<span></span><div class="guess"><${Signal} tone="error" text=${tr("此 Key 可能属于")} />${others.map((g) => html`<button class="btn sm" onClick=${() => pick(g, key)}><${Logo} id=${g} />${brand(main.find((x) => x.id === g)!)}</button>`)}</div>`}`}
      ${!invalid && !others.length && (ready || hint || model) && html`<span class="lbl lbl-top">${tr("模型")}</span><${PickModel} models=${keyBad ? { list: [], error: keyError } : models}
        value=${model} set=${setModel} hint=${hint} fixed=${p.api === "claude-cli" && (!now || models?.list.some(m => m.id === model))}
        retry=${missingKey ? undefined : !running ? scan : () => retry(attempt + 1)} />`}
      ${custom && title}
      ${more && html`
        ${!custom && html`${title}${p.api !== "claude-cli" && url}`}
        ${custom && html`<label class="lbl" for="svc-api">${tr("接口格式")}</label>
          <select id="svc-api" class="input" value=${api} onChange=${(e: Event) => setAPI(value(e))}><option value="">OpenAI</option><option value="anthropic">Anthropic</option></select>`}
        ${(custom ? !api : p.api === "openai") && html`<label class="lbl" for="llm-effort">${tr("思考深度")}</label>
          <select id="llm-effort" class="input" value=${effort} title=${tr("越高越细致，耗时越长")} onChange=${(e: Event) => setEffort(value(e))}>
            <option value="">${tr("默认")}</option><option value="low">${tr("低")}</option><option value="high">${tr("高")}</option><option value="max">${tr("最高")}</option></select>`}`}
      ${!more && html`<span></span><div><button class="btn sm quiet svc-more" onClick=${() => setMore(true)}>${tr("更多选项")}<${Icon} of=${I.down} /></button></div>`}
    </div>`}
    ${running && notice && !invalid && (ready || !custom) && !others.length && html`<${Privacy} key=${notice.scope} what="llm" reach=${notice.reach} accepted=${!agree} />`}
    ${running && invalid && html`<p class="svc-err" role="alert"><${Signal} tone="error" text=${tr("地址无效")} /></p>`}
    ${test.error && html`<p class="svc-err" data-tone="error" role="alert"><${Icon} of=${I.error} /><span class="grow">${test.error}</span>${dirty && can && html`<button class="btn sm quiet" onClick=${save}>${agree ? tr("同意并保存") : tr("仍然保存")}</button>`}</p>`}
    <div class="acts">${test.ok && html`<${Signal} tone="good" text=${test.ok} />`}
      <button class="btn" onClick=${close}>${dirty ? tr("取消") : tr("完成")}</button>
      ${running && html`<button class="btn primary" disabled=${!can || !!test.busy} onClick=${run}>${test.busy && html`<${Icon} of=${I.loader} spin />`}${test.busy ? tr("正在测试") : submit}</button>`}</div>`;
}

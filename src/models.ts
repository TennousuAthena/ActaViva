// 设置 › 模型: which service transcribes, which writes notes and answers.
// Opening the tab looks for the services running on this Mac; a pasted key
// that belongs to another service says so.
import { html } from "htm/preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import { Library, type Found, type ModelInfo, type Provider, type PublicSettings, type TestResult } from "./mygo";
import { I, Icon } from "./icons";
import { Logo } from "./logos";
import { debounce, errText, fail, loadStatus, toast, trunc, value } from "./ui";

type What = "asr" | "llm";
type Scan = Record<string, Found> | null;

export function ModelsPanel({ s, saved }: { s: PublicSettings; saved: (p: PublicSettings) => void }) {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [found, setFound] = useState<Scan>(null);
  const scan = () => {
    setFound(null);
    Library.detectServices().then((fs) => setFound(Object.fromEntries(fs.map((f) => [f.provider, f])))).catch(() => setFound({}));
  };
  useEffect(() => { Library.providers().then(setProviders).catch(fail); scan(); }, []);
  if (!providers.length) return html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`;
  return html`
    <div class="scan-row"><button class="btn sm quiet" disabled=${found === null} onClick=${scan}>
      <${Icon} of=${found === null ? I.loader : I.radar} spin=${found === null} />${found === null ? "扫描中" : "扫描本机"}</button></div>
    <${Service} what="asr" s=${s} providers=${providers} found=${found} saved=${saved} />
    <${Service} what="llm" s=${s} providers=${providers} found=${found} saved=${saved} />`;
}

const isLocal = (p: Provider, base: string) => p.where === "local" || /^https?:\/\/(127\.0\.0\.1|localhost|\[::1\])(:|\/|$)/.test(base);

function Service({ what, s, providers, found, saved }: { what: What; s: PublicSettings; providers: Provider[]; found: Scan; saved: (p: PublicSettings) => void }) {
  const cur = what === "asr" ? s.asr : s.llm;
  const list = providers.filter((p) => (what === "asr" ? p.asr : p.chat));
  const [pid, setPid] = useState(cur.provider);
  const p = list.find((x) => x.id === pid) || list[0]!;
  const [base, setBase] = useState(cur.base_url);
  const [model, setModel] = useState(cur.model);
  const [key, setKey] = useState("");
  const [effort, setEffort] = useState(what === "llm" ? s.llm.reasoning_effort : "");
  // The language recordings are in goes with transcription (it's kept with the general settings).
  const [lang, setLang] = useState(s.language);
  const [models, setModels] = useState<{ list: ModelInfo[]; error: string } | null>(null);
  // The services a typed key's shape fits, and the key they were told for.
  const [guess, setGuess] = useState<{ key: string; ids: string[] }>({ key: "", ids: [] });
  const [test, setTest] = useState<(TestResult & { busy?: boolean }) | null>(null);
  const [editURL, setEditURL] = useState(false);
  // A service just picked starts on its first model; the saved one keeps its own, even "default".
  const [picked, setPicked] = useState(false);
  const fetchModels = useMemo(() => debounce((id: string, b: string, k: string) => {
    Library.listModels(id, b, k).then((r) => setModels({ list: what === "asr" ? r.asr : r.chat, error: r.error })).catch((e) => setModels({ list: [], error: errText(e) }));
  }, 350), [what]);
  // A typed key is tried on the picked service only once its shape is known
  // to fit: a key that is another service's is never sent here.
  const typed = key.trim();
  const known = guess.key === typed;
  const fits = known && (guess.ids.length === 0 || guess.ids.includes(pid));
  useEffect(() => {
    if (typed && !known) return;
    setModels(null);
    fetchModels(pid, base, fits ? typed : "");
  }, [pid, base, typed, known, fits]);
  useEffect(() => { if (picked && models && !model && models.list[0]) setModel(models.list[0].id); }, [models]);
  const pick = (id: string) => {
    if (id === pid) return;
    const np = list.find((x) => x.id === id)!;
    setPid(id); setKey(""); setGuess({ key: "", ids: [] }); setTest(null); setEditURL(false); setPicked(id !== cur.provider);
    setBase(id === cur.provider ? cur.base_url : np.base_url);
    setModel(id === cur.provider ? cur.model : "");
  };
  const typeKey = (v: string) => {
    setKey(v);
    const k = v.trim();
    if (k.length < 16) { setGuess({ key: k, ids: [] }); return; }
    Library.guessKey(k).then((g) => setGuess({ key: k, ids: g.filter((x) => list.some((y) => y.id === x)) })).catch(() => setGuess({ key: k, ids: [] }));
  };
  const input = () => ({ provider: pid, base_url: base, model, api_key: key, clear_key: false, reasoning_effort: effort });
  const save = async () => {
    try {
      if (what === "asr" && lang !== s.language) {
        await Library.saveSettings({ owner_name: s.owner_name, owner_aliases: s.owner_aliases, language: lang, export_folder: s.export_folder, watch_folders: s.watch_folders });
      }
      saved(what === "asr" ? await Library.saveASR(input()) : await Library.saveLLM(input()));
      setKey("");
      toast("存好了");
      loadStatus();
    } catch (e) { fail(e); }
  };
  const runTest = async () => {
    setTest({ ok: false, seconds: 0, reply: "", error: "", busy: true });
    try { setTest(what === "asr" ? await Library.testASR(input()) : await Library.testLLM(input())); } catch (e) { setTest({ ok: false, seconds: 0, reply: "", error: errText(e) }); }
  };
  const dirty = pid !== cur.provider || base !== cur.base_url || model !== cur.model || !!key.trim() || (what === "llm" && effort !== s.llm.reasoning_effort)
    || (what === "asr" && lang !== s.language);
  const local = isLocal(p, base);
  const savedKey = s.keys[pid];
  const keyBad = models?.error === "key 不对" || models?.error === "API Key 不对";
  const name = (id: string) => list.find((x) => x.id === id)?.name || id;
  const tile = (x: Provider) => {
    const f = found?.[x.id];
    const state = x.where === "local" || x.where === "cli" ? (found === null ? "" : f?.up ? " up" : " off") : "";
    return html`<button class=${"prov" + (x.id === pid ? " on" : "") + state} aria-pressed=${x.id === pid} onClick=${() => pick(x.id)}
        title=${state === " up" ? "在运行" : state === " off" ? "没开" : s.keys[x.id] ? "已填 API Key" : x.name}>
      <${Logo} id=${x.id} /><span>${x.name}</span>${s.keys[x.id] && x.where === "cloud" && html`<${Icon} of=${I.key} />`}</button>`;
  };
  const near = list.filter((x) => x.where === "local" || x.where === "cli"), far = list.filter((x) => x.where === "cloud" || x.where === "custom");
  return html`<section class="set">
    <h2 class="sec-h"><${Icon} of=${what === "asr" ? I.asr : I.ai} />${what === "asr" ? "转写" : "大模型"}
      ${what === "asr" && html`<span class=${"where" + (local ? "" : " out")} title=${local ? "音频不出这台 Mac" : "音频会上传到 " + p.name}>
        <${Icon} of=${local ? I.local : I.cloud} />${local ? "音频不上传" : "会上传音频"}</span>`}</h2>
    <div class="provs"><span class="provs-where" title="本机"><${Icon} of=${I.local} /></span><div class="provs-list">${near.map(tile)}</div></div>
    <div class="provs"><span class="provs-where" title="云端"><${Icon} of=${I.cloud} /></span><div class="provs-list">${far.map(tile)}</div></div>
    <div class="form">
      <label class="lbl" for=${what + "-model"}>模型</label>
      <div class="row">
        <input id=${what + "-model"} class="input grow" list=${what + "-models"} placeholder=${pid === cur.provider && !cur.model ? "默认" : "模型名"} value=${model} onInput=${(e: Event) => setModel(value(e))} />
        <datalist id=${what + "-models"}>${(models?.list || []).map((m) => html`<option value=${m.id}>${m.label || ""}</option>`)}</datalist>
        ${models === null && html`<${Icon} of=${I.loader} spin />`}
      </div>
      ${what === "asr" && html`
        <label class="lbl" for="asr-lang">录音语言</label>
        <select id="asr-lang" class="input" value=${lang} onChange=${(e: Event) => setLang(value(e))}>
          ${[["Chinese", "中文"], ["English", "英文"], ["Cantonese", "粤语"], ["Japanese", "日语"], ["Korean", "韩语"], ["auto", "自动认"]].map(([v, l]) => html`<option value=${v}>${l}</option>`)}
        </select>`}
      ${p.need_key && html`
        <label class="lbl" for=${what + "-key"}>API Key</label>
        <div class="row">
          <input id=${what + "-key"} class=${"input grow" + (keyBad ? " bad" : "")} type="password" placeholder=${savedKey || "粘贴 API Key"} value=${key}
            onInput=${(e: Event) => typeKey(value(e))} />
          ${p.key_url && html`<button class="btn quiet" onClick=${() => Library.openKeyPage(pid).catch(fail)}><${Icon} of=${I.external} />获取</button>`}
        </div>
        ${(keyBad || (known && !fits)) && html`<span></span><div class="guess">
          ${known && !fits ? html`<span class="dim">这个 Key 像是</span>${guess.ids.map((g) => html`<button class="btn sm" onClick=${() => { const k = key; pick(g); typeKey(k); }}><${Logo} id=${g} />${name(g)}</button>`)}`
            : html`<span class="warn"><${Icon} of=${I.alert} />API Key 不对</span>`}
        </div>`}`}
      ${p.api !== "claude-cli" && (p.where !== "cloud" || editURL) && html`
        <label class="lbl" for=${what + "-url"}>地址</label>
        <input id=${what + "-url"} class="input" placeholder="http://127.0.0.1:8080/v1" value=${base} onInput=${(e: Event) => setBase(value(e))} />`}
      ${what === "llm" && p.api === "openai" && html`
        <label class="lbl" for="llm-effort">思考深度</label>
        <select id="llm-effort" class="input" value=${effort} title="越高越细，也越慢" onChange=${(e: Event) => setEffort(value(e))}>
          <option value="">默认</option><option value="low">低</option><option value="high">高</option><option value="max">最高</option>
        </select>`}
      <span></span>
      <div class="form-acts">
        <button class="btn primary" disabled=${!dirty} onClick=${save}>保存</button>
        <button class="btn" disabled=${!!test?.busy} onClick=${runTest}>${test?.busy && html`<${Icon} of=${I.loader} spin />`}测一下</button>
        ${test && !test.busy && (test.ok
          ? html`<span class="ok" title=${test.reply}><${Icon} of=${I.check} />通了 · ${test.seconds} 秒${what === "asr" && test.reply ? `「${trunc(test.reply, 10)}」` : ""}</span>`
          : html`<span class="warn" title=${test.error}><${Icon} of=${I.alert} />${trunc(test.error, 40)}</span>`)}
        <span class="grow"></span>
        ${p.where === "cloud" && !editURL && html`<button class="btn sm quiet" onClick=${() => setEditURL(true)}>改地址</button>`}
      </div>
    </div>
  </section>`;
}

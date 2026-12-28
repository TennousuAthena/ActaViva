// 设置 › Agent: what agents may do with the library through MCP, and the
// configuration that connects one: by a command it starts, or over the
// network (service_agent.go).
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type AgentNetwork } from "./mygo";
import { I, Icon } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { confirmBox, copyText, fail, Modal, toast, value } from "./ui";
import { tr } from "./i18n";
import { Signal } from "./service";

const MODES: [string, string, string][] = [
  ["", tr("查阅和管理"), tr("可搜索、阅读、导入、整理和修改原文，不能删除录音")],
  ["read", tr("仅查阅"), tr("可搜索和阅读")],
  ["off", tr("停用"), ""],
];
const WAYS: [string, string][] = [["command", tr("命令行")], ["network", tr("网络")]];
const SCOPES: [string, string][] = [["", tr("仅本机")], ["lan", tr("局域网")], ["off", tr("关闭@@状态")]];

/** One of a few, as chips. */
function Pick({ label, of, now, pick }: { label: string; of: [string, string, ...unknown[]][]; now: string; pick: (k: string) => void }) {
  return html`<div class="seg wrap" role="radiogroup" aria-label=${label}>${of.map(([k, name]) => html`<button class=${"chip" + (now === k ? " on" : "")} role="radio"
    aria-checked=${now === k ? "true" : "false"} onClick=${() => { if (now !== k) pick(k); }}>${name}</button>`)}</div>`;
}

/** The configuration to paste into an agent. */
function Config({ code, copy, children }: { code: string; copy: () => void; children?: unknown }) {
  return html`<div class="config"><pre class="selectable">${code}</pre>
    <div class="config-acts"><button class="btn sm quiet" onClick=${copy}><${Icon} of=${I.copy} />${tr("复制")}</button>${children}</div></div>`;
}

export function AgentPanel({ mode, saved }: { mode: string; saved: (mode: string) => void }) {
  const [way, setWay] = useState("command");
  const set = async (m: string) => {
    try { await Library.setAgentAccess(m); saved(m); toast(tr("已保存")); } catch (e) { fail(e); }
  };
  const about = MODES.find(([k]) => k === mode)?.[2];
  return html`<section class="set">
      <h2 class="sec-h"><${Icon} of=${I.key} />${tr("权限")}</h2>
      <${Pick} label=${tr("权限")} of=${MODES} now=${mode} pick=${set} />
      ${about && html`<p class="agent-note">${about}<br /><${Signal} tone="info" text=${tr("读取的内容会发送至 Agent 所用的模型")} /></p>`}
    </section>
    ${mode !== "off" && html`<section class="set">
      <div class="sec-row"><h2 class="sec-h agent-h"><${Icon} of=${I.agent} />${tr("连接")}</h2><${Pick} label=${tr("连接方式")} of=${WAYS} now=${way} pick=${setWay} /></div>
      ${way === "command" ? html`<${ByCommand} />` : html`<${ByNetwork} />`}
    </section>`}`;
}

function ByCommand() {
  const [code, setCode] = useState("");
  useEffect(() => { Library.agentConfig().then(setCode).catch(fail); }, []);
  return code && html`<${Config} code=${code} copy=${() => copyText(code)} />`;
}

/** Over HTTP. The key stays masked here: Go puts it on the clipboard. */
function ByNetwork() {
  const [net, setNet] = useState<AgentNetwork | null>(null);
  const [host, setHost] = useState("");
  const [code, setCode] = useState("");
  const [menu, setMenu] = useState<{ el: HTMLElement; items: MenuItem[] } | null>(null);
  const [porting, setPorting] = useState(false);
  const show = (n: AgentNetwork) => { setNet(n); setHost((h) => (n.hosts.includes(h) ? h : n.hosts[0]!)); };
  useEffect(() => { Library.agentNetwork().then(show).catch(fail); }, []);
  useEffect(() => { if (host) Library.agentNetworkConfig(host).then(setCode).catch(fail); }, [host, net?.port, net?.key_hint]);
  if (!net) return null;
  const save = async (mode: string, port: number) => {
    try { const n = await Library.setAgentNetwork(mode, port); show(n); if (!n.error) toast(tr("已保存")); return true; } catch (e) { fail(e); return false; }
  };
  const copied = (p: Promise<unknown>) => { p.then(() => toast(tr("已复制")), fail); };
  const reset = async () => {
    if (!(await confirmBox(tr("更换密钥？"), tr("更换"), tr("已连接的 Agent 需要重新配置"), true))) return;
    try { show(await Library.resetAgentKey()); toast(tr("已更换")); } catch (e) { fail(e); }
  };
  const open = (e: MouseEvent, items: MenuItem[]) => setMenu(menu ? null : { el: e.currentTarget as HTMLElement, items });
  const more: MenuItem[] = [
    { label: tr("复制密钥"), icon: I.key, run: () => copied(Library.copyAgentKey()) },
    { label: tr("更换密钥…"), icon: I.redo, run: reset },
    { label: tr("更改端口…"), icon: I.rename, gap: true, run: () => setPorting(true) },
  ];
  return html`<div>
    <div class="row wrap agent-net"><${Pick} label=${tr("访问范围")} of=${SCOPES} now=${net.mode} pick=${(k: string) => save(k, net.port)} /><span class="grow"></span>
      ${net.mode !== "off" && net.hosts.length > 1 && html`<button class="chip" title=${tr("地址")} aria-haspopup="menu" onClick=${(e: MouseEvent) => open(e, net.hosts.map((h) => ({ label: h, checked: h === host, run: () => setHost(h) })))}>
        ${host}<${Icon} of=${I.down} /></button>`}</div>
    ${net.error && html`<p class="agent-note warned" role="alert"><${Signal} tone="error" text=${net.error} /><button class="btn sm quiet" onClick=${() => setPorting(true)}>${tr("更改端口…")}</button></p>`}
    ${net.mode !== "off" && code && html`<${Config} code=${code} copy=${() => copied(Library.copyAgentNetworkConfig(host))}>
      <button class="ibtn" aria-label=${tr("更多")} aria-haspopup="menu" onClick=${(e: MouseEvent) => open(e, more)}><${Icon} of=${I.more} /></button></${Config}>`}
    ${net.mode === "lan" && html`<p class="agent-note"><${Signal} tone="error" text=${tr("传输未加密，请仅在可信网络中使用")} /></p>`}
    ${menu && html`<${Menu} anchor=${menu.el} items=${menu.items} onClose=${() => setMenu(null)} />`}
    ${porting && html`<${Port} now=${net.port} close=${() => setPorting(false)} save=${(p: number) => save(net.mode, p)} />`}
  </div>`;
}

function Port({ now, close, save }: { now: number; close: () => void; save: (port: number) => Promise<boolean> }) {
  const [v, setV] = useState(String(now));
  const port = /^\d+$/.test(v.trim()) ? +v.trim() : 0;
  const ok = port > 0 && port !== now;
  const go = async () => { if (ok && (await save(port))) close(); };
  return html`<${Modal} title=${tr("更改端口")} onClose=${close}>
    <input class="input" autofocus inputmode="numeric" aria-label=${tr("端口")} value=${v} onInput=${(e: Event) => setV(value(e))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && go()} />
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!ok} onClick=${go}>${tr("更改")}</button></div>
  </${Modal}>`;
}

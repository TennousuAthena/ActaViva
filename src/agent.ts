// 设置 › Agent: what agents may do with the library through MCP, and how to
// connect one: by a command it starts, or over the network (service_agent.go).
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type AgentNetwork, type AgentSetup } from "./mygo";
import { I, Icon } from "./icons";
import { confirmBox, copyText, fail, toast, value } from "./ui";

const MODES: [string, string, string][] = [
  ["", "查阅和管理", "搜索、阅读，以及导入、整理和修改原文；不能删除录音"],
  ["read", "仅查阅", "搜索和阅读"],
  ["off", "停用", ""],
];

const SCOPES: [string, string][] = [["", "仅本机"], ["lan", "局域网"], ["off", "关闭"]];

/** Something to paste elsewhere, with its copy button. */
function Snippet({ name, code, copy }: { name: string; code: string; copy: () => void }) {
  return html`<div class="cmd">
    <div class="cmd-h"><b class="grow">${name}</b><button class="btn sm quiet" aria-label=${`复制 ${name}`} onClick=${copy}><${Icon} of=${I.copy} />复制</button></div>
    <pre class="selectable">${code}</pre></div>`;
}

export function AgentPanel({ mode, saved }: { mode: string; saved: (mode: string) => void }) {
  const [way, setWay] = useState("command");
  const set = async (m: string) => {
    if (m === mode) return;
    try { await Library.setAgentAccess(m); saved(m); toast("已保存"); } catch (e) { fail(e); }
  };
  const about = MODES.find(([k]) => k === mode)?.[2];
  return html`<section class="set">
      <h2 class="sec-h"><${Icon} of=${I.key} />权限</h2>
      <div class="seg wrap" role="radiogroup" aria-label="权限">${MODES.map(([k, label]) => html`<button class=${"chip" + (mode === k ? " on" : "")} role="radio"
        aria-checked=${mode === k ? "true" : "false"} onClick=${() => set(k)}>${label}</button>`)}</div>
      ${about && html`<p class="agent-note">${about}</p>`}
    </section>
    ${mode !== "off" && html`<section class="set">
      <h2 class="sec-h"><${Icon} of=${I.agent} />连接</h2>
      <p class="agent-note first"><${Icon} of=${I.alert} />Agent 读取的原文和纪要会发送至其所用的模型</p>
      <div class="seg ways" role="tablist">
        <button class=${"chip" + (way === "command" ? " on" : "")} role="tab" aria-selected=${way === "command"} title="由 Agent 启动，应用无需运行" onClick=${() => setWay("command")}><${Icon} of=${I.terminal} />命令行</button>
        <button class=${"chip" + (way === "network" ? " on" : "")} role="tab" aria-selected=${way === "network"} title="应用运行时可用" onClick=${() => setWay("network")}><${Icon} of=${I.network} />网络</button>
      </div>
      ${way === "command" ? html`<${ByCommand} />` : html`<${ByNetwork} />`}
    </section>`}`;
}

function ByCommand() {
  const [x, setX] = useState<AgentSetup | null>(null);
  useEffect(() => { Library.agentSetup().then(setX).catch(fail); }, []);
  if (!x) return null;
  const row = (name: string, code: string) => html`<${Snippet} name=${name} code=${code} copy=${() => copyText(code)} />`;
  return html`<div>${row("Claude Code", x.claude)}${row("Codex", x.codex)}${row("其他（MCP 配置）", x.json)}</div>`;
}

/** Over HTTP. The key stays masked here: Go puts it on the clipboard. */
function ByNetwork() {
  const [net, setNet] = useState<AgentNetwork | null>(null);
  const [host, setHost] = useState("");
  const [x, setX] = useState<AgentSetup | null>(null);
  const show = (n: AgentNetwork) => { setNet(n); setHost((h) => (n.hosts.includes(h) ? h : n.hosts[0]!)); };
  useEffect(() => { Library.agentNetwork().then(show).catch(fail); }, []);
  useEffect(() => { if (host) Library.agentNetworkSetup(host).then(setX).catch(fail); }, [host, net?.port, net?.key_hint]);
  if (!net) return null;
  const save = async (mode: string, port: number) => {
    try { const n = await Library.setAgentNetwork(mode, port); show(n); if (!n.error) toast("已保存"); } catch (e) { fail(e); Library.agentNetwork().then(show).catch(() => {}); }
  };
  const setPort = (e: Event) => {
    const p = +value(e).trim();
    if (p === net.port) return;
    if (Number.isInteger(p) && p > 0) save(net.mode, p);
    else (e.target as HTMLInputElement).value = String(net.port);
  };
  const copy = (what: string) => { Library.copyAgentSetup(host, what).then(() => toast("已复制"), fail); };
  const reset = async () => {
    if (!(await confirmBox("更换密钥？", "更换", "已连接的 Agent 需要重新配置", true))) return;
    try { show(await Library.resetAgentKey()); toast("已更换"); } catch (e) { fail(e); }
  };
  const on = net.mode !== "off";
  return html`<div>
    <div class="form agent-net">
      <span class="lbl">访问范围</span>
      <div class="seg wrap" role="radiogroup" aria-label="访问范围">${SCOPES.map(([k, label]) => html`<button class=${"chip" + (net.mode === k ? " on" : "")} role="radio"
        aria-checked=${net.mode === k ? "true" : "false"} onClick=${() => { if (net.mode !== k) save(k, net.port); }}>${label}</button>`)}</div>
      ${on && html`
        ${net.mode === "lan" && html`<span></span><span class="agent-note bare"><${Icon} of=${I.alert} />传输未加密，请仅在可信网络中使用</span>`}
        ${net.hosts.length > 1 && html`<span class="lbl">地址</span>
          <div class="seg wrap" role="radiogroup" aria-label="地址">${net.hosts.map((h) => html`<button class=${"chip mono" + (host === h ? " on" : "")} role="radio"
            aria-checked=${host === h ? "true" : "false"} onClick=${() => setHost(h)}>${h}</button>`)}</div>`}
        <label class="lbl" for="agent-port">端口</label>
        <div class="row"><input id="agent-port" class="input port" inputmode="numeric" value=${net.port} key=${net.port} onBlur=${setPort}
          onKeyDown=${(e: KeyboardEvent) => { if (e.key === "Enter") (e.target as HTMLInputElement).blur(); }} />
          ${net.error && html`<span class="warn"><${Icon} of=${I.alert} />${net.error}</span>`}</div>
        <span class="lbl">密钥</span>
        <div class="row"><span class="path">${net.key_hint}</span>
          <button class="btn sm quiet" onClick=${() => copy("key")}><${Icon} of=${I.copy} />复制</button>
          <button class="btn sm quiet" onClick=${reset}><${Icon} of=${I.redo} />更换…</button></div>`}
    </div>
    ${on && x && html`<${Snippet} name="Claude Code" code=${x.claude} copy=${() => copy("claude")} />
      <${Snippet} name="Codex（~/.codex/config.toml）" code=${x.codex} copy=${() => copy("codex")} />
      <${Snippet} name="其他（MCP 配置）" code=${x.json} copy=${() => copy("json")} />`}
  </div>`;
}

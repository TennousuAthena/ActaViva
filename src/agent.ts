// 设置 › Agent: what agents on this Mac may do with the library through
// MCP, and the commands that connect them.
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type AgentSetup } from "./mygo";
import { I, Icon } from "./icons";
import { copyText, fail, toast } from "./ui";

const MODES: [string, string, string][] = [
  ["", "查阅和管理", "搜索、阅读，以及导入、整理和修改原文；不能删除录音"],
  ["read", "仅查阅", "搜索和阅读"],
  ["off", "停用", ""],
];

export function AgentPanel({ mode, saved }: { mode: string; saved: (mode: string) => void }) {
  const [setup, setSetup] = useState<AgentSetup | null>(null);
  useEffect(() => { Library.agentSetup().then(setSetup).catch(fail); }, []);
  const set = async (m: string) => {
    if (m === mode) return;
    try { await Library.setAgentAccess(m); saved(m); toast("已保存"); } catch (e) { fail(e); }
  };
  const row = (name: string, code: string) => html`<div class="cmd">
    <div class="cmd-h"><b class="grow">${name}</b><button class="btn sm quiet" onClick=${() => copyText(code)}><${Icon} of=${I.copy} />复制</button></div>
    <pre class="selectable">${code}</pre></div>`;
  const about = MODES.find(([k]) => k === mode)?.[2];
  return html`<section class="set">
      <h2 class="sec-h"><${Icon} of=${I.key} />权限</h2>
      <div class="seg wrap" role="radiogroup" aria-label="权限">${MODES.map(([k, label]) => html`<button class=${"chip" + (mode === k ? " on" : "")} role="radio"
        aria-checked=${mode === k ? "true" : "false"} onClick=${() => set(k)}>${label}</button>`)}</div>
      ${about && html`<p class="agent-note">${about}</p>`}
    </section>
    ${mode !== "off" && setup && html`<section class="set">
      <h2 class="sec-h"><${Icon} of=${I.agent} />连接</h2>
      <p class="agent-note first"><${Icon} of=${I.alert} />Agent 读取的原文和纪要会发送至其所用的模型</p>
      ${row("Claude Code", setup.claude)}${row("Codex", setup.codex)}${row("其他（MCP 配置）", setup.json)}
    </section>`}`;
}

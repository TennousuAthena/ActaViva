import { useState } from 'preact/hooks';
import ArrowUpRight from 'reicon-preact/icons/ArrowUpRight';
import TerminalSquare from 'reicon-preact/icons/TerminalSquare';
import Plug from 'reicon-preact/icons/Plug';
import Puzzle from 'reicon-preact/icons/Puzzle';
import { Icon } from '../src/icons';
import { links, tr } from './site';
import { Accent } from './accent';

const options = [
  {
    name: 'CLI', icon: TerminalSquare, format: 'shell',
    description: tr('桌面版自带命令行。用脚本批量导入录音、转写和整理笔记，也可以在终端里搜索录音、列出待办。',
      '桌面版內建命令列。用指令碼批次匯入錄音、轉錄並整理筆記，也能在終端機搜尋錄音、列出待辦。',
      'Use the desktop CLI to script imports, transcription and notes. Search recordings or list open tasks right in the terminal.'),
    href: links.cli, link: tr('命令行文档', '命令列文件', 'CLI reference'),
    example: tr('# 搜索录音\nactaviva search "用户访谈"\n\n# 查看待办\nactaviva todos',
      '# 搜尋錄音\nactaviva search "使用者訪談"\n\n# 查看待辦\nactaviva todos',
      '# Search recordings\nactaviva search "interview"\n\n# List open tasks\nactaviva todos'),
  },
  {
    name: 'MCP', icon: Plug, format: 'stdio · JSON',
    description: tr('让 Agent 查找录音、核对原文、整理待办。在「设置 → Agent」里选择仅查阅或允许管理，再把配置复制到客户端。Agent 使用的模型可能收到它查阅的内容。',
      '讓 Agent 搜尋錄音、核對逐字稿、整理待辦。在「設定 → Agent」選擇僅查閱或允許管理，再將設定複製到用戶端。Agent 使用的模型可能收到它查閱的內容。',
      'Let an agent find recordings, check transcripts and collect tasks. In Settings → Agent, choose read-only or management access and copy the configuration to your client. Its model may receive what it reads.'),
    href: links.mcp, link: tr('连接 MCP 客户端', '連接 MCP 用戶端', 'Connect an MCP client'),
    example: '{\n  "mcpServers": {\n    "actaviva": {\n      "command": "actaviva",\n      "args": ["mcp"]\n    }\n  }\n}',
  },
  {
    name: 'Skill', icon: Puzzle, format: tr('指令示例', '指令範例', 'Example prompt'),
    description: tr('把每周整理会议的步骤写进 Skill。只要告诉 Agent 你关心的主题，它就能从多场会议里汇总决定和待办，为每一项附上原文出处。',
      '把每週整理會議的步驟寫進 Skill。只要告訴 Agent 你關心的主題，它就能從多場會議中彙整決定與待辦，為每一項附上逐字稿出處。',
      'A planned Skill will help your agent prepare a weekly recap. Give it a topic and it will collect decisions and action items across meetings, citing each source.'),
    example: tr('整理本周关于官网上线的讨论。\n\n列出已确认的决定、负责人和截止日期。\n每条决定都附上会议和发言时间。',
      '整理本週關於官網上線的討論。\n\n列出已確認的決定、負責人和截止日期。\n每項決定都附上會議和發言時間。',
      'Review this week’s launch meetings.\n\nList decisions, owners and due dates.\nCite the meeting and timestamp for each decision.'),
  },
] as const;

export function Integrations() {
  const [selected, setSelected] = useState<(typeof options)[number]>(options[0]);
  return <section class="integrations" id="integrations">
    <div class="content">
      <h2><Accent text={tr('接入你的[工作流]。', '接入你的[工作流程]。', 'Fits your [workflow].')} /></h2>
      <div class="tools" role="group" aria-label={tr('工具接入', '工具整合', 'Integrations')}>
        {options.map(option => <button key={option.name} aria-pressed={selected === option} onClick={() => setSelected(option)}>
          <Icon of={option.icon} />{option.name}
          {option.name === 'Skill' && <small>{tr('预告', '預告', 'Preview')}</small>}
        </button>)}
      </div>
      <div class="integration-copy" aria-live="polite">
        <p>{selected.description}</p>
        {'link' in selected ? <a class="more" href={selected.href}>{selected.link}<Icon of={ArrowUpRight} /></a> :
          <strong class="planned">{tr('即将推出', '即將推出', 'Coming soon')}</strong>}
      </div>
      <figure class="terminal" key={selected.name}>
        <figcaption><span aria-hidden="true" />{selected.format}</figcaption>
        <pre><code>{selected.example.split('\n').map((line, i) =>
          <span key={i} class={line.startsWith('#') ? 'comment' : ''}>{line}{'\n'}</span>)}</code></pre>
      </figure>
    </div>
  </section>;
}

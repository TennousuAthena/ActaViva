import { html } from "htm/preact";
import { memo } from "preact/compat";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { I, Icon } from "./icons";
import { tr } from "./i18n";
import { clock } from "./ui";
import type { LiveBranch, LivePoint } from "./mygo";

export type Jump = (point: LivePoint) => void;

// MyGo can send the zero value of an optional number. Only an index after
// the cited line extends the range. Multiple points may quote one line.
export const through = (p: LivePoint) => Math.max(p.index, p.through ?? 0);
export const samePoint = (p: LivePoint, selected?: LivePoint | null) =>
  selected?.index === p.index && p.text === selected.text;

type TreeProps = {
  topics: LiveBranch[];
  jump: Jump;
  live?: boolean;
  selected?: LivePoint | null;
  source?: (p: LivePoint) => string;
};

// Nothing is rasterized. Text stays at reading size when the window or a
// label changes. The only drawing is the set of curves between buttons.
const Wires = memo(function Wires({ count }: { count: number }) {
  const svg = useRef<SVGSVGElement>(null);
  useLayoutEffect(() => {
    const lines = svg.current!, row = lines.parentElement!;
    const title = row.querySelector<HTMLElement>(".branch-head")!;
    const leaves = Array.from(row.querySelectorAll<HTMLElement>(".topic-leaf"));
    const draw = () => {
      if (!row.offsetWidth) return;
      const y = title.offsetTop + title.offsetHeight / 2;
      let path = "";
      for (const leaf of leaves) {
        const left = leaf.offsetLeft < title.offsetLeft;
        const x = title.offsetLeft + (left ? 0 : title.offsetWidth);
        const end = leaf.offsetLeft + (left ? leaf.offsetWidth : 0);
        const mid = (x + end) / 2, to = leaf.offsetTop + leaf.offsetHeight / 2;
        path += `M${x},${y}C${mid},${y} ${mid},${to} ${end},${to}`;
      }
      lines.firstElementChild?.setAttribute("d", path);
    };
    const observer = new ResizeObserver(draw);
    for (const item of [row, title, ...leaves]) observer.observe(item);
    draw();
    return () => observer.disconnect();
  }, [count]);
  return html`<svg class="topic-wires" ref=${svg} aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.5" /></svg>`;
});

const kindLabel = (kind?: string) => kind === "decision" ? tr("决定@@导图") : kind === "action" ? tr("待办@@导图") : kind === "question" ? tr("问题@@导图") : "";

// The same node seeks to the recording time after saving and to the precise
// utterance while live. A spoken introduction is already the parent node.
export function TopicTree({ topics, jump, live, selected, source }: TreeProps) {
  const [folded, fold] = useState<string[]>([]);
  const seen = new Map<number, number>();
  let activeTopic: LiveBranch | undefined, latest = -1;
  if (live) for (const topic of topics) for (const point of topic.points) {
    const index = through(point);
    if (index >= latest) { latest = index; activeTopic = topic; }
  }
  return html`<div class="topic-tree">
    ${topics.map((t, i) => {
      const first = t.points?.[0];
      if (!first) return null;
      // An AI edit can rename a branch. Keep folds by source, not by title.
      const ordinal = seen.get(first.index) || 0;
      seen.set(first.index, ordinal + 1);
      const key = first.index + ":" + ordinal, open = !folded.includes(key);
      const active = t === activeTopic;
      const leaves = t.points.filter(p => p.kind !== "subject");
      const toggle = () => fold(open ? [...folded, key] : folded.filter(x => x !== key));
      return html`<section class=${"topic-arm" + (i % 2 ? " west" : "") + (active ? " current" : "") + (!open || !leaves.length ? " folded" : "")} key=${key}>
        <div class="branch-head">
          <button class="topic-label" onClick=${leaves.length ? toggle : () => jump(first)}
            aria-expanded=${leaves.length ? String(open) : undefined}>
            <span>${t.title}</span>${leaves.length > 0 && html`<${Icon} of=${open ? I.down : I.sub} />`}
          </button>
          <button class="branch-start" title=${source?.(first)} onClick=${() => jump(first)}>
            <time>${clock(first.start)}</time>${!open && html`<span>${tr`${leaves.length} 个要点`}</span>`}
          </button>
        </div>
        ${open && leaves.length > 0 && html`<${Wires} count=${leaves.length} />
          <div class="topic-leaves">${leaves.map((pt, n) => {
            const label = pt.label || kindLabel(pt.kind);
            return html`<button key=${n} class=${"topic-leaf" + (samePoint(pt, selected) ? " selected" : "")}
              title=${source?.(pt)} onClick=${() => jump(pt)}>
              <span>${label && html`<b class="point-kind">${label}</b>`}${pt.text}</span>
              <time>${clock(pt.start)}</time>
            </button>`;
          })}</div>`}
      </section>`;
    })}
  </div>`;
}

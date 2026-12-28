import { html } from "htm/preact";
import { useMemo } from "preact/hooks";
import { clock } from "./ui";
import { Avatar } from "./avatar";
import { tr } from "./i18n";

type Speech = { start: number; end: number; speaker: number; text: string };

// The transcript can change after saving. Always draw the tracks from the
// transcript currently on screen, independently from the saved mind map.
export function SpeakerTracks<T extends Speech>({ lines, name, until, seek, filter, chosen }: {
  lines: T[]; name: (line: T) => string; until?: number;
  seek: (line: T) => void; filter?: (id: number) => void; chosen?: number | null;
}) {
  const { rows, end } = useMemo(() => {
    const people = new Map<number, { turns: T[]; seconds: number }>();
    let end = Math.max(0, until || 0);
    for (const line of lines) {
      if (line.end <= line.start || line.start < 0) continue;
      let person = people.get(line.speaker);
      if (!person) people.set(line.speaker, person = { turns: [], seconds: 0 });
      person.turns.push(line);
      person.seconds += line.end - line.start;
      end = Math.max(end, line.end);
    }
    return { rows: [...people], end };
  }, [lines, until]);
  if (!end || !rows.length) return null;
  return html`<div class="speech-tracks">
    ${rows.map(([id, { turns, seconds }]) => {
      const label = name(turns[0]!);
      const person = html`<${Avatar} name=${label} size=${20} /><span class="trim">${label}</span>`;
      return html`<div class="speech-track" key=${id}>
        <div class="track-header">
          ${filter ? html`<button class="track-name" aria-pressed=${String(id === chosen)} onClick=${() => filter(id)}>${person}</button>` : person}
          <time title=${tr`发言 ${clock(seconds)}`}>${clock(seconds)}</time>
        </div>
        <div class="track-times">${turns.map(turn => {
          const title = `${label}  ${clock(turn.start)} – ${clock(turn.end)}\n${turn.text}`;
          return html`<button style=${`left:${turn.start / end * 100}%;width:${(turn.end - turn.start) / end * 100}%`}
            aria-label=${title} title=${title} onClick=${() => seek(turn)}></button>`;
        })}</div>
      </div>`;
    })}
  </div>`;
}

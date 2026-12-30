import { portrait, formatDue } from "../harmony/portrait";

// DiceBear draws each part in its own group. Give each placed drawing
// the same asset name at build time and in JavaScriptCore. Ignore the
// random id of the rectangular mask. Nested groups belong to their part.
export function layers(svg: string, save?: (id: string, layer: string) => void): string[] {
  const out: string[] = [];
  let counter = 0;
  const ids = new Map<string, string>();
  svg = svg.replace(/( id="|url\(#)([\w-]+)/g, (_, prefix, id) => {
    if (!ids.has(id)) ids.set(id, "p" + counter++);
    return prefix + ids.get(id);
  });
  const bust = svg.includes('viewBox="0 0 1744 1744"');
  const parent = bust ? 3 : 1;
  let depth = 0, start = 0, prefix = "";
  for (const tag of svg.matchAll(/<\/?g\b[^>]*>/g)) {
    if (tag[0].startsWith("</")) {
      if (--depth !== parent) continue;
      const group = svg.slice(start, tag.index! + tag[0].length);
      if (!group.includes("<path")) continue;
      const layer = prefix + group + "</g>".repeat(parent - 1);
      let h = 7;
      for (let i = 0; i < layer.length; ++i) h = (31 * h + layer.charCodeAt(i)) >>> 0;
      const side = bust ? 1744 : 560;
      const id = "face-" + side + "-" + h;
      if (save) save(id, '<svg xmlns="http://www.w3.org/2000/svg" width="160" height="160" viewBox="0 0 ' + side + ' ' + side + '" fill="none">' + layer + '</svg>');
      out.push(id);
    } else {
      if (depth === parent) start = tag.index!;
      if (depth > 0 && depth < parent) prefix += tag[0];
      depth++;
    }
  }
  return out;
}

export function face(name: string, me: boolean, stored: string) {
  const { color, photo, letter, svg } = portrait(name, me, stored);
  return { color, photo, letter, layers: layers(svg) };
}

export function due(value: string, language: string) {
  return formatDue(value, language, iso => {
    const [year, month, day] = iso.split("T")[0]!.split("-").map(Number);
    const date = new Date(year!, month! - 1, day);
    return date.toLocaleDateString(language, { month: "short", day: "numeric", year: date.getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
  }).text;
}

Object.assign(globalThis, { face, due });

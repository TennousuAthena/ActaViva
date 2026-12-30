// Build the finite set of DiceBear layers as transparent image assets.
// No names or library pictures are embedded. iOS chooses the layers offline.
import * as notionists from "@dicebear/notionists";
import * as faces from "@dicebear/notionists-neutral";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { drawn } from "../src/portrait";
import { layers } from "./portrait";

const catalog = process.argv[2]!;
const info = { author: "xcode", version: 1 };
const images = new Map<string, string>();
function save(id: string, layer: string) {
  if (images.has(id) && images.get(id) !== layer) throw new Error("Two portrait parts share an id");
  images.set(id, layer);
}
for (const [style, schema] of [["face", faces.schema], ["notion", notionists.schema]] as const) {
  for (const [part, spec] of Object.entries(schema.properties)) {
    if (!("items" in spec) || !spec.items.enum) continue;
    for (const value of spec.items.enum) {
      const icons = part === "body" ? ["none", ...notionists.schema.properties.bodyIcon.items.enum] : ["none"];
      for (const bodyIcon of icons) layers(drawn(style, "", { bodyIcon, [part]: value }), save);
    }
  }
}
for (const [id, layer] of images) {
  const folder = join(catalog, id + ".imageset");
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, "layer.svg"), layer);
  writeFileSync(join(folder, "Contents.json"), JSON.stringify({ info, images: [{ idiom: "universal", filename: "layer.svg" }], properties: { "template-rendering-intent": "original" } }));
}
for (let i = 0; i < 250; i++) for (const style of ["face", "notion"] as const) {
  const ids = layers(drawn(style, String(i)));
  if (ids.length < 4 || ids.some(id => !images.has(id))) throw new Error("Missing portrait layer for " + style + i);
}
const dir = join(catalog, "Portrait.dataset");
mkdirSync(dir, { recursive: true });
const result = await Bun.build({ entrypoints: ["ios/portrait.ts"], format: "iife", target: "browser", minify: true });
if (!result.success) throw result.logs;
writeFileSync(join(dir, "draw.js"), await result.outputs[0]!.text());
writeFileSync(join(dir, "Contents.json"), JSON.stringify({ info, data: [{ idiom: "universal", filename: "draw.js" }] }));

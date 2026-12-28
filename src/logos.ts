// Each model service's mark: LobeHub's monochrome brand logos (MIT,
// @lobehub/icons-static-svg) in the text color; a service without one gets a
// Reicon. Only the marks imported here are bundled.
import { html } from "htm/preact";
import type { IconComponent } from "reicon-preact/createIcon";
import Apple from "reicon-preact/icons/Apple";
import AudioSquare from "reicon-preact/icons/AudioSquare";
import Cpu from "reicon-preact/icons/Cpu";
import Link from "reicon-preact/icons/Link";
import claude from "@lobehub/icons-static-svg/icons/claude.svg?raw";
import deepseek from "@lobehub/icons-static-svg/icons/deepseek.svg?raw";
import doubao from "@lobehub/icons-static-svg/icons/doubao.svg?raw";
import elevenlabs from "@lobehub/icons-static-svg/icons/elevenlabs.svg?raw";
import gemini from "@lobehub/icons-static-svg/icons/gemini.svg?raw";
import groq from "@lobehub/icons-static-svg/icons/groq.svg?raw";
import hunyuan from "@lobehub/icons-static-svg/icons/hunyuan.svg?raw";
import kimi from "@lobehub/icons-static-svg/icons/kimi.svg?raw";
import ling from "@lobehub/icons-static-svg/icons/ling.svg?raw";
import lmstudio from "@lobehub/icons-static-svg/icons/lmstudio.svg?raw";
import magpie from "@lobehub/icons-static-svg/icons/magpie.svg?raw";
import minimax from "@lobehub/icons-static-svg/icons/minimax.svg?raw";
import mistral from "@lobehub/icons-static-svg/icons/mistral.svg?raw";
import ollama from "@lobehub/icons-static-svg/icons/ollama.svg?raw";
import openai from "@lobehub/icons-static-svg/icons/openai.svg?raw";
import openrouter from "@lobehub/icons-static-svg/icons/openrouter.svg?raw";
import qwen from "@lobehub/icons-static-svg/icons/qwen.svg?raw";
import siliconcloud from "@lobehub/icons-static-svg/icons/siliconcloud.svg?raw";
import xai from "@lobehub/icons-static-svg/icons/xai.svg?raw";
import zhipu from "@lobehub/icons-static-svg/icons/zhipu.svg?raw";
import { Icon } from "./icons";
import type { Reach } from "./mygo";

const strip = (svg: string) => svg.replace(/<title>[\s\S]*?<\/title>/, "");
const MARKS: Record<string, string> = Object.fromEntries(Object.entries({
  openai, anthropic: claude, "claude-cli": claude, gemini, deepseek, qwen, doubao, zhipu, moonshot: kimi, minimax,
  siliconflow: siliconcloud, hunyuan, openrouter, groq, xai, mistral, elevenlabs, ollama, lmstudio, magpie, ling,
}).map(([k, v]) => [k, strip(v)]));
const ICONS: Record<string, IconComponent> = { omlx: Apple, llamacpp: Cpu, whispercpp: AudioSquare, custom: Link };

// Custom endpoints and live summaries use the same destination as the upload notice.
export const isMagpie = (r?: Reach) => r?.where === "relay" && r.host === "magpie";

/** A service's logo, 18px in the 24px box every icon has. */
export function Logo({ id }: { id: string }) {
  const svg = MARKS[id];
  if (svg) return html`<span class="icon logo" aria-hidden="true" dangerouslySetInnerHTML=${{ __html: svg }}></span>`;
  return html`<${Icon} of=${ICONS[id] || Link} />`;
}

/**
 * When a to-do is due. The notes write what was said and the day it meant,
 * 「下周一至周二（2026-12-21至2026-12-22）」; days later "next Monday" means
 * nothing, so it reads 12月21日至22日 and what was said goes in the tooltip.
 */
export function formatDue(due: string, lang: string, shortDate: (iso: string) => string): { text: string; said: string } {
  const m = (due || "").match(/^(.*?)[（([]([^（）()[\]]*\d{4}-\d{1,2}-\d{1,2}[^（）()[\]]*)[）)\]]\s*$/);
  if (!m) return { text: due || "", said: "" };
  const said = m[1]!.trim(), inner = m[2]!;
  if (/[a-z]{3}/i.test(said) || lang === "en") { // said in English, or read in it
    return { text: inner.replace(/\d{4}-\d{1,2}-\d{1,2}/g, (iso) => shortDate(iso + "T00:00")).replace(/\s*至\s*/g, " – ").trim(), said };
  }
  const now = new Date().getFullYear();
  let year = 0, month = 0;
  let text = inner.replace(/(\d{4})-(\d{1,2})-(\d{1,2})/g, (_, y: string, mo: string, d: string) => {
    const Y = +y, M = +mo;
    const out = (Y !== now && Y !== year ? Y + "年" : "") + (M !== month || Y !== year ? M + "月" : "") + +d + "日"; // i18n:off
    year = Y; month = M;
    return out;
  }).replace(/\s+/g, "");
  // What was said may hold the time of day and a "before": 周二中午前 → 12月29日中午前.
  const tod = said.match(/上午|中午|下午|傍晚|晚上|早上/)?.[0];
  if (tod && !/上午|中午|下午|傍晚|晚上|早上/.test(text)) text += tod;
  if (/之?前$/.test(said) && !/[前后後]/.test(text)) text += "前"; // i18n:off
  return { text, said };
}

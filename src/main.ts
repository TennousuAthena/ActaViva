import "./style.css";
import { mount } from "./app";
import { Library } from "./mygo";

const root = document.getElementById("app")!;
mount(root);

// A navigation can finish with a blank page. Wait for the mounted app to
// lay out its content and a labelled control, including on the live page.
function visible(el: HTMLElement | null) {
  if (!el || getComputedStyle(el).visibility !== "visible") return false;
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
}
let reported = false;
function reportRender() {
  if (reported) return;
  clearTimeout(timer);
  const button = root.querySelector<HTMLElement>(".meeting-back") ?? root.querySelector<HTMLElement>(".navs button");
  if (!visible(root.querySelector(".main .content > :first-child")) || !visible(button) ||
      !(button?.innerText.trim() || button?.getAttribute("aria-label"))) {
    timer = window.setTimeout(reportRender, 250);
    return;
  }
  reported = true;
  Library.pageRendered().catch(() => { /* Native startup timeout handles a broken bridge. */ });
}
// WebKit may suspend animation frames in an occluded window.
let timer = window.setTimeout(reportRender, 1000);
requestAnimationFrame(() => requestAnimationFrame(reportRender));

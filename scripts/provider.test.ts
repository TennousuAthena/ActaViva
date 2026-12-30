import { expect, mock, test } from "bun:test";
import { isValidElement, toChildArray, type ComponentChildren } from "preact";
import type { Provider } from "../src/mygo";

// The chooser needs neither a WebView nor a router to render a service button.
mock.module("../src/i18n", () => ({ tr: (key: string) => key, sentences: () => "" }));
mock.module("../src/ui", () => ({ Modal: null, confirmBox: null, debounce: null, errText: null,
  fail: null, loadStatus: null, openContext: null, toast: null, value: null }));
const { serviceTile } = await import("../src/llms");

// Inspect text children, never tooltips or accessibility attributes.
function content(children: ComponentChildren): string {
  return toChildArray(children).map(node => isValidElement(node) ? content(node.props.children) : String(node)).join("");
}

test("local relays show the cloud notice directly on the service button", () => {
  for (const name of ["magpie", "Claude Code"]) {
    const button = serviceTile({ name, relay: true } as Provider, "Available", false, () => {});
    expect(content(button)).toBe(name + "文字会转发至云端");
  }
});

import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Snapshot } from "./api";

const h = vi.hoisted(() => ({ setDebugCalls: [] as boolean[] }));

vi.mock("./api", () => ({
  chooseGameFolder: async () => {},
  checkUpdate: async () => null,
  openUpdatePage: async () => {},
  setDebug: async (b: boolean) => {
    h.setDebugCalls.push(b);
  },
}));

type Store = typeof import("./store");

let store: Store;
let Settings: typeof import("./views/Settings").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  h.setDebugCalls.length = 0;
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
  store = await import("./store");
  Settings = (await import("./views/Settings")).default;
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

describe("Settings view", () => {
  it("reflects debug true in the toggle", () => {
    store.applySnapshot(snap({ debug: true }));
    const html = renderToString(() => createComponent(Settings, {}));
    expect(html).toContain("Debug");
    expect(html).not.toContain("Discovery"); // on the diagnostics page
    const start = html.indexOf('id="settings-debug-toggle"');
    expect(html.slice(start, html.indexOf(">", start))).toContain("checked");
    expect(html).not.toContain('role="alert"');
    expect(h.setDebugCalls).toEqual([]);
  });

  it("marks the debug toggle busy only while a toggle is pending", () => {
    const toggle = store.createPendingToggle();
    expect(toggle.begin()).toBe(true);
    store.applySnapshot(snap({ debug: true }));
    const pendingHtml = renderToString(() => createComponent(Settings, {}));
    expect(pendingHtml).toContain('aria-busy="true"');
    expect(pendingHtml).toContain('aria-disabled="true"');
    toggle.finish();
    const idleHtml = renderToString(() => createComponent(Settings, {}));
    expect(idleHtml).not.toContain("aria-busy");
    expect(idleHtml).not.toContain("aria-disabled");
  });

  it("reflects debug false, with no error line", () => {
    store.applySnapshot(snap({ debug: false }));
    const html = renderToString(() => createComponent(Settings, {}));
    expect(html).toContain("Debug");
    expect(html).not.toContain("Discovery"); // on the diagnostics page
    const start = html.indexOf('id="settings-debug-toggle"');
    expect(html.slice(start, html.indexOf(">", start))).not.toContain("checked");
    expect(html).not.toContain('role="alert"');
    expect(h.setDebugCalls).toEqual([]);
  });
});

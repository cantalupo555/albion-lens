import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Snapshot } from "./api";

const h = vi.hoisted(() => ({ setDebugCalls: [] as boolean[] }));

vi.mock("./api", () => ({
  chooseGameFolder: async () => {},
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
  it("reflects debug true in the toggle and shows discovery disabled (crossed seeds)", () => {
    store.applySnapshot(snap({ debug: true, discovery: false }));
    const html = renderToString(() => createComponent(Settings, {}));
    expect(html).toContain("Debug");
    expect(html).toContain("checked");
    expect(html).toContain("Disabled");
    expect(html).toContain("-discover");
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

  it("reflects debug false and discovery enabled, with no error line (crossed seeds)", () => {
    store.applySnapshot(snap({ debug: false, discovery: true }));
    const html = renderToString(() => createComponent(Settings, {}));
    expect(html).toContain("Debug");
    expect(html).not.toContain("checked");
    expect(html).toContain("Enabled");
    expect(html).not.toContain('role="alert"');
    expect(h.setDebugCalls).toEqual([]);
  });
});

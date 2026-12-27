import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Snapshot } from "./api";

const h = vi.hoisted(() => ({ setDebugHiddenCalls: [] as [number, boolean][] }));

vi.mock("./api", () => ({
  setDebugHidden: async (code: number, hidden: boolean) => {
    h.setDebugHiddenCalls.push([code, hidden]);
  },
}));

type Store = typeof import("./store");

let store: Store;
let DebugFilter: typeof import("./views/DebugFilter").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  h.setDebugHiddenCalls.length = 0;
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
  store = await import("./store");
  DebugFilter = (await import("./views/DebugFilter")).default;
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

describe("DebugFilter view", () => {
  it("renders counted codes in wire order with markers, names and counts", () => {
    store.applySnapshot(
      snap({
        debug_filter: [
          { code: 1, name: "Leave", count: 1000, hidden: true },
          { code: 231, name: "PartyDisbanded", count: 7, hidden: false },
        ],
      }),
    );
    const html = renderToString(() => createComponent(DebugFilter, {}));
    expect(html.indexOf("Leave")).toBeGreaterThan(-1);
    expect(html.indexOf("Leave")).toBeLessThan(html.indexOf("PartyDisbanded"));
    expect(html).toContain(">x<");
    expect(html).toContain(">v<");
    const leaveIdx = html.indexOf("Leave");
    const partyIdx = html.indexOf("PartyDisbanded");
    expect(html.slice(Math.max(0, leaveIdx - 160), leaveIdx)).toContain(">x<");
    expect(html.slice(Math.max(0, partyIdx - 160), partyIdx)).toContain(">v<");
    expect(html.slice(Math.max(0, leaveIdx - 160), leaveIdx)).toContain(">1<");
    expect(html.slice(Math.max(0, partyIdx - 160), partyIdx)).toContain(">231<");
    expect(html).toContain("Visible 1 Leave events");
    expect(html).toContain("Visible 231 PartyDisbanded events");
    expect(html.slice(leaveIdx, partyIdx)).toContain(">1,000<");
    expect(html.slice(partyIdx, partyIdx + 420)).toContain(">7<");
    expect(html.slice(leaveIdx, partyIdx)).not.toContain("checked");
    expect(html.slice(partyIdx, partyIdx + 420)).toContain("checked");
    expect(html).not.toContain('role="alert"');
    expect(html).not.toContain("aria-disabled");
    expect(html).not.toContain("aria-busy");
    expect(html).not.toContain("aria-invalid");
    expect(html).not.toContain("aria-describedby");
    expect(h.setDebugHiddenCalls).toEqual([]);
  });

  it("preserves wire order for unsorted debug_filter entries", () => {
    store.applySnapshot(
      snap({
        debug_filter: [
          { code: 231, name: "PartyDisbanded", count: 7, hidden: false },
          { code: 1, name: "Leave", count: 42, hidden: true },
        ],
      }),
    );
    const html = renderToString(() => createComponent(DebugFilter, {}));
    expect(html.indexOf("PartyDisbanded")).toBeGreaterThan(-1);
    expect(html.indexOf("PartyDisbanded")).toBeLessThan(html.indexOf("Leave"));
  });

  it("marks checkboxes busy while a toggle is pending", () => {
    const toggle = store.createPendingToggle();
    expect(toggle.begin()).toBe(true);
    store.applySnapshot(
      snap({ debug_filter: [{ code: 1, name: "Leave", count: 42, hidden: true }] }),
    );
    const html = renderToString(() => createComponent(DebugFilter, {}));
    expect(html).toContain('aria-disabled="true"');
    expect(html).toContain('aria-busy="true"');
    toggle.finish();
  });

  it("renders the empty state before any debug code is counted", () => {
    const html = renderToString(() => createComponent(DebugFilter, {}));
    expect(html).toContain("No debug codes counted yet.");
    expect(html).toContain("Turn on Debug events in Settings");
    expect(html).toContain("border-dashed");
  });
});

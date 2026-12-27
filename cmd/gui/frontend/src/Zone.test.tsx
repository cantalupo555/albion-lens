import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Snapshot } from "./api";

type Store = typeof import("./store");

let store: Store;
let Zone: typeof import("./views/Zone").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
  store = await import("./store");
  Zone = (await import("./views/Zone")).default;
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

const zoneEv = (display: string, ts: string) => ({
  type: "zone",
  message: "",
  timestamp: ts,
  data: {
    zone: {
      map_type: "Random Dungeon",
      display,
      island_name: "",
      cluster_index: "4000",
      previous: "Unknown",
    },
  },
});

describe("Zone view", () => {
  it("shows the current zone and an em-dash time before any transition", () => {
    store.applySnapshot(
      snap({
        zone: {
          display: "Elms",
          map_type: "Unknown",
          cluster_index: "0000",
          island_name: "",
          has_dungeon_info: false,
        },
      }),
    );
    const html = renderToString(() => createComponent(Zone, {}));
    expect(html).toContain("Elms");
    expect(html).toContain("—");
    expect(html).toContain("No maps visited yet.");
    expect(html).toContain("Change maps in the game while Albion Lens is open");
    expect(html).toContain("Clear history");
  });

  it("shows Unknown for the current label before any zone info arrives", () => {
    const html = renderToString(() => createComponent(Zone, {}));
    expect(html).toContain("Unknown");
  });

  it("renders exactly one transition row instead of the empty state", () => {
    store.applyBatch([zoneEv("Only Zone", "2026-12-06T15:04:05Z")]);
    const html = renderToString(() => createComponent(Zone, {}));
    expect(html).toContain("Only Zone");
    expect(html.match(/Only Zone/g)).toHaveLength(1);
    expect(html).not.toContain("No maps visited yet.");
    expect(html.match(/tabindex="0"/g)).toHaveLength(1);
    expect(html.match(/aria-labelledby="zone-heading"/g)).toHaveLength(1);
    expect(html).toContain('id="zone-heading"');
    expect(html.match(/aria-labelledby="zone-history-heading"/g)).toHaveLength(1);
    expect(html).toContain('id="zone-history-heading"');
  });

  it("lists transitions newest-first with clocks and a live time-in-zone", () => {
    store.applyBatch([
      zoneEv("Sunken Catacombs", "2026-12-06T15:04:05Z"),
      zoneEv("Hell Gate", "2026-12-06T17:04:05Z"),
    ]);
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-06T19:34:40Z"));
    const html = renderToString(() => createComponent(Zone, {}));
    const htmlAgain = renderToString(() => createComponent(Zone, {}));
    nowSpy.mockRestore();
    for (const rendered of [html, htmlAgain]) {
      expect(rendered.indexOf("Hell Gate")).toBeGreaterThan(-1);
      expect(rendered.indexOf("Hell Gate")).toBeLessThan(rendered.indexOf("Sunken Catacombs"));
    }
    expect(store.zoneHistory().map((z) => z.display)).toEqual(["Sunken Catacombs", "Hell Gate"]);
    const pad = (n: number) => String(n).padStart(2, "0");
    const clockOf = (ts: string) => {
      const d = new Date(ts);
      return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
    };
    const hellIdx = html.indexOf("Hell Gate");
    expect(html.slice(Math.max(0, hellIdx - 120), hellIdx)).toContain(
      clockOf("2026-12-06T17:04:05Z"),
    );
    const sunkenIdx = html.indexOf("Sunken Catacombs");
    expect(html.slice(Math.max(0, sunkenIdx - 120), sunkenIdx)).toContain(
      clockOf("2026-12-06T15:04:05Z"),
    );
    const timeIdx = html.indexOf("Time in zone");
    expect(html.slice(timeIdx, timeIdx + 200)).toContain("2h 30m 35s");
    expect(html).not.toContain("No maps visited yet.");
  });
});

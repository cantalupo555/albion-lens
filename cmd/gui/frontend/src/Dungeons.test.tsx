import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DungeonRunDTO, Snapshot } from "./api";

type Store = typeof import("./store");

let store: Store;
let Dungeons: typeof import("./views/Dungeons").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
  store = await import("./store");
  Dungeons = (await import("./views/Dungeons")).default;
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

function run(partial: Partial<DungeonRunDTO>): DungeonRunDTO {
  return {
    entered_at: "2026-12-06T15:00:00Z",
    exited_at: "2026-12-06T15:10:00Z",
    mode: "Solo",
    faction: "",
    tier: -1,
    level: -1,
    status: "Done",
    close_at: "2026-12-06T15:01:30Z",
    fame: 0,
    silver: 0,
    respec: 0,
    respec_silver: 0,
    kills: 0,
    deaths: 0,
    loot: 0,
    ...partial,
  };
}

describe("Dungeons view", () => {
  it("renders the active block and the newest-first run table", () => {
    store.applySnapshot(
      snap({
        active_dungeon: run({
          mode: "Group",
          faction: "Keepers",
          tier: 5,
          status: "Active",
          entered_at: "2026-12-06T15:04:05Z",
          exited_at: "0001-01-01T00:00:00Z",
          close_at: "2026-12-06T15:05:35Z",
        }),
        recent_runs: [
          run({ mode: "Solo", faction: "Alpha", tier: 4, fame: 1000, kills: 2, loot: 1 }),
          run({
            mode: "Group",
            faction: "Beta",
            tier: -1,
            fame: 5,
            status: "Closed",
            entered_at: "2026-12-06T16:00:00Z",
            exited_at: "2026-12-06T16:05:00Z",
          }),
        ],
      }),
    );
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-06T15:04:35Z"));
    const html = renderToString(() => createComponent(Dungeons, {}));
    nowSpy.mockRestore();
    expect(html).toContain("Group");
    expect(html).toContain("Keepers");
    expect(html).toContain("T6");
    expect(html).toContain("T5");
    expect(html.indexOf("Beta")).toBeGreaterThan(-1);
    expect(html.indexOf("Beta")).toBeLessThan(html.indexOf("Alpha"));
    expect(html).toContain("10m 0s");
    expect(html).toContain("—");
    const closeIdx = html.indexOf("Close in:");
    expect(closeIdx).toBeGreaterThan(-1);
    expect(html.slice(closeIdx, closeIdx + 120)).toContain("1m 0s");
    const betaIdx = html.indexOf("Beta");
    expect(html.slice(Math.max(0, betaIdx - 320), betaIdx)).toContain("opacity-60");
    let headerPos = -1;
    for (const header of [
      "Mode",
      "Faction",
      "Tier",
      "Duration",
      "Fame",
      "Kills",
      "Loot",
      "Status",
    ]) {
      const headerIdx = html.indexOf(`>${header}<`);
      expect(headerIdx).toBeGreaterThan(headerPos);
      headerPos = headerIdx;
    }
    expect(html).toContain(">Closed<");
    expect(html).toContain(">Done<");
    expect(html.match(/aria-labelledby="dungeons-runs-heading"/g)).toHaveLength(1);
    expect(html).toContain('id="dungeons-runs-heading"');
    expect(html.match(/aria-labelledby="dungeons-active-heading"/g)).toHaveLength(1);
    expect(html).toContain('id="dungeons-active-heading"');
    expect(html.match(/tabindex="0"/g)).toHaveLength(1);
    expect(html.match(/scope="col"/g)).toHaveLength(8);
    const activeHeadingSeg = html.slice(
      html.indexOf('id="dungeons-active-heading"'),
      html.indexOf('id="dungeons-active-heading"') + 160,
    );
    expect(activeHeadingSeg).toContain(">Dungeons<");
    const runsHeadingSeg = html.slice(
      html.indexOf('id="dungeons-runs-heading"'),
      html.indexOf('id="dungeons-runs-heading"') + 160,
    );
    expect(runsHeadingSeg).toContain(">Runs<");
    const activeIdx = html.indexOf("Active:");
    const activeSeg = html.slice(activeIdx, activeIdx + 240);
    expect(activeSeg).toContain("30s");
    let activePos = -1;
    for (const part of ["Group", "Keepers", "T6", "30s"]) {
      const partIdx = activeSeg.indexOf(part);
      expect(partIdx).toBeGreaterThan(activePos);
      activePos = partIdx;
    }
    expect(html).not.toContain("T0");
    expect(html.slice(betaIdx, betaIdx + 220)).toContain(">—<");
    const alphaIdx = html.indexOf("Alpha");
    expect(html.slice(Math.max(0, alphaIdx - 120), alphaIdx)).not.toContain("opacity-60");
    const alphaSeg = html.slice(alphaIdx, alphaIdx + 420);
    expect(alphaSeg.indexOf(">1,000<")).toBeGreaterThan(-1);
    expect(alphaSeg.indexOf(">1,000<")).toBeLessThan(alphaSeg.indexOf(">2<"));
    expect(store.snapshot().recent_runs.map((r) => r.faction)).toEqual(["Alpha", "Beta"]);
    const soloIdx = html.indexOf(">Solo<");
    const alphaRow = html.slice(soloIdx, soloIdx + 400);
    let rowPos = -1;
    for (const cell of [
      ">Solo<",
      ">Alpha<",
      ">T5<",
      ">10m 0s<",
      ">1,000<",
      ">2<",
      ">1<",
      ">Done<",
    ]) {
      const cellIdx = alphaRow.indexOf(cell, rowPos + 1);
      expect(cellIdx).toBeGreaterThan(rowPos);
      rowPos = cellIdx;
    }
    expect(alphaSeg.indexOf(">2<")).toBeGreaterThan(-1);
    expect(alphaSeg.indexOf(">2<")).toBeLessThan(alphaSeg.indexOf(">1<"));
  });

  it("renders every run beyond three with dimming driven by status", () => {
    store.applySnapshot(
      snap({
        recent_runs: [
          run({
            mode: "Group",
            faction: "Alpha",
            tier: 1,
            status: "Done",
            entered_at: "2026-12-06T15:00:00Z",
            exited_at: "2026-12-06T15:05:00Z",
          }),
          run({
            mode: "Solo",
            faction: "Beta",
            tier: 2,
            status: "Closed",
            entered_at: "2026-12-06T15:10:00Z",
            exited_at: "2026-12-06T15:15:00Z",
          }),
          run({
            mode: "Group",
            faction: "Gamma",
            tier: 3,
            status: "Closed",
            entered_at: "2026-12-06T15:20:00Z",
            exited_at: "2026-12-06T15:25:00Z",
          }),
          run({
            mode: "Solo",
            faction: "Delta",
            tier: 4,
            status: "Done",
            entered_at: "2026-12-06T15:30:00Z",
            exited_at: "2026-12-06T15:35:00Z",
          }),
        ],
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    let lastIdx = -1;
    for (const faction of ["Delta", "Gamma", "Beta", "Alpha"]) {
      const factionIdx = html.indexOf(`>${faction}<`);
      expect(factionIdx).toBeGreaterThan(lastIdx);
      lastIdx = factionIdx;
    }
    const dimmedBefore = (faction: string) => {
      const idx = html.indexOf(`>${faction}<`);
      return html.slice(Math.max(0, idx - 120), idx).includes("opacity-60");
    };
    expect(dimmedBefore("Alpha")).toBe(false);
    expect(dimmedBefore("Beta")).toBe(true);
    expect(dimmedBefore("Gamma")).toBe(true);
    expect(dimmedBefore("Delta")).toBe(false);
  });

  it("renders a faction dash for factionless runs", () => {
    store.applySnapshot(
      snap({
        recent_runs: [run({ faction: "", tier: 3, mode: "Solo" })],
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    const soloIdx = html.indexOf(">Solo<");
    expect(soloIdx).toBeGreaterThan(-1);
    expect(html.slice(soloIdx, soloIdx + 120)).toContain(">—<");
  });

  it("renders dashes for a factionless active run and zero duration for instant runs", () => {
    store.applySnapshot(
      snap({
        active_dungeon: run({
          mode: "Solo",
          faction: "",
          tier: 3,
          status: "Active",
          entered_at: "2026-12-06T15:04:05Z",
          exited_at: "0001-01-01T00:00:00Z",
          close_at: "2026-12-06T15:05:35Z",
        }),
        recent_runs: [
          run({
            faction: "Beta",
            tier: 3,
            entered_at: "2026-12-06T15:00:00Z",
            exited_at: "2026-12-06T15:00:00Z",
          }),
          run({ faction: "Gamma", tier: 0 }),
        ],
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    const activeIdx = html.indexOf("Active:");
    const activeSeg = html.slice(activeIdx, activeIdx + 240);
    expect(activeSeg).toContain("Solo");
    expect(activeSeg).toContain("—");
    expect(activeSeg).toContain("T4");
    let dashPos = -1;
    for (const part of ["Solo", "—", "T4"]) {
      const partIdx = activeSeg.indexOf(part);
      expect(partIdx).toBeGreaterThan(dashPos);
      dashPos = partIdx;
    }
    const betaIdx = html.indexOf("Beta");
    expect(html.slice(betaIdx, betaIdx + 420)).toContain(">0s<");
    expect(html).toContain(">T1<");
  });

  it("renders an em-dash tier for an active run before tier discovery", () => {
    store.applySnapshot(
      snap({
        active_dungeon: run({
          mode: "Solo",
          faction: "Keepers",
          tier: -1,
          status: "Active",
          entered_at: "2026-12-06T15:04:05Z",
          exited_at: "0001-01-01T00:00:00Z",
          close_at: "2026-12-06T15:05:35Z",
        }),
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    const seg = html.slice(html.indexOf("Active:"), html.indexOf("Active:") + 240);
    expect(seg).toContain("Keepers");
    expect(seg).toContain("—");
    expect(seg).not.toContain("T0");
  });

  it("clamps duration to zero when exited_at precedes entered_at (corrupt-safe)", () => {
    store.applySnapshot(
      snap({
        recent_runs: [
          run({
            mode: "Corrupt",
            faction: "Beta",
            entered_at: "2026-12-06T15:10:00Z",
            exited_at: "2026-12-06T15:08:50Z",
          }),
        ],
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    const seg = html.slice(html.indexOf("Corrupt"), html.indexOf("Corrupt") + 420);
    expect(seg).toContain(">0s<");
  });

  it("renders both empty states with no runs", () => {
    const html = renderToString(() => createComponent(Dungeons, {}));
    const runsHeadingIdx = html.indexOf('id="dungeons-runs-heading"');
    expect(runsHeadingIdx).toBeGreaterThan(-1);
    expect(html.slice(0, runsHeadingIdx)).toContain("No active dungeon run.");
    expect(html.slice(0, runsHeadingIdx)).not.toContain("No dungeon runs yet.");
    expect(html.slice(runsHeadingIdx)).toContain("No dungeon runs yet.");
    expect(html.slice(runsHeadingIdx)).toContain("Enter a dungeon while Albion Lens is open");
    expect(html.slice(runsHeadingIdx)).not.toContain("No active dungeon run.");
  });

  it("renders the active block with only the runs empty state when no runs exist", () => {
    store.applySnapshot(
      snap({
        active_dungeon: run({ mode: "Solo", faction: "Keepers", tier: 2 }),
        recent_runs: [],
      }),
    );
    const html = renderToString(() => createComponent(Dungeons, {}));
    expect(html).not.toContain("No active dungeon run.");
    expect(html).toContain("Keepers");
    const runsHeadingIdx = html.indexOf('id="dungeons-runs-heading"');
    expect(html.slice(runsHeadingIdx)).toContain("No dungeon runs yet.");
  });
});

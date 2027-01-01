import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  byNameCalls: [] as unknown[][],
  handlers: new Map<string, (ev: { data: unknown }) => void>(),
  nextValue: undefined as unknown,
  nextError: null as Error | null,
}));

vi.mock("@wailsio/runtime", () => ({
  Call: {
    ByName: (...args: unknown[]) => {
      h.byNameCalls.push(args);
      if (h.nextError) return Promise.reject(h.nextError);
      return Promise.resolve(h.nextValue === undefined ? {} : h.nextValue);
    },
  },
  Events: {
    On: (name: string, cb: (ev: { data: unknown }) => void) => {
      h.handlers.set(name, cb);
      return () => {
        h.handlers.delete(name);
      };
    },
  },
}));

import {
  checkUpdate,
  chooseGameFolder,
  exportOthersLoot,
  getGathering,
  getLoot,
  getMarketCategories,
  getMarketPrices,
  getProgress,
  getRunChests,
  getSnapshot,
  onEvents,
  onLog,
  onSnapshot,
  openUpdatePage,
  searchItems,
  setDebug,
  setDebugHidden,
  startPlaySession,
} from "./api";

const GET_SNAPSHOT_FQN = "github.com/cantalupo555/albion-lens/internal/gui.Service.GetSnapshot";
const SET_DEBUG_FQN = "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDebug";
const SET_DEBUG_HIDDEN_FQN =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDebugHidden";

beforeEach(() => {
  h.byNameCalls.length = 0;
  h.handlers.clear();
  h.nextValue = undefined;
  h.nextError = null;
});

describe("api runtime wrappers", () => {
  it("getSnapshot calls ByName with the full FQN", async () => {
    await getSnapshot();
    expect(h.byNameCalls).toEqual([[GET_SNAPSHOT_FQN]]);
  });

  it("getSnapshot resolves with the ByName result", async () => {
    const sentinel = { player: "Sentinel" };
    h.nextValue = sentinel;
    await expect(getSnapshot()).resolves.toBe(sentinel);
  });

  it("getSnapshot propagates ByName rejection", async () => {
    h.nextError = new Error("boom");
    await expect(getSnapshot()).rejects.toThrow("boom");
  });

  it.each([
    ["GetProgress", getProgress],
    ["GetGathering", getGathering],
    ["GetLoot", getLoot],
  ])("%s is called by its full name, and its answer is passed on", async (method, call) => {
    const sentinel = { characters: [] };
    h.nextValue = sentinel;
    await expect(call()).resolves.toBe(sentinel);
    expect(h.byNameCalls).toEqual([
      [`github.com/cantalupo555/albion-lens/internal/gui.Service.${method}`],
    ]);
    h.nextError = new Error("boom");
    await expect(call()).rejects.toThrow("boom");
  });

  it("setDebug calls ByName with the FQN and the flag", async () => {
    await setDebug(true);
    expect(h.byNameCalls).toEqual([[SET_DEBUG_FQN, true]]);
  });

  it("setDebug(false) forwards false instead of hardcoding true", async () => {
    await setDebug(false);
    expect(h.byNameCalls).toEqual([[SET_DEBUG_FQN, false]]);
  });

  it("setDebug propagates ByName rejection", async () => {
    h.nextError = new Error("boom");
    await expect(setDebug(true)).rejects.toThrow("boom");
  });

  it("setDebugHidden calls ByName with the FQN, code and flag", async () => {
    await setDebugHidden(3, true);
    expect(h.byNameCalls).toEqual([[SET_DEBUG_HIDDEN_FQN, 3, true]]);
  });

  it("setDebugHidden forwards false instead of hardcoding true", async () => {
    await setDebugHidden(231, false);
    expect(h.byNameCalls).toEqual([[SET_DEBUG_HIDDEN_FQN, 231, false]]);
  });

  it("setDebugHidden propagates ByName rejection", async () => {
    h.nextError = new Error("boom");
    await expect(setDebugHidden(3, true)).rejects.toThrow("boom");
  });

  it("exportOthersLoot passes on what to export, and the path of the file", async () => {
    h.nextValue = "/home/hero/loot.txt";
    await expect(exportOthersLoot("Hero", "Europe", "week")).resolves.toBe("/home/hero/loot.txt");
    expect(h.byNameCalls).toEqual([
      [
        "github.com/cantalupo555/albion-lens/internal/gui.Service.ExportOthersLoot",
        "Hero",
        "Europe",
        "week",
      ],
    ]);
    h.nextError = new Error("disk full");
    await expect(exportOthersLoot("Hero", "Europe", "week")).rejects.toThrow("disk full");
  });

  it("getRunChests passes on the run and what comes back", async () => {
    const chests = [{ name: "Chest", items: [] }];
    h.nextValue = chests;
    await expect(getRunChests("2026-12-30T21:46:25Z")).resolves.toBe(chests);
    expect(h.byNameCalls).toEqual([
      [
        "github.com/cantalupo555/albion-lens/internal/gui.Service.GetRunChests",
        "2026-12-30T21:46:25Z",
      ],
    ]);
    h.nextError = new Error("not started");
    await expect(getRunChests("2026-12-30T21:46:25Z")).rejects.toThrow("not started");
  });

  it("startPlaySession calls ByName with the full FQN", async () => {
    await startPlaySession();
    expect(h.byNameCalls).toEqual([
      ["github.com/cantalupo555/albion-lens/internal/gui.Service.StartPlaySession"],
    ]);
  });

  it("chooseGameFolder calls ByName with the full FQN", async () => {
    await chooseGameFolder();
    expect(h.byNameCalls).toEqual([
      ["github.com/cantalupo555/albion-lens/internal/gui.Service.ChooseGameFolder"],
    ]);
  });

  it("asks about updates with the full FQNs", async () => {
    await checkUpdate();
    await openUpdatePage();
    expect(h.byNameCalls).toEqual([
      ["github.com/cantalupo555/albion-lens/internal/gui.Service.CheckUpdate"],
      ["github.com/cantalupo555/albion-lens/internal/gui.Service.OpenUpdatePage"],
    ]);
  });

  it("asks about the market with the full FQNs, and passes on the answers", async () => {
    const service = "github.com/cantalupo555/albion-lens/internal/gui.Service.";
    h.nextValue = [{ id: "bags", name: "Bags", subs: [] }];
    await expect(getMarketCategories()).resolves.toEqual(h.nextValue);
    h.nextValue = { items: [], more: false };
    await expect(searchItems("bag", "bags", 4, 1)).resolves.toEqual(h.nextValue);
    h.nextValue = [{ place: "Lymhurst", quality: 1, sell: null, buy: null }];
    await expect(getMarketPrices("Asia", "T4_BAG")).resolves.toEqual(h.nextValue);
    expect(h.byNameCalls).toEqual([
      [`${service}GetMarketCategories`],
      [`${service}SearchItems`, "bag", "bags", 4, 1],
      [`${service}GetMarketPrices`, "Asia", "T4_BAG"],
    ]);
    for (const call of [
      () => getMarketCategories(),
      () => searchItems("bag", "", 0, -1),
      () => getMarketPrices("Asia", "T4_BAG"),
    ]) {
      h.nextError = new Error("boom");
      await expect(call()).rejects.toThrow("boom");
    }
  });

  it("passes on what the update calls answer", async () => {
    h.nextValue = null;
    await expect(checkUpdate()).resolves.toBeNull();
    h.nextValue = { version: "0.11.0", current: "0.10.0" };
    await expect(checkUpdate()).resolves.toEqual({ version: "0.11.0", current: "0.10.0" });
    h.nextError = new Error("boom");
    await expect(checkUpdate()).rejects.toThrow("boom");
    h.nextError = new Error("boom");
    await expect(openUpdatePage()).rejects.toThrow("boom");
  });

  it("chooseGameFolder propagates ByName rejection", async () => {
    h.nextError = new Error("boom");
    await expect(chooseGameFolder()).rejects.toThrow("boom");
  });

  it("startPlaySession propagates ByName rejection", async () => {
    h.nextError = new Error("boom");
    await expect(startPlaySession()).rejects.toThrow("boom");
  });

  it("subscribes with literal event names and unwraps ev.data", () => {
    const snapSeen: unknown[] = [];
    const eventsSeen: unknown[] = [];
    const logSeen: unknown[] = [];
    const offSnapshot = onSnapshot((s) => {
      snapSeen.push(s);
    });
    const offEvents = onEvents((b) => {
      eventsSeen.push(b);
    });
    const offLog = onLog((l) => {
      logSeen.push(l);
    });

    expect([...h.handlers.keys()].sort()).toEqual([
      "albion:events",
      "albion:log",
      "albion:snapshot",
    ]);

    h.handlers.get("albion:snapshot")?.({ data: { player: "Tester" } });
    expect(snapSeen).toEqual([{ player: "Tester" }]);
    expect(eventsSeen).toEqual([]);
    expect(logSeen).toEqual([]);

    h.handlers.get("albion:events")?.({ data: [{ type: "fame" }] });
    expect(eventsSeen).toEqual([[{ type: "fame" }]]);
    expect(snapSeen).toEqual([{ player: "Tester" }]);

    h.handlers.get("albion:log")?.({ data: { level: "info", message: "hi" } });
    expect(logSeen).toEqual([{ level: "info", message: "hi" }]);

    offEvents();
    expect(h.handlers.has("albion:events")).toBe(false);
    expect(h.handlers.has("albion:snapshot")).toBe(true);
    expect(h.handlers.has("albion:log")).toBe(true);
    offSnapshot();
    expect(h.handlers.has("albion:snapshot")).toBe(false);
    expect(h.handlers.has("albion:log")).toBe(true);
    offLog();
    expect(h.handlers.has("albion:log")).toBe(false);
  });
});

import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  store: null as unknown as typeof import("./store"),
  handlers: new Map<string, (arg: never) => void>(),
  offs: [] as string[],
  getSnapshotCalls: 0,
  setDebugCalls: [] as boolean[],
  snapValue: null as unknown,
  throwDashboard: false,
  throwEventLog: false,
  throwSettings: false,
}));

vi.mock("./api", () => ({
  onSnapshot: (cb: never) => {
    h.handlers.set("snapshot", cb);
    return () => {
      h.offs.push("snapshot");
    };
  },
  onEvents: (cb: never) => {
    h.handlers.set("events", cb);
    return () => {
      h.offs.push("events");
    };
  },
  onLog: (cb: never) => {
    h.handlers.set("log", cb);
    return () => {
      h.offs.push("log");
    };
  },
  getSnapshot: async () => {
    h.getSnapshotCalls++;
    return h.snapValue;
  },
  setDebug: async (b: boolean) => {
    h.setDebugCalls.push(b);
  },
}));

vi.mock("./views/Dashboard", () => ({
  default: () => {
    if (h.throwDashboard) throw new Error("dashboard boom");
    return <div>MockDashboard</div>;
  },
}));

vi.mock("./views/EventLog", () => ({
  default: () => {
    if (h.throwEventLog) throw new Error("eventlog boom");
    return <div>MockEventLog</div>;
  },
}));

vi.mock("./views/Settings", () => ({
  default: () => {
    if (h.throwSettings) throw new Error("settings boom");
    return <div>MockSettings</div>;
  },
}));

beforeEach(async () => {
  vi.resetModules();
  h.handlers.clear();
  h.offs.length = 0;
  h.getSnapshotCalls = 0;
  h.setDebugCalls.length = 0;
  h.throwDashboard = false;
  h.throwEventLog = false;
  h.throwSettings = false;
  const store = await import("./store");
  h.snapValue = store.emptySnapshot();
  h.store = store;
});

describe("App wiring", () => {
  it("subscribes and loads the initial snapshot on mount, unsubscribing on dispose", async () => {
    const { createComponent, createRoot } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    let dispose: (() => void) | undefined;
    h.snapValue = { ...h.store.emptySnapshot(), player: "Settled" };
    const html = renderToString(() =>
      createRoot((d) => {
        dispose = d;
        return createComponent(App, {});
      }),
    );
    expect(html).toContain("MockDashboard");
    expect(html.match(/aria-current/g)).toHaveLength(1);
    expect(html).not.toContain('role="alert"');
    const dashIdx = html.indexOf('data-view="dashboard"');
    expect(dashIdx).toBeGreaterThan(-1);
    expect(html.slice(dashIdx, dashIdx + 220)).toContain('aria-current="page"');
    const logIdx = html.indexOf('data-view="eventlog"');
    expect(html.slice(logIdx, logIdx + 220)).not.toContain('aria-current="page"');
    expect(html.slice(logIdx, logIdx + 420)).toContain('aria-keyshortcuts="2"');
    expect(html.slice(logIdx, logIdx + 420)).toMatch(/<kbd>(?:<!--\$-->)?2(?:<!--\/>-->)?<\/kbd>/);
    const dashSeg = html.slice(dashIdx, dashIdx + 420);
    expect(dashSeg).toContain('aria-keyshortcuts="1"');
    expect(dashSeg).toMatch(/<kbd>(?:<!--\$-->)?1(?:<!--\/>-->)?<\/kbd>/);
    const settingsIdx = html.indexOf('data-view="settings"');
    const settingsSeg = html.slice(settingsIdx, settingsIdx + 420);
    expect(settingsSeg).toContain('aria-keyshortcuts="3"');
    expect(settingsSeg).toMatch(/<kbd>(?:<!--\$-->)?3(?:<!--\/>-->)?<\/kbd>/);
    expect(html).toContain("Event Log");
    expect(html).toContain("Settings");
    expect(html).not.toContain("MockEventLog");
    expect(html).not.toContain("MockSettings");
    expect(h.getSnapshotCalls).toBe(1);
    expect(h.offs).toEqual([]);
    // The initial pull settles the gate with the distinctive snapshot.
    for (let i = 0; i < 20 && h.store.snapshot().player !== "Settled"; i++) {
      await Promise.resolve();
    }
    expect(h.store.snapshot().player).toBe("Settled");
    const fireEvents = h.handlers.get("events") as unknown as (batch: unknown[]) => void;
    const fireLog = h.handlers.get("log") as unknown as (log: unknown) => void;
    const fireSnapshot = h.handlers.get("snapshot") as unknown as (s: unknown) => void;
    fireEvents([{ type: "fame", message: "app-event", timestamp: "2026-12-06T15:04:05Z" }]);
    fireLog({ level: "info", message: "app-log", timestamp: "2026-12-06T15:04:05Z" });
    fireSnapshot({ player: "Live" });
    expect(h.store.snapshot().player).toBe("Live");
    expect(h.store.events().map((e) => e.message)).toEqual(["app-event"]);
    expect(h.store.logs().map((l) => l.message)).toEqual(["app-log"]);
    expect(h.handlers.has("snapshot")).toBe(true);
    expect(h.handlers.has("events")).toBe(true);
    expect(h.handlers.has("log")).toBe(true);
    dispose?.();
    expect(h.offs).toEqual(expect.arrayContaining(["snapshot", "events", "log"]));
  });

  it("renders the seeded non-default view and names it current", async () => {
    h.store.setActiveView("eventlog");
    const { createComponent } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("MockEventLog");
    expect(html).not.toContain("MockDashboard");
    expect(html.match(/aria-current/g)).toHaveLength(1);
    const eventlogIdx = html.indexOf('data-view="eventlog"');
    expect(html.slice(eventlogIdx, eventlogIdx + 220)).toContain('aria-current="page"');
    const statusIdx = html.indexOf('role="status"');
    expect(statusIdx).toBeGreaterThan(-1);
    expect(html.slice(statusIdx, statusIdx + 160)).toContain("Event Log");
    h.store.setActiveView("settings");
    const htmlSettings = renderToString(() => createComponent(App, {}));
    expect(htmlSettings).toContain("MockSettings");
    expect(htmlSettings).not.toContain("MockEventLog");
    const settingsIdx = htmlSettings.indexOf('data-view="settings"');
    expect(htmlSettings.slice(settingsIdx, settingsIdx + 220)).toContain('aria-current="page"');
    const settingsStatusIdx = htmlSettings.indexOf('role="status"');
    const settingsStatusSeg = htmlSettings.slice(
      settingsStatusIdx,
      htmlSettings.indexOf("</p>", settingsStatusIdx),
    );
    expect(settingsStatusSeg).toContain("Settings");
    expect(settingsStatusSeg).not.toContain("MockSettings");
  });

  it("re-applies a persisted debug preference through App wiring on settle", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => "true",
      setItem: () => {},
      removeItem: () => {},
    });
    try {
      const { createComponent } = await import("solid-js");
      const { renderToString } = await import("solid-js/web");
      const App = (await import("./App")).default;
      renderToString(() => createComponent(App, {}));
      for (let i = 0; i < 20 && h.setDebugCalls.length === 0; i++) {
        await Promise.resolve();
      }
      expect(h.setDebugCalls).toEqual([true]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("shows the hoisted load-error banner above the views", async () => {
    h.store.setLoadError("boom-app");
    const { createComponent } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("boom-app");
    expect(html).toContain('role="alert"');
    expect(html.indexOf("boom-app")).toBeLessThan(html.indexOf("MockDashboard"));
    expect(html.indexOf("boom-app")).toBeLessThan(html.indexOf("<main"));
  });

  it("re-applies a persisted false preference through App wiring on settle", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => "false",
      setItem: () => {},
      removeItem: () => {},
    });
    try {
      h.snapValue = { ...h.store.emptySnapshot(), debug: true };
      const { createComponent } = await import("solid-js");
      const { renderToString } = await import("solid-js/web");
      const App = (await import("./App")).default;
      renderToString(() => createComponent(App, {}));
      for (let i = 0; i < 20 && h.setDebugCalls.length === 0; i++) {
        await Promise.resolve();
      }
      expect(h.setDebugCalls).toEqual([false]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("keeps navigation usable when Dashboard throws and another view is selected", async () => {
    h.throwDashboard = true;
    h.store.setActiveView("eventlog");
    const { createComponent } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("MockEventLog");
    expect(html).toContain("Settings");
    expect(html).not.toContain("Something went wrong");
  });

  it("falls back per-view while navigation survives EventLog and Settings crashes", async () => {
    const { createComponent } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    h.throwEventLog = true;
    h.store.setActiveView("eventlog");
    const htmlLog = renderToString(() => createComponent(App, {}));
    expect(htmlLog).toContain("Something went wrong:");
    expect(htmlLog).toContain('role="alert"');
    expect(htmlLog).toContain("eventlog boom");
    expect(htmlLog).toContain("Dashboard");
    expect(htmlLog).toContain("Settings");
    h.throwEventLog = false;
    h.throwSettings = true;
    h.store.setActiveView("settings");
    const htmlSettings = renderToString(() => createComponent(App, {}));
    expect(htmlSettings).toContain("Something went wrong:");
    expect(htmlSettings).toContain('role="alert"');
    expect(htmlSettings).toContain("settings boom");
    expect(htmlSettings).toContain("Event Log");
  });

  it("renders the ErrorBoundary fallback when Dashboard throws", async () => {
    h.throwDashboard = true;
    const { createComponent } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain("Error: dashboard boom");
  });
});

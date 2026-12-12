import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  handlers: new Map<string, (arg: never) => void>(),
  offs: [] as string[],
  getSnapshotCalls: 0,
  snapValue: null as unknown,
  throwDashboard: false,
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
}));

vi.mock("./views/Dashboard", () => ({
  default: () => {
    if (h.throwDashboard) throw new Error("dashboard boom");
    return <div>MockDashboard</div>;
  },
}));

beforeEach(async () => {
  vi.resetModules();
  h.handlers.clear();
  h.offs.length = 0;
  h.getSnapshotCalls = 0;
  h.throwDashboard = false;
  const store = await import("./store");
  h.snapValue = store.emptySnapshot();
});

describe("App wiring", () => {
  it("subscribes and loads the initial snapshot on mount, unsubscribing on dispose", async () => {
    const { createComponent, createRoot } = await import("solid-js");
    const { renderToString } = await import("solid-js/web");
    const App = (await import("./App")).default;
    let dispose: (() => void) | undefined;
    const html = renderToString(() =>
      createRoot((d) => {
        dispose = d;
        return createComponent(App, {});
      }),
    );
    expect(html).toContain("MockDashboard");
    expect(h.getSnapshotCalls).toBeGreaterThan(0);
    expect(h.handlers.has("snapshot")).toBe(true);
    expect(h.handlers.has("events")).toBe(true);
    expect(h.handlers.has("log")).toBe(true);
    dispose?.();
    expect(h.offs).toEqual(expect.arrayContaining(["snapshot", "events", "log"]));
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

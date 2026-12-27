process.env.TZ = "America/New_York";

import { beforeEach, describe, expect, it, vi } from "vitest";
import type { PlaySessionDTO } from "./api";

type HandlerDeps = Parameters<typeof import("./store").createStartSessionHandler>[0];

const h = vi.hoisted(() => ({
  startPlaySession: async () => {},
  deps: undefined as unknown,
  initialError: "",
}));

vi.mock("./api", () => ({ startPlaySession: h.startPlaySession }));

// Rendering on the server never runs click handlers, so capture what the
// view hands to the start handler instead.
vi.mock("./store", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./store")>();
  return {
    ...actual,
    createStartSessionHandler: (deps: HandlerDeps) => {
      h.deps = deps;
      if (h.initialError) deps.onError(h.initialError);
      return actual.createStartSessionHandler(deps);
    },
  };
});

let store: typeof import("./store");
let render: () => string;

beforeEach(async () => {
  vi.resetModules();
  h.deps = undefined;
  h.initialError = "";
  const { createComponent, renderToString } = await import("@solidjs/web");
  store = await import("./store");
  const Sessions = (await import("./views/Sessions")).default;
  render = () => renderToString(() => createComponent(Sessions, {}));
});

function session(partial: Partial<PlaySessionDTO>): PlaySessionDTO {
  return {
    started_at: "2026-12-06T15:00:00Z",
    ended_at: "2026-12-06T17:00:00Z",
    active: false,
    server: "Americas",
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

describe("Sessions view", () => {
  it("shows an empty state with the manual start", () => {
    const html = render();
    expect(html).toContain("No sessions yet.");
    expect(html).toContain("One starts by itself when you play");
    expect(html).toContain("Start new session");
  });

  it("wires the start handler to the backend, the pending state and the error line", () => {
    expect(render()).not.toContain('role="alert"');
    const deps = h.deps as HandlerDeps;
    expect(deps.startPlaySession).toBe(h.startPlaySession);
    expect(deps.begin()).toBe(true);
    expect(render()).toContain('aria-disabled="true"');
    deps.finish();
    expect(render()).not.toContain("aria-disabled");
    h.initialError = "start boom";
    const html = render();
    expect(html).toContain('role="alert"');
    expect(html).toContain("start boom");
  });

  it("lists sessions in the given order with every column", () => {
    store.applySnapshot({
      ...store.emptySnapshot(),
      play_sessions: [
        session({ server: "Europe", active: true, ended_at: "2026-12-06T15:00:30Z", fame: 777 }),
        session({ fame: 8000, silver: 9100, loot: 14, kills: 5, deaths: 3 }),
        session({ ended_at: "2026-12-06T15:01:00Z", fame: 10 }),
      ],
    });
    const html = render();
    const headers = [...html.matchAll(/<th\b[^>]*>(.*?)<\/th>/gs)].map((m) => m[1].trim());
    expect(headers).toEqual([
      "Date",
      "Duration",
      "Server",
      "Fame",
      "Fame/h",
      "Silver",
      "Loot",
      "Kills",
      "Deaths",
    ]);
    const rows = html
      .split("<tr")
      .slice(2)
      .map((row) => row.replace(/<!--.*?-->/g, ""));
    expect(rows).toHaveLength(3);
    const cells = rows.map((row) =>
      [...row.matchAll(/<td[^>]*>(.*?)<\/td>/gs)].map((m) => m[1].replace(/<[^>]*>/g, "").trim()),
    );
    expect(cells[0][0]).toContain("Active");
    expect(cells[0].slice(1, 5)).toEqual(["30s", "Europe", "777", "—"]);
    expect(cells[1][0]).toBe("2026-12-06 10:00");
    expect(cells[1].slice(1)).toEqual([
      "2h 0m 0s",
      "Americas",
      "8,000",
      "4,000",
      "9,100",
      "14",
      "5",
      "3",
    ]);
    // One minute is the shortest session with a rate.
    expect(cells[2].slice(1, 5)).toEqual(["1m 0s", "Americas", "10", "600"]);
  });
});

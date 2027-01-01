import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ startPlaySession: vi.fn<() => Promise<void>>() }));

vi.mock("./api", () => ({ startPlaySession: h.startPlaySession }));

import type { PlaySessionDTO } from "./api";
import { applySnapshot, emptySnapshot } from "./store";
import Sessions from "./views/Sessions";

let dispose: (() => void) | undefined;

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
  h.startPlaySession.mockReset();
});

function mountAndClick(): void {
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Sessions />, root);
  const button = [...root.querySelectorAll("button")].find((b) =>
    b.textContent?.includes("Start new session"),
  );
  expect(h.startPlaySession).not.toHaveBeenCalled();
  button?.click();
}

it("starts a session when the button is clicked", () => {
  h.startPlaySession.mockResolvedValue();
  mountAndClick();
  expect(h.startPlaySession).toHaveBeenCalledTimes(1);
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("shows the error of a failed start", async () => {
  h.startPlaySession.mockRejectedValue(new Error("boom"));
  mountAndClick();
  await vi.waitFor(() =>
    expect(document.querySelector('[role="alert"]')?.textContent).toContain(
      "Could not start a new session: Error: boom",
    ),
  );
});

it("keeps the table rows when a new snapshot arrives", () => {
  // Every snapshot brings new objects, once a second.
  const update = (fame: number) => {
    const session = (server: string): PlaySessionDTO => ({
      started_at: "2026-12-06T15:00:00Z",
      ended_at: "2026-12-06T17:00:00Z",
      active: false,
      server,
      fame,
      silver: 0,
      respec: 0,
      respec_silver: 0,
      kills: 0,
      deaths: 0,
      loot: 0,
    });
    applySnapshot({
      ...emptySnapshot(),
      play_sessions: [session("Europe"), session("Asia")],
    });
    flush();
  };
  update(111);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Sessions />, root);
  const rows = [...root.querySelectorAll("tbody tr")];
  expect(rows).toHaveLength(2);
  expect(rows[0].textContent).toContain("111");
  update(222);
  const after = [...root.querySelectorAll("tbody tr")];
  expect(after[0].textContent).toContain("222");
  expect(after[0]).toBe(rows[0]);
  expect(after[1]).toBe(rows[1]);
});

it("tells the silver in dollars for the server whose prices are known", () => {
  const session = (server: string, silver: number): PlaySessionDTO => ({
    started_at: "2026-12-06T15:00:00Z",
    ended_at: "2026-12-06T17:00:00Z",
    active: false,
    server,
    fame: 1,
    silver,
    respec: 0,
    respec_silver: 0,
    kills: 0,
    deaths: 0,
    loot: 0,
  });
  const show = (known: boolean) => {
    applySnapshot({
      ...emptySnapshot(),
      server: { name: "Europe", known: true },
      dollars: known
        ? {
            premium_usd: 14.95,
            premium_silver: 37_076_250,
            gold_price: 9887,
            seen_at: "2027-01-01T03:37:08Z",
          }
        : null,
      play_sessions: [
        session("Europe", 1_000_000),
        session("Asia", 1_000_000),
        session("Europe", 0),
      ],
    });
    flush();
  };
  const silver = () =>
    [...document.querySelectorAll("tbody tr")].map((r) => [
      r.children[5]?.textContent,
      r.children[5]?.childElementCount,
    ]);
  const without = [
    ["1,000,000", 0],
    ["1,000,000", 0],
    ["0", 0],
  ];
  show(false);
  dispose = render(() => <Sessions />, document.body);
  flush();
  expect(silver()).toEqual(without);
  show(true); // the price can come after the page
  expect(silver()).toEqual([["1,000,000≈ US$0.40", 1], ...without.slice(1)]);
  show(false);
  expect(silver()).toEqual(without);
});

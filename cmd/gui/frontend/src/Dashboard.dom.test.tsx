// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, expect, it } from "vitest";
import { DOLLARS_HINT } from "./dollars";
import { applySnapshot, emptySnapshot } from "./store";
import Dashboard from "./views/Dashboard";

let dispose: (() => void) | undefined;

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
  applySnapshot(emptySnapshot());
  flush();
});

// The page opens before the first numbers arrive.
it("names the first day of the totals when it becomes known", () => {
  dispose = render(() => <Dashboard />, document.body);
  flush();
  expect(document.body.textContent).toContain("Total: 0");
  applySnapshot({ ...emptySnapshot(), totals_since: "2020-12-27" });
  flush();
  expect(document.body.textContent).toContain("Since Dec 27, 2020: 0");
  expect(document.body.textContent).not.toContain("Total: 0");
});

it("tells in dollars the silver of the session, by the prices of its server", () => {
  dispose = render(() => <Dashboard />, document.body);
  const cards = (server: string, silver: number) => {
    applySnapshot({
      ...emptySnapshot(),
      server: { name: "Europe", known: true },
      dollars: {
        premium_usd: 14.95,
        premium_silver: 37_076_250,
        gold_price: 9887,
        seen_at: "2027-01-01T03:37:08Z",
      },
      play_sessions: [
        {
          started_at: "2027-01-01T15:00:00Z",
          ended_at: "2027-01-01T17:00:00Z",
          active: true,
          server,
          fame: 1_000_000,
          silver,
          respec: 1_000_000,
          respec_silver: 1_000_000,
          kills: 0,
          deaths: 0,
          loot: 0,
        },
      ],
    });
    flush();
    const section = document.querySelector('[aria-labelledby="session-heading"]');
    return [...(section?.querySelectorAll(".rounded-xl") ?? [])]
      .map((card) => card.textContent ?? "")
      .filter((text) => text.includes("US$"));
  };
  const hinted = () =>
    [...document.querySelectorAll(`[title="${DOLLARS_HINT}"]`)].map((e) => e.textContent);
  expect(cards("Europe", 1_000_000)).toEqual([
    expect.stringMatching(/^Silver1,000,000500,000 per hour≈ US\$0\.40Today/),
  ]);
  expect(hinted()).toEqual(["≈ US$0.40"]);
  expect(cards("Europe", 0)).toEqual([]);
  expect(hinted()).toEqual([]);
  expect(cards("Asia", 1_000_000)).toEqual([]);
});

// @vitest-environment jsdom

import { afterEach, beforeEach, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ setDollars: vi.fn<(on: boolean) => Promise<void>>() }));

vi.mock("./api", () => ({
  ...h,
  checkUpdate: vi.fn(async () => null),
  chooseGameFolder: vi.fn(),
  getLoot: vi.fn(async () => ({ characters: [], error: "" })),
  openUpdatePage: vi.fn(),
  setDebug: vi.fn(),
}));

// As in the game on 2027-01-01.
const PRICES = {
  premium_usd: 14.95,
  premium_silver: 37_076_250,
  gold_price: 9887,
  seen_at: new Date(2027, 0, 1, 4, 37).toISOString(),
};

let saved: Map<string, string>;
let dispose: (() => void) | undefined;
let flush: () => void;
let show: (silver: number | null, prices: typeof PRICES | null) => void;

/** Opens the app again: the modules forget everything but what was saved. */
async function start(): Promise<void> {
  dispose?.();
  document.body.replaceChildren();
  vi.resetModules();
  const { render } = await import("@solidjs/web");
  ({ flush } = await import("solid-js"));
  const store = await import("./store");
  const { default: Dashboard } = await import("./views/Dashboard");
  const { default: Settings } = await import("./views/Settings");
  show = (silver, dollars) => {
    const balance = silver === null ? null : { silver, gold: 150 };
    store.applySnapshot({ ...store.emptySnapshot(), balance, dollars });
    flush();
  };
  dispose = render(
    () => (
      <>
        <Dashboard />
        <Settings />
      </>
    ),
    document.body,
  );
  flush();
}

beforeEach(async () => {
  saved = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
  h.setDollars.mockReset().mockResolvedValue();
  await start();
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

const card = () => document.querySelector('[aria-labelledby="dollars-heading"]')?.textContent;
const toggle = () => document.querySelector("#settings-dollars-toggle") as HTMLInputElement;

it("tells what the silver would cost in the shop", () => {
  show(11_368_236, PRICES);
  expect(card()).toContain("≈ US$4.58");
  expect(card()).toContain("30% of 30 days of Premium · 25,708,014 silver missing");
  expect(card()).toContain("US$14.95 (37,076,250 silver in the game)");
  expect(card()).toContain("1 gold was 9,887 silver on 2027-01-01 04:37.");
  show(37_076_249, PRICES);
  expect(card()).toContain("99% of 30 days of Premium · 1 silver missing");
  show(37_076_250, PRICES);
  expect(card()).toContain("≈ US$14.95Enough for 30 days of Premium");
  show(10_000, PRICES);
  expect(card()).toContain("< US$0.01");
  show(0, PRICES);
  expect(card()).toContain("≈ US$0.00");
});

it("shows nothing without the silver or a price", () => {
  show(null, PRICES);
  expect(card()).toBeUndefined();
  show(11_368_236, null);
  expect(card()).toBeUndefined();
});

it("hides the dollars when the user wants, also in the next run", async () => {
  show(11_368_236, PRICES);
  expect(toggle().checked).toBe(true);
  h.setDollars.mockRejectedValueOnce(new Error("not started"));
  toggle().click();
  flush();
  expect(card()).toBeUndefined();
  expect(h.setDollars.mock.calls).toEqual([[false]]);
  await start();
  show(11_368_236, PRICES);
  expect(toggle().checked).toBe(false);
  expect(card()).toBeUndefined();
  toggle().click();
  flush();
  expect(card()).toContain("≈ US$4.58");
  expect(h.setDollars).toHaveBeenLastCalledWith(true);
  await start();
  expect(toggle().checked).toBe(true);
});

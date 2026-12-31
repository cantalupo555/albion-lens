// @vitest-environment jsdom

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { GatheringDTO } from "./api";

const api = vi.hoisted(() => ({ getGathering: vi.fn() }));
vi.mock("./api", () => api);

import { REFRESH_MS } from "./history";
import Gathering from "./views/Gathering";

// Written by the backend's test, so that both sides agree on the format.
const read = (): GatheringDTO =>
  JSON.parse(
    readFileSync(
      fileURLToPath(
        new URL("../../../../internal/gui/testdata/gathering.json", `file://${__filename}`),
      ),
      "utf8",
    ),
  );

let dispose: (() => void) | undefined;

beforeEach(() => {
  localStorage.clear();
  vi.useFakeTimers();
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  api.getGathering.mockReset();
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

async function open(data: GatheringDTO) {
  api.getGathering.mockResolvedValue(data);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Gathering />, root);
  flush();
  await settle();
}

const text = () => document.body.textContent ?? "";
const click = (label: string) => {
  [...document.querySelectorAll("button")].find((b) => b.textContent === label)?.click();
  flush();
};
const cards = () =>
  [...document.querySelectorAll(".grid > div")].map((card) =>
    [...card.querySelectorAll("p")].map((p) => p.textContent),
  );
const table = (id: string) =>
  [...document.querySelectorAll(`section[aria-labelledby="${id}"] table tr`)].map((row) =>
    [...row.children].map((cell) => cell.textContent?.replace("🎒", "")),
  );

it("shows today first, with totals, resources and maps", async () => {
  await open(read());
  expect(cards()).toEqual([
    ["Estimated value", "3,247", "Without 5 of unknown value"],
    ["Value per hour", "9,277", "Silver, while gathering"],
    ["Resources", "17", "3 from bonus yield, 1 from Premium"],
    ["Time gathering", "21m 0s", "10 harvests, without long pauses"],
  ]);
  expect(table("gathering-resources")).toEqual([
    ["Resource", "Amount", "Bonus", "Premium", "Est. value"],
    ["name of T6_WOOD", "3", "0", "0", "2,361"],
    ["name of T5_ROCK", "9", "3", "1", "885"],
    ["name of #5", "5", "0", "0", "–"],
  ]);
  expect(table("gathering-maps")).toEqual([
    ["Map", "Amount", "Bonus", "Premium", "Est. value", "Value/h"],
    ["4000", "11", "3", "1", "2,460", "24,600"],
    ["9999-X", "6", "0", "0", "787", "7,870"],
  ]);
  const icons = [...document.querySelectorAll("img")].map((img) => img.getAttribute("src"));
  expect(icons).toEqual(["/icons/T6_WOOD.png", "/icons/T5_ROCK.png"]);
});

it("changes the period", async () => {
  await open(read());
  const amount = () => cards()[2]?.[1];
  const amounts = ["Last session", "7 days", "30 days", "All", "Today"].map((label) => {
    click(label);
    const on = [...document.querySelectorAll('[aria-pressed="true"]')].map((b) => b.textContent);
    expect(on).toEqual([label]);
    return amount();
  });
  expect(amounts).toEqual(["6", "18", "20", "28", "17"]);
  click("7 days");
  expect(table("gathering-maps").map((row) => row[0])).toContain("Unknown");
});

it("changes the character, and tells when a period has nothing", async () => {
  await open(read());
  const select = document.querySelector("select") as HTMLSelectElement;
  expect([...select.options].map((o) => o.text)).toEqual(["Alt (Asia)", "Hero (Europe)"]);
  expect(select.value).toBe("Europe/Hero");
  select.value = "Asia/Alt";
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
  expect(text()).toContain("Nothing gathered in this period.");
  expect(text()).toContain("Alt has a history since 2026-12-01");
  click("30 days");
  expect(cards()[0]).toEqual(["Estimated value", "50", "Silver"]);
  expect(cards()[1]?.[1]).toBe("–"); // a single harvest has no rate
  expect(cards()[2]?.[2]).toBe("0 from bonus yield");
  expect(table("gathering-resources")[0]).not.toContain("Premium");
});

it("follows the harvests, and keeps the last ones when reading fails", async () => {
  const data = read();
  await open(data);
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("Americas: cannot read");
  const next = read();
  next.error = "";
  const today = next.characters[0]?.periods.today;
  if (today?.resources[0]) {
    today.amount = 18;
    today.resources[0].amount = 4;
  }
  api.getGathering.mockResolvedValue(next);
  await settle(REFRESH_MS);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  expect(cards()[2]?.[1]).toBe("18");
  expect(table("gathering-resources")[1]?.[1]).toBe("4");
  api.getGathering.mockRejectedValue(new Error("gone"));
  await settle(REFRESH_MS);
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("gone");
  expect(cards()[2]?.[1]).toBe("18");
});

it("explains an empty history", async () => {
  await open({ characters: [], error: "" });
  expect(text()).toContain("Nothing gathered yet.");
  expect(document.querySelector("select")).toBeNull();
});

it("keeps the period for the next visit, apart from the one of the loot", async () => {
  localStorage.setItem("albion-lens.loot-period.v1", "all");
  const chosen = () =>
    [...document.querySelectorAll('[aria-pressed="true"]')].map((b) => b.textContent);
  await open(read());
  expect(chosen()).toEqual(["Today"]);
  click("Last session");
  dispose?.(); // to another page
  document.body.replaceChildren();
  await open(read());
  expect(chosen()).toEqual(["Last session"]);
});

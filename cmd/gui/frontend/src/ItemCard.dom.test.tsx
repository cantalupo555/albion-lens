// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, expect, it } from "vitest";
import ItemCard from "./components/ItemCard";

let dispose: (() => void) | undefined;

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
});

const show = (value: number, valued: boolean, blackMarket: number) => {
  dispose?.();
  const item = { item: "T4_BAG", name: "Adept's Bag", amount: 1, quality: 0 };
  dispose = render(
    () => <ItemCard {...item} value={value} valued={valued} blackMarket={blackMarket} />,
    document.body,
  );
  flush();
  return [...document.querySelectorAll("p")].slice(1).map((p) => [p.textContent, p.className]);
};

it("marks an item that is worth more on the Black Market", () => {
  const more = expect.stringContaining("text-gold-bright");
  const plain = expect.stringContaining("text-mist");
  expect(show(1000, true, 0)).toHaveLength(1);
  expect(show(1000, true, 1001)[1]).toEqual(["Black Market: 1,001", more]);
  expect(show(1000, true, 1000)[1]).toEqual(["Black Market: 1,000", plain]);
  expect(show(0, false, 900)).toEqual([
    ["Unknown value", plain],
    ["Black Market: 900", plain], // nothing to compare it with
  ]);
});

it("keeps a bag of the same size in place of the picture", () => {
  show(1, true, 0);
  const picture = document.querySelector("img");
  expect(picture?.className).toContain("size-12");
  expect(picture?.parentElement?.className).toContain("size-12");
  expect(picture?.parentElement?.querySelector("span")?.className).toBe("text-3xl");
});

// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, expect, it } from "vitest";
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

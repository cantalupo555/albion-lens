import { render } from "@solidjs/web";
import { afterEach, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ startPlaySession: vi.fn<() => Promise<void>>() }));

vi.mock("./api", () => ({ startPlaySession: h.startPlaySession }));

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

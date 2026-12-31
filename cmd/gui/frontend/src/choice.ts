import { createSignal } from "solid-js";
import { loadChoice, saveChoice } from "./settingsStorage";

/** One of the options of a page, which stays chosen when the user comes back to it. */
export function createChoice<T extends string>(
  name: string,
  options: readonly { id: T }[],
  fallback: T,
) {
  const [choice, setChoice] = createSignal<string>(loadChoice(name, options, fallback));
  const choose = (id: T) => {
    setChoice(() => id);
    saveChoice(name, id);
  };
  return [() => choice() as T, choose] as const;
}

import { createSignal, onSettled } from "solid-js";

/** The histories change with play, and nothing announces it. */
export const REFRESH_MS = 5000;

/** Reads a history now and then at each interval, keeping the last one that could be read. */
export function createHistory<T extends { error: string }>(
  get: () => Promise<T>,
  interval = REFRESH_MS,
) {
  const [data, setData] = createSignal<T | undefined>(undefined);
  const [error, setError] = createSignal("");

  onSettled(() => {
    let closed = false;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      let next: T | undefined;
      let failure = "";
      try {
        next = await get();
        failure = next.error && `Some histories could not be read. ${next.error}`;
      } catch (err: unknown) {
        failure = `Could not read the history: ${String(err)}`;
      }
      if (closed) {
        return;
      }
      if (next) {
        const read = next;
        setData(() => read);
      }
      setError(failure);
      timer = setTimeout(refresh, interval);
    };
    void refresh();
    return () => {
      closed = true;
      clearTimeout(timer);
    };
  });

  return { data, error };
}

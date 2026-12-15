import { createSignal, For, Show } from "solid-js";
import { setDebugHidden } from "../api";
import { formatInt } from "../format";
import {
  createDebugFilterChangeHandler,
  createPendingToggle,
  debugFilterRowFailed,
  snapshot,
} from "../store";

export default function DebugFilter() {
  const [error, setError] = createSignal("");
  const [failedCode, setFailedCode] = createSignal<number | undefined>(undefined);
  const toggle = createPendingToggle();

  const onToggle = createDebugFilterChangeHandler({
    begin: () => toggle.begin(),
    finish: () => toggle.finish(),
    setDebugHidden,
    onError: setError,
    getError: error,
    setFailedCode,
  });

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="debugfilter-heading">
        <h2
          id="debugfilter-heading"
          class="text-sm font-semibold uppercase tracking-wider text-mist"
        >
          Debug filter
        </h2>
        <p class="mt-1 text-xs text-mist">
          Hidden codes are counted and dropped; toggling takes effect on the next matching event.
        </p>
        <Show when={error()}>
          <p
            id="debugfilter-error"
            role="alert"
            class="mt-3 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {error()}
          </p>
        </Show>
        <Show
          when={snapshot().debug_filter.length > 0}
          fallback={
            <p class="mt-2 text-sm text-mist">
              No debug codes counted yet. Codes appear here once captured; enable Debug in Settings
              to capture them.
            </p>
          }
        >
          <ul aria-labelledby="debugfilter-heading" class="scroll-list">
            <For each={snapshot().debug_filter.map((e) => e.code)}>
              {(code) => {
                const entry = () =>
                  snapshot().debug_filter.find((e) => e.code === code) ?? {
                    code,
                    name: "",
                    count: 0,
                    hidden: false,
                  };
                return (
                  <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                    <span aria-hidden="true" class="w-4 shrink-0 text-center">
                      {entry().hidden ? "x" : "v"}
                    </span>
                    <span class="w-10 shrink-0 text-right">{entry().code}</span>
                    <span class="min-w-0 flex-1 break-words">{entry().name}</span>
                    <span class="w-20 shrink-0 text-right">{formatInt(entry().count)}</span>
                    <label class="flex shrink-0 items-center gap-2 text-xs text-mist">
                      <input
                        type="checkbox"
                        checked={!entry().hidden}
                        aria-label={`Visible ${entry().code} ${entry().name} events`}
                        aria-describedby={
                          debugFilterRowFailed(failedCode(), entry().code)
                            ? "debugfilter-error"
                            : undefined
                        }
                        aria-invalid={
                          debugFilterRowFailed(failedCode(), entry().code) ? "true" : undefined
                        }
                        aria-disabled={toggle.pending() ? "true" : undefined}
                        aria-busy={toggle.pending() ? "true" : undefined}
                        onChange={onToggle(entry)}
                        class="focus-visible:outline-2 focus-visible:outline-gold-bright"
                      />
                      Visible
                    </label>
                  </li>
                );
              }}
            </For>
          </ul>
        </Show>
      </section>
    </div>
  );
}

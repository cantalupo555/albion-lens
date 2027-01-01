import { createMemo, createSignal, For, Show } from "solid-js";
import { formatAmount } from "../format";
import { formatDay, formatGain, gainOf, type Mode, type Point } from "../progress";
import EmptyState from "./EmptyState";

const WIDTH = 1000;
const HEIGHT = 150;
const BASE = HEIGHT - 4;

function describe(point: Point, mode: Mode): string {
  if (mode === "total") {
    return point.total === null ? "no data" : formatAmount(point.total);
  }
  if (point.gain === null) {
    return point.total === null ? "no data" : "first reading";
  }
  const away = point.away > 0 ? ` (${formatAmount(point.away)} while not tracked)` : "";
  return `${formatGain(point.gain)}${away}`;
}

/** One number over time, on its own scale: bars per day, or a line. */
export default function ProgressChart(props: { label: string; points: Point[]; mode: Mode }) {
  const [at, setAt] = createSignal<number | undefined>(undefined);

  const values = createMemo(() =>
    props.points.map((p) => (props.mode === "gain" ? p.gain : p.total)),
  );
  const known = () => values().filter((v) => v !== null);
  const scale = createMemo(() => {
    const high = Math.max(...known(), 1);
    const low = Math.min(...known(), ...(props.mode === "gain" ? [0] : []));
    return (v: number) => BASE - ((v - low) / (high - low || 1)) * (BASE - 12);
  });
  const zero = () => (props.mode === "gain" ? scale()(0) : BASE);
  const step = () => WIDTH / props.points.length;
  const line = () =>
    values()
      .flatMap((v, i) => (v === null ? [] : `${(i + 0.5) * step()} ${scale()(v)}`))
      .join(" L");
  // A line needs two days, and a bar needs an earlier value to compare with.
  const enough = () => known().length > (props.mode === "gain" ? 0 : 1);
  const summary = () => `${formatGain(gainOf(props.points))} in ${props.points.length} days`;
  const pointed = () => {
    const point = props.points[at() ?? -1];
    return point && `${formatDay(point.date)}: ${describe(point, props.mode)}`;
  };

  return (
    <section aria-label={props.label} class="mt-4 rounded-xl border border-white/10 bg-panel p-4">
      <div class="flex items-baseline justify-between gap-4">
        <h3 class="text-sm font-medium">{props.label}</h3>
        <Show when={enough()}>
          <p class="text-sm tabular-nums text-mist">{pointed() ?? summary()}</p>
        </Show>
      </div>
      <Show
        when={enough()}
        fallback={
          <EmptyState
            title="Not enough days yet."
            hint="This chart starts with the second day that has data."
          />
        }
      >
        <svg
          viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
          preserveAspectRatio="none"
          class="mt-3 h-32 w-full"
          role="img"
          aria-label={`${props.label}: ${summary()}`}
          onPointerMove={(e) => {
            const box = e.currentTarget.getBoundingClientRect();
            const i = Math.floor(((e.clientX - box.left) / box.width) * props.points.length);
            setAt(Math.max(0, Math.min(props.points.length - 1, i)));
          }}
          onPointerLeave={() => setAt(undefined)}
        >
          <Show when={pointed()}>
            <rect
              x={(at() ?? 0) * step()}
              y="0"
              width={step()}
              height={HEIGHT}
              class="fill-white/10"
            />
          </Show>
          <Show
            when={props.mode === "gain"}
            fallback={
              <path
                d={`M${line()}`}
                fill="none"
                class="stroke-gold"
                stroke-width="2"
                vector-effect="non-scaling-stroke"
              />
            }
          >
            <For each={values()} keyed={false}>
              {(value, i) => {
                // A loss goes down from the line of zero.
                const y = () => scale()(value() ?? 0);
                const top = () => (value() === null ? zero() - 3 : Math.min(zero(), y()));
                const bottom = () => Math.max(zero(), y());
                const color = () => {
                  const v = value();
                  return v === null ? "fill-mist/50" : v < 0 ? "fill-red-400" : "fill-gold";
                };
                return (
                  <rect
                    x={(i + 0.15) * step()}
                    y={top()}
                    width={step() * 0.7}
                    height={bottom() - top()}
                    class={color()}
                  />
                );
              }}
            </For>
          </Show>
          <line x1="0" x2={WIDTH} y1={zero() + 2} y2={zero() + 2} class="stroke-white/15" />
        </svg>
        <div class="mt-1 flex justify-between text-xs text-mist">
          <span>{formatDay(props.points[0]?.date ?? "")}</span>
          <span>{formatDay(props.points.at(-1)?.date ?? "")}</span>
        </div>
        <details class="mt-2 text-xs text-mist">
          <summary class="w-fit cursor-pointer focus-visible:outline-2 focus-visible:outline-gold-bright">
            Values by day
          </summary>
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <section tabindex="0" aria-label={`${props.label} by day`} class="scroll-list">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Day</th>
                  <th scope="col" class="num">
                    Gain
                  </th>
                  <th scope="col" class="num">
                    Total
                  </th>
                </tr>
              </thead>
              <tbody>
                <For
                  each={props.points.filter((p) => p.total !== null || p.gain !== null).reverse()}
                  keyed={false}
                >
                  {(p) => (
                    <tr>
                      <td>{formatDay(p().date)}</td>
                      <td class="num">{describe(p(), "gain")}</td>
                      <td class="num">{describe(p(), "total")}</td>
                    </tr>
                  )}
                </For>
              </tbody>
            </table>
          </section>
        </details>
      </Show>
    </section>
  );
}

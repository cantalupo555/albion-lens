import { For } from "solid-js";
import { formatInt } from "../format";

const COMPACT = new Intl.NumberFormat("en-US", { notation: "compact", maximumFractionDigits: 1 });

/** Name of the weekday of a local date such as 2027-01-02. */
const weekday = (date: string) =>
  new Date(`${date}T00:00:00Z`).toLocaleDateString("en-US", { weekday: "short", timeZone: "UTC" });

/** One bar for each of the last days, where the last one is today. */
export default function WeekChart(props: {
  days: { date: string; value: number }[];
  color: string;
}) {
  const highest = () => Math.max(...props.days.map((d) => d.value), 1);
  const last = (i: number) => i === props.days.length - 1;
  return (
    <ol class="mt-3 flex h-52 gap-3 text-xs">
      <For each={props.days} keyed={false}>
        {(day, i) => (
          <li
            title={`${day().date}: ${formatInt(day().value)}`}
            class="group flex flex-1 flex-col items-center justify-end gap-1.5"
          >
            <span
              class={`tabular-nums ${last(i) ? "font-semibold" : "text-mist group-hover:text-fg"}`}
            >
              {COMPACT.format(day().value)}
            </span>
            <span
              class={`w-full max-w-13 rounded-t-lg ${props.color} ${last(i) ? "" : "opacity-50 group-hover:opacity-100"}`}
              style={{ height: `${(day().value / highest()) * 78}%`, "min-height": "2px" }}
            />
            <span>{last(i) ? "Today" : weekday(day().date)}</span>
          </li>
        )}
      </For>
    </ol>
  );
}

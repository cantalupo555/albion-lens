import { Show } from "solid-js";
import { DOLLARS_HINT } from "../dollars";
import { formatInt } from "../format";
import { formatDay } from "../progress";

/** One number of the session. With a rate it is one of the main ones, and larger. */
export default function StatCard(props: {
  label: string;
  session: number;
  today: number;
  total: number;
  /** Local day the total began, empty when unknown. */
  since: string;
  rate?: string;
  /** What the number of the session is worth, when it is silver. */
  dollars?: string;
}) {
  // The total is what Albion Lens saw, not what the character has.
  const since = () => {
    if (!props.since) {
      return "Total";
    }
    const year = props.since.slice(0, 4);
    const thisYear = year === String(new Date().getFullYear());
    return `Since ${formatDay(props.since)}${thisYear ? "" : `, ${year}`}`;
  };
  return (
    <div
      class={`rounded-xl border bg-panel p-4 ${props.rate ? "border-gold/30" : "border-white/10"}`}
    >
      <div class="text-xs uppercase tracking-wider text-mist">{props.label}</div>
      <div class="mt-1 flex flex-wrap items-baseline gap-x-3">
        <span class={`font-semibold ${props.rate ? "text-3xl" : "text-xl"}`}>
          {formatInt(props.session)}
        </span>
        <Show when={props.rate}>
          <span class="text-sm text-gold-bright">{`${props.rate} per hour`}</span>
        </Show>
      </div>
      <Show when={props.dollars}>
        <div title={DOLLARS_HINT} class="text-sm text-gold-bright">
          {props.dollars}
        </div>
      </Show>
      <div class={`mt-2 text-xs text-mist ${props.rate ? "flex gap-4" : ""}`}>
        <div>{`Today: ${formatInt(props.today)}`}</div>
        <div>{`${since()}: ${formatInt(props.total)}`}</div>
      </div>
    </div>
  );
}

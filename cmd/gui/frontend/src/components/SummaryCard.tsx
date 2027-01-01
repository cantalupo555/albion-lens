import { Show } from "solid-js";
import { DOLLARS_HINT } from "../dollars";

/** One number of a period, with a note below, and in dollars when it is silver. */
export default function SummaryCard(props: {
  label: string;
  value: string;
  note: string;
  dollars?: string;
}) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">{props.label}</p>
      <p class="mt-1 text-xl font-semibold tabular-nums">{props.value}</p>
      <Show when={props.dollars}>
        <p title={DOLLARS_HINT} class="text-sm tabular-nums text-gold-bright">
          {props.dollars}
        </p>
      </Show>
      <p class="mt-1 text-xs text-mist">{props.note}</p>
    </div>
  );
}

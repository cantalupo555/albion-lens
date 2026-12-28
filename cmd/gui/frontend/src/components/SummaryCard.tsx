/** One number of a period, with a note below. */
export default function SummaryCard(props: { label: string; value: string; note: string }) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">{props.label}</p>
      <p class="mt-1 text-xl font-semibold tabular-nums">{props.value}</p>
      <p class="mt-1 text-xs text-mist">{props.note}</p>
    </div>
  );
}

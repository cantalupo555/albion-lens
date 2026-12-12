import { Show } from "solid-js";

export default function StatCard(props: { label: string; value: string; sub?: string }) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <div class="text-xs uppercase tracking-wider text-mist">{props.label}</div>
      <div class="mt-1 text-2xl font-semibold">{props.value}</div>
      <Show when={props.sub}>
        <div class="mt-1 text-xs text-mist">{props.sub}</div>
      </Show>
    </div>
  );
}

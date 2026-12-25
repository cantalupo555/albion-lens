import { formatInt } from "../format";

export default function StatCard(props: {
  label: string;
  session: number;
  today: number;
  total: number;
}) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <div class="text-xs uppercase tracking-wider text-mist">{props.label}</div>
      <div class="mt-1 text-2xl font-semibold">{formatInt(props.session)}</div>
      <div class="mt-1 text-xs text-mist">{`Today ${formatInt(props.today)}`}</div>
      <div class="text-xs text-mist">{`Total ${formatInt(props.total)}`}</div>
    </div>
  );
}

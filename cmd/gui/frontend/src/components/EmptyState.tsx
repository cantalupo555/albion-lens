/** Takes the place of a list without entries, and tells how to get some. */
export default function EmptyState(props: { title: string; hint: string }) {
  return (
    <div class="mt-2 rounded-xl border border-dashed border-white/15 px-4 py-6 text-center">
      <p class="text-sm">{props.title}</p>
      <p class="mt-1 text-xs text-mist">{props.hint}</p>
    </div>
  );
}

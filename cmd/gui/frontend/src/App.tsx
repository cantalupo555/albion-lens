import { ErrorBoundary, onCleanup } from "solid-js";
import { getSnapshot, onEvents, onLog, onSnapshot } from "./api";
import { startSnapshotSync } from "./store";
import Dashboard from "./views/Dashboard";

export default function App() {
  // Subscribe first so no early emit is missed, then load the snapshot
  // (its logs field carries diagnostics buffered before mount). The
  // snapshot gate inside startSnapshotSync holds live snapshots until
  // the initial pull settles. Subscribing at creation (rather than
  // onMount) also covers emits between App creation and mount.
  const cleanup = startSnapshotSync({ onSnapshot, onEvents, onLog, getSnapshot });

  onCleanup(() => {
    cleanup();
  });

  return (
    <ErrorBoundary
      fallback={(err: unknown) => (
        <div class="flex min-h-screen items-center justify-center p-6">
          <p>Something went wrong: {String(err)}</p>
        </div>
      )}
    >
      <Dashboard />
    </ErrorBoundary>
  );
}

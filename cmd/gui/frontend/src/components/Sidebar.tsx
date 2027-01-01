import { createSignal, For, Show } from "solid-js";
import { loadSidebarCollapsed, saveSidebarCollapsed } from "../settingsStorage";
import { activeView, setActiveView, type ViewName } from "../store";
import { diagnosticsLabel } from "../views/Diagnostics";
import Icon, { type IconName } from "./Icon";

interface NavItem {
  view: ViewName;
  label: string;
  icon: IconName;
  shortcut: string;
}

// The shortcuts keep the numbers they had before the pages were grouped.
const GROUPS: { title?: string; items: NavItem[] }[] = [
  {
    items: [
      { view: "dashboard", label: "Overview", icon: "overview", shortcut: "1" },
      { view: "progress", label: "Progress", icon: "progress", shortcut: "8" },
    ],
  },
  {
    title: "Activity",
    items: [
      { view: "sessions", label: "Sessions", icon: "sessions", shortcut: "7" },
      { view: "gathering", label: "Gathering", icon: "gathering", shortcut: "9" },
      { view: "loot", label: "Loot", icon: "loot", shortcut: "0" },
      { view: "damage", label: "Damage meter", icon: "damage", shortcut: "d" },
      { view: "party", label: "Party", icon: "party", shortcut: "p" },
      { view: "market", label: "Market prices", icon: "market", shortcut: "m" },
      { view: "dungeons", label: "Dungeons", icon: "dungeons", shortcut: "5" },
      { view: "zone", label: "Map history", icon: "map", shortcut: "4" },
    ],
  },
];

const SETTINGS: NavItem = { view: "settings", label: "Settings", icon: "settings", shortcut: "3" };

export function viewLabel(view: ViewName): string | undefined {
  return [...GROUPS.flatMap((group) => group.items), SETTINGS].find((item) => item.view === view)
    ?.label;
}

const FOCUS = "focus-visible:outline-2 focus-visible:outline-gold-bright";

export default function Sidebar() {
  const [collapsed, setCollapsed] = createSignal(loadSidebarCollapsed());

  const toggle = () => {
    const next = !collapsed();
    setCollapsed(next);
    saveSidebarCollapsed(next);
  };

  // Diagnostics is opened from Settings, which stays marked meanwhile.
  const current = (item: NavItem) => {
    if (activeView() === item.view) {
      return "page";
    }
    return item === SETTINGS && diagnosticsLabel(activeView()) ? "true" : undefined;
  };

  const button = (item: NavItem) => (
    <button
      type="button"
      data-view={item.view}
      aria-current={current(item)}
      aria-keyshortcuts={item.shortcut}
      title={collapsed() ? `${item.label} (${item.shortcut})` : undefined}
      onClick={() => setActiveView(item.view)}
      class={`flex w-full items-center gap-3 rounded-lg px-2.5 py-2 text-sm ${FOCUS} ${
        current(item)
          ? "bg-panel-2 font-medium text-gold-bright"
          : "text-mist hover:bg-panel-2/60 hover:text-fg"
      }`}
    >
      <Icon name={item.icon} />
      <span class={collapsed() ? "sr-only" : "flex-1 text-left"}>{item.label}</span>
      <Show when={!collapsed()}>
        <kbd class="text-xs uppercase opacity-60">{item.shortcut}</kbd>
      </Show>
    </button>
  );

  return (
    <aside
      class={`sticky top-0 flex h-screen shrink-0 flex-col overflow-y-auto border-r border-white/10 bg-panel p-3 ${
        collapsed() ? "w-16" : "w-56"
      }`}
    >
      <div class="flex h-9 items-center justify-between">
        <h1 class={collapsed() ? "sr-only" : "pl-2.5 text-lg font-semibold text-gold-bright"}>
          Albion Lens
        </h1>
        <button
          type="button"
          onClick={toggle}
          aria-label={collapsed() ? "Expand sidebar" : "Collapse sidebar"}
          title={collapsed() ? "Expand sidebar" : "Collapse sidebar"}
          class={`rounded-lg px-2.5 py-2 text-mist hover:text-fg ${FOCUS}`}
        >
          <Icon name="sidebar" />
        </button>
      </div>
      <nav aria-label="Views" class="mt-4 flex flex-1 flex-col gap-4">
        <For each={GROUPS}>
          {(group) => (
            <div>
              <Show when={group.title}>
                <p
                  class={
                    collapsed()
                      ? "sr-only"
                      : "px-2.5 pb-1 text-xs font-semibold uppercase tracking-wider text-mist/80"
                  }
                >
                  {group.title}
                </p>
              </Show>
              <div class="space-y-1">
                <For each={group.items}>{button}</For>
              </div>
            </div>
          )}
        </For>
        <div class="mt-auto border-t border-white/10 pt-3">{button(SETTINGS)}</div>
      </nav>
    </aside>
  );
}

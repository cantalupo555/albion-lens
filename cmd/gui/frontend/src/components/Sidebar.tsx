import { createSignal, For, Show } from "solid-js";
import logo from "../../../build/appicon.svg";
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

// The shortcuts keep the numbers they had before the pages were put in this order.
const PAGES: NavItem[] = [
  { view: "dashboard", label: "Overview", icon: "overview", shortcut: "1" },
  { view: "progress", label: "Progress", icon: "progress", shortcut: "8" },
  { view: "sessions", label: "Sessions", icon: "sessions", shortcut: "7" },
  { view: "gathering", label: "Gathering", icon: "gathering", shortcut: "9" },
  { view: "loot", label: "Loot", icon: "loot", shortcut: "0" },
  { view: "damage", label: "Damage meter", icon: "damage", shortcut: "d" },
  { view: "party", label: "Party", icon: "party", shortcut: "p" },
  { view: "market", label: "Market prices", icon: "market", shortcut: "m" },
  { view: "dungeons", label: "Dungeons", icon: "dungeons", shortcut: "5" },
  { view: "zone", label: "Map history", icon: "map", shortcut: "4" },
];

const SETTINGS: NavItem = { view: "settings", label: "Settings", icon: "settings", shortcut: "3" };

export function viewLabel(view: ViewName): string | undefined {
  return [...PAGES, SETTINGS].find((item) => item.view === view)?.label;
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
      class={`flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-sm ${FOCUS} ${
        current(item)
          ? "bg-gold font-semibold text-side"
          : "font-medium text-mist hover:bg-panel hover:text-fg"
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
      class={`sticky top-0 flex h-screen shrink-0 flex-col overflow-y-auto bg-side p-3 ${
        collapsed() ? "w-18" : "w-60"
      }`}
    >
      <div class={`flex items-center gap-3 ${collapsed() ? "flex-col" : "h-12 pl-1"}`}>
        <img src={logo} alt="" class="size-10 shrink-0" />
        <h1 class={collapsed() ? "sr-only" : "flex-1 text-lg font-bold"}>Albion Lens</h1>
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
      <nav aria-label="Views" class="mt-4 flex flex-1 flex-col gap-1">
        <For each={PAGES}>{button}</For>
        <div class="mt-auto pt-3">{button(SETTINGS)}</div>
      </nav>
    </aside>
  );
}

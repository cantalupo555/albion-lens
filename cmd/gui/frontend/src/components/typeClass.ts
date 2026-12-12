// Shared event-type → CSS class mapping for event badges (Dashboard
// recent events and the EventLog view).
export function typeClass(type: string): string {
  switch (type) {
    case "fame":
      return "text-fame";
    case "silver":
      return "text-silver";
    case "loot":
      return "text-loot";
    case "kill":
      return "text-kill";
    case "death":
      return "text-death";
    case "respec":
      return "text-respec";
    case "zone":
      return "text-zone";
    case "warning":
      return "text-warning";
    case "debug":
      return "text-debug";
    default:
      return "text-mist";
  }
}

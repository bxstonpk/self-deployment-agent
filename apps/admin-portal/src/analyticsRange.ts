// The Analytics page's time ranges.

export type RangeKey = "today" | "24h" | "7d" | "30d" | "90d" | "custom";

// The window a preset means, ending now. "Today" starts at local midnight.
export function rangeWindow(key: RangeKey, now: Date, custom: { from: string; to: string }): { from: string; to: string } | null {
  const hours = { "24h": 24, "7d": 24 * 7, "30d": 24 * 30, "90d": 24 * 90 } as Record<string, number>;
  if (key === "custom") {
    if (!custom.from || !custom.to) return null;
    const from = new Date(`${custom.from}T00:00:00`);
    const to = new Date(`${custom.to}T00:00:00`);
    to.setDate(to.getDate() + 1); // the "to" day is included
    return from < to ? { from: from.toISOString(), to: to.toISOString() } : null;
  }
  if (key === "today") {
    const midnight = new Date(now);
    midnight.setHours(0, 0, 0, 0);
    return { from: midnight.toISOString(), to: now.toISOString() };
  }
  return { from: new Date(now.getTime() - hours[key] * 3_600_000).toISOString(), to: now.toISOString() };
}

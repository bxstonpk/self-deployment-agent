// The Analytics page's time ranges.

export type RangeKey = "1h" | "today" | "24h" | "7d" | "30d" | "90d" | "custom";

// How often the history charts re-read on their own: the shorter the
// window, the more one minute changes it. A custom range is in the past
// (or ends today at midnight) and isn't re-read.
export const HISTORY_REFRESH_MS: Record<RangeKey, number> = {
  "1h": 15_000,
  today: 30_000,
  "24h": 30_000,
  "7d": 120_000,
  "30d": 600_000,
  "90d": 600_000,
  custom: 0,
};

// The window a preset means, ending now. "Today" starts at local midnight.
export function rangeWindow(key: RangeKey, now: Date, custom: { from: string; to: string }): { from: string; to: string } | null {
  const hours = { "1h": 1, "24h": 24, "7d": 24 * 7, "30d": 24 * 30, "90d": 24 * 90 } as Record<string, number>;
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

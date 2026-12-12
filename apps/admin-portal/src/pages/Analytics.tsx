import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useIdentity } from "../context/IdentityContext";
import {
  getAdminOverview,
  getAnalyticsErrors,
  getAnalyticsFlow,
  getAnalyticsHeatmap,
  getAnalyticsResources,
  getAnalyticsTraffic,
  type AdminOverview,
  type AnalyticsErrorRoute,
  type AnalyticsErrors,
  type AnalyticsFilters,
  type AnalyticsFlow,
  type AnalyticsHeatmap,
  type AnalyticsResourcePoint,
  type AnalyticsResources,
  type AnalyticsTraffic,
  type HeatmapMetric,
  type NewConcern,
} from "../api/client";
import { ApiError } from "../api/types";
import { EChart, type EChartOption } from "../components/EChart";
import { RaiseConcernForm } from "../components/RaiseConcernForm";
import { formatBytes } from "../format";
import { HISTORY_REFRESH_MS, rangeWindow, type RangeKey } from "../analyticsRange";

// The administrators' history view: traffic counted the way people use the
// applications (actions and visits, not every file a page loads), CPU and
// memory beside it, errors and where they happen, who uses what, and when
// the platform is busy. Everything below the filter row answers the same
// window, so the numbers always agree. What each count means is the
// Platform API's (domain/analytics_query.go); the page only draws it.
//
// The charts are live: they re-read on their own while the window ends
// now, more often the shorter it is, so nobody has to press Refresh.
// Nothing refreshes while the tab is hidden or the page is paused. An
// administrator's Suspend/Resume is on each application's page.

// Chart colours (the dataviz reference palette): one hue per series,
// assigned in fixed order; 4xx/5xx wear the status colours because they
// mean "something went wrong", and always beside a label.
const SERIES = ["#257de0", "#f47230", "#00b894"];
const STATUS_WARNING = "#fbb315";
const STATUS_CRITICAL = "#dc3c3d";
const SEQUENTIAL = ["#cce3fd", "#84b9f3", "#338ced", "#1b64be", "#0e3d7e"];
const INK = "#191919";
const INK_2 = "#666666";
const GRID = "#e7e7e7";
const AXIS = "#c2c2c2";

const RANGES: { key: RangeKey; label: string }[] = [
  { key: "1h", label: "1 hour" },
  { key: "today", label: "Today" },
  { key: "24h", label: "24 hours" },
  { key: "7d", label: "7 days" },
  { key: "30d", label: "30 days" },
  { key: "90d", label: "90 days" },
  { key: "custom", label: "Custom" },
];

type CountKey = "actions" | "visits" | "hits";
const COUNTS: { key: CountKey; label: string; hint: string }[] = [
  { key: "actions", label: "Actions", hint: "Page views and API calls; the same request repeated within 5 minutes counts once" },
  { key: "visits", label: "Visits", hint: "A visitor's stretch of use, ending after 30 minutes idle" },
  { key: "hits", label: "Hits", hint: "Every request the server handled, files and probes included" },
];

type CompareKey = "cpu-traffic" | "memory-traffic" | "memory-cpu";
const COMPARES: { key: CompareKey; label: string }[] = [
  { key: "cpu-traffic", label: "CPU against traffic" },
  { key: "memory-traffic", label: "Memory against traffic" },
  { key: "memory-cpu", label: "Memory against CPU" },
];

const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

function fmtNum(n: number): string {
  return n.toLocaleString();
}

function fmtMs(n: number): string {
  return n >= 1000 ? `${(n / 1000).toFixed(1)} s` : `${Math.round(n)} ms`;
}

// Axis and tooltip time labels: hours within a day or two, dates beyond.
function timeLabel(iso: string, stepSeconds: number): string {
  const d = new Date(iso);
  if (stepSeconds >= 86_400) return d.toLocaleDateString(undefined, { day: "numeric", month: "short" });
  return d.toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

// "15-minute", "1-hour", "1-day": what one bucket is.
function stepLabel(stepSeconds: number): string {
  if (stepSeconds >= 86_400) return `${stepSeconds / 86_400}-day`;
  if (stepSeconds >= 3_600) return `${stepSeconds / 3_600}-hour`;
  return `${Math.round(stepSeconds / 60)}-minute`;
}

function shortVisitor(id: string): string {
  return `Visitor ${id.slice(0, 8)}`;
}

const baseAxis = {
  axisLine: { lineStyle: { color: AXIS } },
  axisTick: { show: false },
  axisLabel: { color: INK_2 },
  splitLine: { lineStyle: { color: GRID } },
};

const baseTooltip = {
  backgroundColor: "#ffffff",
  borderColor: "rgba(11,11,11,0.10)",
  textStyle: { color: INK },
};

function lineSeries(name: string, data: (number | null)[], color: string) {
  return {
    name, type: "line", data, showSymbol: false, connectNulls: false,
    lineStyle: { width: 2, color }, itemStyle: { color }, emphasis: { focus: "series" },
  };
}

// A time series' buckets, with every bucket the window has, so a gap
// (nothing happened, or nothing was running) shows as a gap.
function buckets(from: string, to: string, stepSeconds: number): string[] {
  const out: string[] = [];
  const step = stepSeconds * 1000;
  if (step <= 0) return out;
  const start = Math.floor(Date.parse(from) / step) * step;
  for (let t = start; t < Date.parse(to) && out.length < 1200; t += step) out.push(new Date(t).toISOString());
  return out;
}

// Points keyed by their bucket's start, for lining series up with buckets().
function byBucket<T extends { at: string }>(points: T[]): Map<number, T> {
  return new Map(points.map((p) => [Date.parse(p.at), p]));
}

// A concern filled in from an error route; the administrator edits it.
function concernFromRoute(r: AnalyticsErrorRoute, f: AnalyticsFilters | null): Partial<NewConcern> {
  const failures = r.server_errors > 0 ? `${fmtNum(r.server_errors)} server errors` : `${fmtNum(r.client_errors)} refused requests`;
  const when = f?.from && f.to ? ` between ${new Date(f.from).toLocaleString()} and ${new Date(f.to).toLocaleString()}` : "";
  return {
    severity: "advisory",
    title: `${failures} on ${r.method} /${r.service}${r.route}`,
    environment: r.environment === "dev" || r.environment === "production" ? r.environment : "",
    service: r.service,
    method: r.method,
    route: r.route,
    evidence:
      `${fmtNum(r.server_errors)} 5xx and ${fmtNum(r.client_errors)} 4xx of ${fmtNum(r.hits)} requests${when}; ` +
      `last ${r.last_status} at ${new Date(r.last_error_at).toLocaleString()}.`,
  };
}

export function Analytics() {
  const { identity } = useIdentity();
  const [range, setRange] = useState<RangeKey>("24h");
  const [custom, setCustom] = useState({ from: "", to: "" });
  const [application, setApplication] = useState("");
  const [environment, setEnvironment] = useState<"" | "dev" | "production">("");
  const [count, setCount] = useState<CountKey>("actions");
  const [compare, setCompare] = useState<CompareKey>("cpu-traffic");
  const [heatMetric, setHeatMetric] = useState<HeatmapMetric>("actions");
  const [overview, setOverview] = useState<AdminOverview | null>(null);
  const [paused, setPaused] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [traffic, setTraffic] = useState<AnalyticsTraffic | null>(null);
  const [resources, setResources] = useState<AnalyticsResources | null>(null);
  const [flow, setFlow] = useState<AnalyticsFlow | null>(null);
  const [errors, setErrors] = useState<AnalyticsErrors | null>(null);
  const [heatmap, setHeatmap] = useState<AnalyticsHeatmap | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [forbidden, setForbidden] = useState(false);
  const [showTables, setShowTables] = useState(false);
  const [reloadKey, setReloadKey] = useState(0);
  // An administrator raising a concern from an error route (DEC-034): the
  // row being raised, and the rows already raised this visit.
  const [raisingFor, setRaisingFor] = useState<string | null>(null);
  const [raisedFor, setRaisedFor] = useState<Record<string, string>>({});
  // A refresh the page made by itself redraws in place, without dimming.
  const quietRef = useRef(false);

  const tz = useMemo(() => Intl.DateTimeFormat().resolvedOptions().timeZone, []);
  const filters = useMemo<AnalyticsFilters | null>(() => {
    const w = rangeWindow(range, new Date(), custom);
    if (!w) return null;
    return { ...w, application, environment, tz };
    // reloadKey: Refresh moves "now" forward.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [range, custom, application, environment, tz, reloadKey]);

  // The application list for the filter, and the server's cores and
  // memory for the CPU and memory chart.
  useEffect(() => {
    if (!identity) return;
    getAdminOverview(identity)
      .then(setOverview)
      .catch((err) => {
        if (err instanceof ApiError && err.status === 403) setForbidden(true);
      });
  }, [identity]);

  // The history, re-read while its window ends now.
  useEffect(() => {
    const every = HISTORY_REFRESH_MS[range];
    if (paused || !every) return;
    const t = setInterval(() => {
      if (document.hidden) return;
      quietRef.current = true;
      setReloadKey((k) => k + 1);
    }, every);
    return () => clearInterval(t);
  }, [range, paused]);

  const apps = useMemo(
    () => [...(overview?.applications ?? [])].sort((a, b) => a.name.localeCompare(b.name)),
    [overview],
  );

  const load = useCallback(() => {
    if (!identity || !filters) return;
    let cancelled = false;
    if (!quietRef.current) setLoading(true);
    quietRef.current = false;
    Promise.all([
      getAnalyticsTraffic(identity, filters),
      getAnalyticsResources(identity, filters),
      getAnalyticsFlow(identity, filters),
      getAnalyticsErrors(identity, filters),
    ])
      .then(([t, r, f, e]) => {
        if (cancelled) return;
        setTraffic(t);
        setResources(r);
        setFlow(f);
        setErrors(e);
        setError(null);
        setUpdatedAt(new Date());
      })
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 403) setForbidden(true);
        else setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => !cancelled && setLoading(false));
    return () => {
      cancelled = true;
    };
  }, [identity, filters]);

  useEffect(() => load(), [load]);

  useEffect(() => {
    if (!identity || !filters) return;
    let cancelled = false;
    getAnalyticsHeatmap(identity, filters, heatMetric)
      .then((h) => !cancelled && setHeatmap(h))
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [identity, filters, heatMetric]);

  const step = traffic?.window.step_seconds ?? 0;
  const axisTimes = useMemo(
    () => (traffic ? buckets(traffic.window.from, traffic.window.to, traffic.window.step_seconds) : []),
    [traffic],
  );
  const axisLabels = useMemo(() => axisTimes.map((t) => timeLabel(t, step)), [axisTimes, step]);

  const trafficOption = useMemo<EChartOption | null>(() => {
    if (!traffic) return null;
    const pts = byBucket(traffic.points);
    const counted = COUNTS.find((c) => c.key === count)!;
    return {
      animation: false,
      grid: { left: 56, right: 24, top: 32, bottom: 64 },
      tooltip: { ...baseTooltip, trigger: "axis", axisPointer: { type: "line", lineStyle: { color: AXIS } } },
      xAxis: { ...baseAxis, type: "category", data: axisLabels, boundaryGap: false },
      yAxis: { ...baseAxis, type: "value", minInterval: 1, name: counted.label, nameTextStyle: { color: INK_2 } },
      dataZoom: [{ type: "inside" }, { type: "slider", height: 18, bottom: 12, borderColor: GRID }],
      series: [lineSeries(counted.label, axisTimes.map((t) => pts.get(Date.parse(t))?.[count] ?? 0), SERIES[0])],
    };
  }, [traffic, count, axisTimes, axisLabels]);

  const errorOption = useMemo<EChartOption | null>(() => {
    if (!traffic) return null;
    const pts = byBucket(traffic.points);
    // Lines, not bars: a week has 672 buckets, and bars that thin vanish
    // (seen on the first render: 81 server errors, an empty chart).
    const errLine = (name: string, key: "client_errors" | "server_errors", color: string) =>
      lineSeries(name, axisTimes.map((t) => pts.get(Date.parse(t))?.[key] ?? 0), color);
    return {
      animation: false,
      grid: { left: 56, right: 24, top: 36, bottom: 40 },
      legend: { top: 0, left: 0, textStyle: { color: INK_2 } },
      tooltip: { ...baseTooltip, trigger: "axis", axisPointer: { type: "line", lineStyle: { color: AXIS } } },
      xAxis: { ...baseAxis, type: "category", data: axisLabels, boundaryGap: false },
      yAxis: { ...baseAxis, type: "value", minInterval: 1 },
      dataZoom: [{ type: "inside" }],
      series: [
        errLine("5xx: the application failed", "server_errors", STATUS_CRITICAL),
        errLine("4xx: the request was refused", "client_errors", STATUS_WARNING),
      ],
    };
  }, [traffic, axisTimes, axisLabels]);

  // CPU and memory on one chart, both as a share of the server (0-100%),
  // so they compare on one scale: the host's CPU is already a share of all
  // its cores; an application's (100% = one core) is divided by the cores,
  // and memory is divided by the server's memory. The tooltip keeps the
  // amounts.
  const resourceSeries = useMemo(
    () => (resources ? (application ? resources.application ?? [] : resources.host) : []),
    [resources, application],
  );
  const whose = application ? apps.find((a) => a.id === application)?.name ?? "the application" : "the platform host";
  const cores = overview?.host.cpu_count || 1;
  const hostMemory = useMemo(() => {
    const fromHistory = Math.max(0, ...(resources?.host ?? []).map((p) => p.memory_bytes_total));
    return overview?.host.memory_total_bytes || fromHistory;
  }, [overview, resources]);
  const resourceOption = useMemo<EChartOption | null>(() => {
    if (!resources || !traffic) return null;
    const pts = byBucket(resourceSeries);
    const cpuShare = (v: number) => (application ? v / cores : v);
    const memShare = (p: AnalyticsResourcePoint) => {
      const total = application ? hostMemory : p.memory_bytes_total || hostMemory;
      return total > 0 ? (100 * p.memory_bytes_avg) / total : null;
    };
    const round = (v: number | null) => (v == null ? null : Math.round(v * 10) / 10);
    const at = (t: string) => pts.get(Date.parse(t));
    const amount = (seriesName: string, i: number) => {
      const p = at(axisTimes[i]);
      if (!p) return "";
      if (seriesName.startsWith("Memory")) return ` (${formatBytes(p.memory_bytes_avg)})`;
      const v = seriesName.includes("peak") ? p.cpu_percent_max : p.cpu_percent_avg;
      return application ? ` (${v.toFixed(0)}% of one core)` : "";
    };
    return {
      animation: false,
      grid: { left: 56, right: 24, top: 36, bottom: 40 },
      legend: { top: 0, left: 0, textStyle: { color: INK_2 } },
      tooltip: {
        ...baseTooltip, trigger: "axis", axisPointer: { type: "line", lineStyle: { color: AXIS } },
        formatter: (items: { seriesName: string; dataIndex: number; value: number | null; marker: string; axisValue: string }[]) =>
          [items[0]?.axisValue ?? "", ...items.map((it) =>
            `${it.marker}${it.seriesName}: <b>${it.value == null ? "—" : `${it.value}%`}</b>${amount(it.seriesName, it.dataIndex)}`)].join("<br/>"),
      },
      xAxis: { ...baseAxis, type: "category", data: axisLabels, boundaryGap: false },
      yAxis: { ...baseAxis, type: "value", min: 0, max: 100, axisLabel: { color: INK_2, formatter: "{value}%" } },
      dataZoom: [{ type: "inside" }, { type: "slider", height: 18, bottom: 8, borderColor: GRID }],
      series: [
        lineSeries("CPU", axisTimes.map((t) => { const p = at(t); return p ? round(cpuShare(p.cpu_percent_avg)) : null; }), SERIES[0]),
        { ...lineSeries("CPU peak", axisTimes.map((t) => { const p = at(t); return p ? round(cpuShare(p.cpu_percent_max)) : null; }), SERIES[0]),
          lineStyle: { width: 1, color: SERIES[0], type: "dashed" } },
        lineSeries("Memory", axisTimes.map((t) => { const p = at(t); return p ? round(memShare(p)) : null; }), SERIES[1]),
      ],
    };
  }, [resources, traffic, resourceSeries, axisTimes, axisLabels, application, cores, hostMemory]);

  // Each bucket is one dot: traffic and resources share their buckets.
  const compareOption = useMemo<EChartOption | null>(() => {
    if (!traffic || !resources) return null;
    const t = byBucket(traffic.points);
    const r = byBucket(resourceSeries);
    const dots: [number, number, string][] = [];
    for (const at of axisTimes) {
      const tp = t.get(Date.parse(at));
      const rp = r.get(Date.parse(at));
      if (!rp) continue;
      const hits = tp?.hits ?? 0;
      const label = timeLabel(at, step);
      if (compare === "cpu-traffic") dots.push([hits, rp.cpu_percent_avg, label]);
      else if (compare === "memory-traffic") dots.push([hits, rp.memory_bytes_avg, label]);
      else dots.push([rp.cpu_percent_avg, rp.memory_bytes_avg, label]);
    }
    const xIsCpu = compare === "memory-cpu";
    const yIsMem = compare !== "cpu-traffic";
    const fmtY = (v: number) => (yIsMem ? formatBytes(v) : `${v.toFixed(1)}%`);
    const fmtX = (v: number) => (xIsCpu ? `${v.toFixed(1)}%` : `${fmtNum(v)} hits`);
    return {
      animation: false,
      grid: { left: 72, right: 24, top: 24, bottom: 48 },
      tooltip: {
        ...baseTooltip, trigger: "item",
        formatter: (p: { value: [number, number, string] }) => `${p.value[2]}<br/><b>${fmtX(p.value[0])}</b> · <b>${fmtY(p.value[1])}</b>`,
      },
      xAxis: {
        ...baseAxis, type: "value", name: xIsCpu ? "CPU (average)" : "Hits per bucket", nameLocation: "middle", nameGap: 28,
        nameTextStyle: { color: INK_2 }, axisLabel: { color: INK_2, formatter: (v: number) => (xIsCpu ? `${v}%` : fmtNum(v)) },
      },
      yAxis: {
        ...baseAxis, type: "value", axisLabel: { color: INK_2, formatter: (v: number) => (yIsMem ? formatBytes(v) : `${v}%`) },
      },
      series: [{
        type: "scatter", data: dots, symbolSize: 8,
        itemStyle: { color: SERIES[0], opacity: 0.7, borderColor: "#ffffff", borderWidth: 1 },
      }],
    };
  }, [traffic, resources, resourceSeries, axisTimes, compare, step]);

  const heatOption = useMemo<EChartOption | null>(() => {
    if (!heatmap) return null;
    const data = heatmap.cells.map((c) => [c.hour, c.weekday, c.count]);
    const max = Math.max(1, ...heatmap.cells.map((c) => c.count));
    return {
      animation: false,
      grid: { left: 48, right: 24, top: 8, bottom: 64 },
      tooltip: {
        ...baseTooltip, trigger: "item",
        formatter: (p: { value: [number, number, number] }) =>
          `${WEEKDAYS[p.value[1]]} ${String(p.value[0]).padStart(2, "0")}:00<br/><b>${fmtNum(p.value[2])}</b> ${heatmap.metric}`,
      },
      xAxis: { ...baseAxis, type: "category", data: Array.from({ length: 24 }, (_, h) => String(h).padStart(2, "0")), splitArea: { show: false } },
      yAxis: { ...baseAxis, type: "category", data: WEEKDAYS, inverse: true },
      visualMap: {
        min: 0, max, calculable: false, orient: "horizontal", left: "center", bottom: 0, itemHeight: 120,
        inRange: { color: SEQUENTIAL }, textStyle: { color: INK_2 },
      },
      series: [{ type: "heatmap", data, itemStyle: { borderColor: "#ffffff", borderWidth: 2 } }],
    };
  }, [heatmap]);

  // Visitors -> applications: the 20 busiest pairs, so the picture stays
  // readable (40 crowded the labels into each other on the first render);
  // the Applications table has the rest. One hue: identity here is
  // the node's label, not its colour.
  const flowOption = useMemo<EChartOption | null>(() => {
    if (!flow || flow.links.length === 0) return null;
    const links = flow.links.slice(0, 20).filter((l) => l.actions > 0);
    if (links.length === 0) return null;
    const appName = (l: { name: string; environment: string }) => `${l.name}${l.environment === "production" ? "" : ` (${l.environment})`}`;
    const nodes = new Map<string, { name: string; itemStyle: { color: string } }>();
    for (const l of links) {
      nodes.set(shortVisitor(l.visitor_id), { name: shortVisitor(l.visitor_id), itemStyle: { color: AXIS } });
      nodes.set(appName(l), { name: appName(l), itemStyle: { color: SERIES[0] } });
    }
    return {
      animation: false,
      tooltip: { ...baseTooltip, trigger: "item" },
      series: [{
        type: "sankey", left: 8, right: 160, top: 8, bottom: 8, nodeGap: 6, nodeWidth: 10,
        data: [...nodes.values()],
        links: links.map((l) => ({ source: shortVisitor(l.visitor_id), target: appName(l), value: l.actions })),
        label: { color: INK, fontSize: 11 },
        lineStyle: { color: "source", opacity: 0.25, curveness: 0.5 },
        emphasis: { focus: "adjacency" },
      }],
    };
  }, [flow]);

  if (forbidden) {
    return (
      <div className="page">
        <div className="page-header">
          <h1>Analytics</h1>
        </div>
        <div className="error-banner" role="alert">Only platform administrators can see analytics.</div>
      </div>
    );
  }

  const tot = traffic?.totals;
  const trafficByBucket = byBucket(traffic?.points ?? []);
  const resourcesByBucket = byBucket(resourceSeries);

  return (
    <div className="page analytics">
      <div className="page-header">
        <div>
          <h1>Analytics</h1>
          <p className="hint">How the applications are used over time, what that costs the server, and where it goes wrong. Updates on its own.</p>
        </div>
        <div className="dash-controls">
          {updatedAt && (
            <span className="dash-updated">
              {!HISTORY_REFRESH_MS[range] ? "Fixed range" : paused ? "Paused" : "Live"} · updated {updatedAt.toLocaleTimeString()}
            </span>
          )}
          <button type="button" onClick={() => setPaused((p) => !p)}>
            {paused ? "Resume" : "Pause"}
          </button>
          <button type="button" onClick={() => setReloadKey((k) => k + 1)} disabled={loading}>
            {loading ? "Loading…" : "Refresh"}
          </button>
        </div>
      </div>

      <section className="analytics-filters" aria-label="Filters">
        <div className="analytics-ranges" role="group" aria-label="Time range">
          {RANGES.map((r) => (
            <button key={r.key} type="button" aria-pressed={range === r.key}
              className={range === r.key ? "analytics-range selected" : "analytics-range"} onClick={() => setRange(r.key)}>
              {r.label}
            </button>
          ))}
        </div>
        {range === "custom" && (
          <div className="analytics-custom">
            <label>
              From <input type="date" value={custom.from} onChange={(e) => setCustom((c) => ({ ...c, from: e.target.value }))} />
            </label>
            <label>
              To <input type="date" value={custom.to} onChange={(e) => setCustom((c) => ({ ...c, to: e.target.value }))} />
            </label>
          </div>
        )}
        <label>
          Application{" "}
          <select value={application} onChange={(e) => setApplication(e.target.value)}>
            <option value="">All applications</option>
            {apps.map((a) => (
              <option key={a.id} value={a.id}>{a.name}</option>
            ))}
          </select>
        </label>
        <label>
          Environment{" "}
          <select value={environment} onChange={(e) => setEnvironment(e.target.value as "" | "dev" | "production")}>
            <option value="">Both</option>
            <option value="production">Production</option>
            <option value="dev">Dev</option>
          </select>
        </label>
      </section>

      {error && <div className="error-banner" role="alert">{error}</div>}
      {range === "custom" && !filters && <p className="hint">Pick a start and end day.</p>}
      {!traffic && !error && filters && <p className="hint">Loading…</p>}

      {traffic && tot && (
        <div className={loading ? "analytics-body refetching" : "analytics-body"}>
          <section className="analytics-kpis" aria-label="Totals for the window">
            {[
              { label: "Actions", value: fmtNum(tot.actions), sub: `${fmtNum(tot.page_views)} page views` },
              { label: "Visits", value: fmtNum(tot.visits), sub: `${fmtNum(tot.visitors)} visitors` },
              { label: "Hits", value: fmtNum(tot.hits), sub: tot.unidentified_requests ? `${fmtNum(tot.unidentified_requests)} without a visitor` : "every request" },
              { label: "Server errors (5xx)", value: fmtNum(tot.server_errors), sub: `${fmtNum(tot.client_errors)} refused (4xx)`, bad: tot.server_errors > 0 },
              { label: "Response time", value: fmtMs(tot.latency_ms_p95), sub: `p95 · average ${fmtMs(tot.latency_ms_avg)}` },
            ].map((k) => (
              <div key={k.label} className="dash-tile">
                <div className="dash-tile-head">
                  <span>{k.label}</span>
                  <strong className={k.bad ? "analytics-bad" : undefined}>{k.value}</strong>
                </div>
                <p className="dash-sub">{k.sub}</p>
              </div>
            ))}
          </section>

          <section className="card">
            <div className="analytics-card-head">
              <h2>Traffic</h2>
              <div className="analytics-toggle" role="group" aria-label="Count">
                {COUNTS.map((c) => (
                  <button key={c.key} type="button" title={c.hint} aria-pressed={count === c.key}
                    className={count === c.key ? "selected" : undefined} onClick={() => setCount(c.key)}>
                    {c.label}
                  </button>
                ))}
              </div>
            </div>
            <p className="hint">{COUNTS.find((c) => c.key === count)!.hint}. Drag the bar below the chart to zoom.</p>
            {trafficOption && <EChart option={trafficOption} label={`${count} over time`} />}
          </section>

          <section className="card">
            <h2>Errors</h2>
            {errorOption && <EChart option={errorOption} height={220} label="Errors over time" />}
            <h3>Where</h3>
            {errors && errors.routes.length === 0 ? (
              <p className="hint">No request failed in this window.</p>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Application</th>
                      <th>Route</th>
                      <th className="numeric">5xx</th>
                      <th className="numeric">4xx</th>
                      <th className="numeric">Requests</th>
                      <th>Last error</th>
                      <th>Concern</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(errors?.routes ?? []).slice(0, 20).map((r) => {
                      const key = `${r.application_id}-${r.environment}-${r.service}-${r.method}-${r.route}`;
                      return (
                      <Fragment key={key}>
                      <tr>
                        <td>
                          <Link to={`/applications/${r.application_id}`}>{r.name}</Link>
                          {r.environment === "dev" ? " (dev)" : ""}
                        </td>
                        <td><code>{r.method} /{r.service}{r.route === "/" ? "/" : r.route}</code></td>
                        <td className="numeric">{fmtNum(r.server_errors)}</td>
                        <td className="numeric">{fmtNum(r.client_errors)}</td>
                        <td className="numeric">{fmtNum(r.hits)}</td>
                        <td>{r.last_status} · {new Date(r.last_error_at).toLocaleString()}</td>
                        <td>
                          {raisedFor[key] ? (
                            <Link to={`/applications/${raisedFor[key]}`}>Concern raised</Link>
                          ) : (
                            <button
                              type="button"
                              aria-label={`Raise a concern about ${r.method} /${r.service}${r.route} on ${r.name}`}
                              onClick={() => setRaisingFor(raisingFor === key ? null : key)}
                            >
                              Raise…
                            </button>
                          )}
                        </td>
                      </tr>
                      {raisingFor === key && identity && (
                        <tr>
                          <td colSpan={7}>
                            <RaiseConcernForm
                              identity={identity}
                              applicationId={r.application_id}
                              applicationName={r.name}
                              initial={concernFromRoute(r, filters)}
                              onRaised={(c) => {
                                setRaisingFor(null);
                                setRaisedFor((m) => ({ ...m, [key]: c.application_id }));
                              }}
                              onCancel={() => setRaisingFor(null)}
                            />
                          </td>
                        </tr>
                      )}
                      </Fragment>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </section>

          <section className="card">
            <h2>CPU and memory</h2>
            <p className="hint">
              {`Of ${whose}, both as a share of the server: CPU of all ${cores} cores, memory of ${hostMemory > 0 ? formatBytes(hostMemory) : "its memory"}. ${resources?.tier === "hour" ? "Hourly" : "Per-minute"} readings; hover for the amounts.`}
            </p>
            {resourceSeries.length === 0 ? (
              <p className="hint">No readings in this window: nothing was running.</p>
            ) : (
              resourceOption && <EChart option={resourceOption} height={280} label="CPU and memory over time" />
            )}
          </section>

          <section className="card">
            <div className="analytics-card-head">
              <h2>Compare</h2>
              <select aria-label="Compare" value={compare} onChange={(e) => setCompare(e.target.value as CompareKey)}>
                {COMPARES.map((c) => (
                  <option key={c.key} value={c.key}>{c.label}</option>
                ))}
              </select>
            </div>
            <p className="hint">
              {`One dot per ${stepLabel(step)} bucket, for ${whose}. Dots climbing to the right mean the cost follows the use; a column of dots at zero traffic is cost with nobody using it.`}
            </p>
            {compareOption && <EChart option={compareOption} height={300} label="Resources against traffic" />}
          </section>

          <div className="analytics-pair">
            <section className="card">
              <div className="analytics-card-head">
                <h2>When it's busy</h2>
                <select aria-label="Heatmap count" value={heatMetric} onChange={(e) => setHeatMetric(e.target.value as HeatmapMetric)}>
                  <option value="actions">Actions</option>
                  <option value="visits">Visits</option>
                  <option value="hits">Hits</option>
                </select>
              </div>
              <p className="hint">{`By weekday and hour, ${heatmap?.window.time_zone ?? tz} time.`}</p>
              {heatOption && <EChart option={heatOption} height={280} label="Use by weekday and hour" />}
            </section>
            <section className="card">
              <h2>Who uses what</h2>
              <p className="hint">Each visitor is a browser, known by the platform's cookie, not a person. The busiest 20 pairs, by actions.</p>
              {flowOption ? (
                <EChart option={flowOption} height={360} label="Visitors to applications" />
              ) : (
                <p className="hint">No visitor used an application in this window.</p>
              )}
            </section>
          </div>

          <section className="card">
            <h2>Applications</h2>
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Application</th>
                    <th className="numeric">Actions</th>
                    <th className="numeric">Visits</th>
                    <th className="numeric">Visitors</th>
                    <th className="numeric">Hits</th>
                    <th className="numeric">5xx</th>
                    <th>Last used</th>
                  </tr>
                </thead>
                <tbody>
                  {(flow?.applications ?? []).map((a) => (
                    <tr key={`${a.application_id}-${a.environment}`}>
                      <td>
                        <Link to={`/applications/${a.application_id}`}>{a.name}</Link>
                        {a.environment === "dev" ? " (dev)" : ""}
                      </td>
                      <td className="numeric">{fmtNum(a.actions)}</td>
                      <td className="numeric">{fmtNum(a.visits)}</td>
                      <td className="numeric">{fmtNum(a.visitors)}</td>
                      <td className="numeric">{fmtNum(a.hits)}</td>
                      <td className="numeric">{fmtNum(a.server_errors)}</td>
                      <td>{new Date(a.last_used_at).toLocaleString()}</td>
                    </tr>
                  ))}
                  {(flow?.applications ?? []).length === 0 && (
                    <tr>
                      <td colSpan={7} className="hint">No application was used in this window.</td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </section>

          <section className="card">
            <div className="analytics-card-head">
              <h2>The numbers behind the charts</h2>
              <button type="button" onClick={() => setShowTables((s) => !s)} aria-expanded={showTables}>
                {showTables ? "Hide" : "Show"}
              </button>
            </div>
            {showTables && (
              <div className="table-wrap">
                <table className="data-table" aria-label="Traffic and resources per bucket">
                  <thead>
                    <tr>
                      <th>From</th>
                      <th className="numeric">Actions</th>
                      <th className="numeric">Visits</th>
                      <th className="numeric">Hits</th>
                      <th className="numeric">5xx</th>
                      <th className="numeric">4xx</th>
                      <th className="numeric">CPU avg</th>
                      <th className="numeric">Memory avg</th>
                    </tr>
                  </thead>
                  <tbody>
                    {axisTimes.map((at) => {
                      const tp = trafficByBucket.get(Date.parse(at));
                      const rp = resourcesByBucket.get(Date.parse(at));
                      if (!tp && !rp) return null;
                      return (
                        <tr key={at}>
                          <td>{timeLabel(at, step)}</td>
                          <td className="numeric">{fmtNum(tp?.actions ?? 0)}</td>
                          <td className="numeric">{fmtNum(tp?.visits ?? 0)}</td>
                          <td className="numeric">{fmtNum(tp?.hits ?? 0)}</td>
                          <td className="numeric">{fmtNum(tp?.server_errors ?? 0)}</td>
                          <td className="numeric">{fmtNum(tp?.client_errors ?? 0)}</td>
                          <td className="numeric">{rp ? `${rp.cpu_percent_avg.toFixed(1)}%` : "—"}</td>
                          <td className="numeric">{rp ? formatBytes(rp.memory_bytes_avg) : "—"}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </div>
      )}
    </div>
  );
}

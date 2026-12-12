import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders, signInAs } from "../test/utils";
import { rangeWindow } from "../analyticsRange";

// The canvas charts can't draw in jsdom: each one renders as a list of its
// series, so the tests can check what would be drawn.
vi.mock("../components/EChart", () => ({
  EChart: ({ option, label }: { option: { series?: { name?: string; data?: unknown[] }[] }; label: string }) => (
    <div data-testid={`chart:${label}`}>
      {(option.series ?? []).map((s, i) => (
        <span key={i} data-series={s.name ?? String(i)}>{JSON.stringify(s.data ?? [])}</span>
      ))}
    </div>
  ),
}));

import { Analytics } from "./Analytics";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const WINDOW = { from: "2026-12-12T00:00:00Z", to: "2026-12-12T03:00:00Z", step_seconds: 3600, time_zone: "Asia/Bangkok" };

const TRAFFIC = {
  window: WINDOW,
  counting: { action_repeat_window_seconds: 300, visit_gap_seconds: 1800 },
  totals: { hits: 1500, actions: 120, page_views: 40, visits: 25, visitors: 9, client_errors: 4, server_errors: 7,
    unidentified_requests: 3, latency_ms_avg: 85, latency_ms_p95: 1400 },
  points: [
    { at: "2026-12-12T00:00:00Z", hits: 1000, actions: 100, page_views: 30, visits: 20, visitors: 8, client_errors: 4,
      server_errors: 7, latency_ms_avg: 80, latency_ms_p95: 1300, response_bytes: 0, unidentified_requests: 3 },
    { at: "2026-12-12T02:00:00Z", hits: 500, actions: 20, page_views: 10, visits: 5, visitors: 2, client_errors: 0,
      server_errors: 0, latency_ms_avg: 90, latency_ms_p95: 200, response_bytes: 0, unidentified_requests: 0 },
  ],
};

const RESOURCES = {
  window: WINDOW, tier: "hour",
  host: [{ at: "2026-12-12T00:00:00Z", cpu_percent_avg: 42, cpu_percent_max: 90, memory_bytes_avg: 1000, memory_bytes_max: 2000, memory_bytes_total: 8000 }],
};

const FLOW = {
  window: WINDOW,
  applications: [{ application_id: "a1", name: "packing", environment: "production", hits: 1500, actions: 120, visits: 25,
    visitors: 9, server_errors: 7, last_used_at: "2026-12-12T02:30:00Z" }],
  links: [{ visitor_id: "abcdef123456", application_id: "a1", name: "packing", environment: "production", actions: 50, visits: 4,
    first_at: "2026-12-12T00:00:00Z", last_at: "2026-12-12T02:00:00Z" }],
};

const ERRORS = {
  window: WINDOW,
  routes: [{ application_id: "a1", name: "packing", environment: "production", service: "api", method: "POST", route: "/orders/:id",
    hits: 30, client_errors: 0, server_errors: 7, last_error_at: "2026-12-12T00:40:00Z", last_status: 500 }],
};

const HEATMAP = { window: WINDOW, metric: "actions", cells: [{ weekday: 6, hour: 9, count: 100 }] };

const OVERVIEW = {
  generated_at: "2026-12-12T03:00:00Z", host: { available: false }, host_history: [], disk_used_percent: null,
  traffic: [], traffic_window_seconds: 300,
  applications: [
    { id: "a2", name: "zeta", status: "running", department: "", owner_email: "", environments: "production", instances: 0,
      cpu_percent: 0, memory_bytes: 0, requests: 0, errors: 0, latency_ms_avg: 0, url: "", hold: null },
    { id: "a1", name: "packing", status: "running", department: "", owner_email: "", environments: "production", instances: 0,
      cpu_percent: 0, memory_bytes: 0, requests: 0, errors: 0, latency_ms_avg: 0, url: "", hold: null },
  ],
};

function routeFetch(overrides: Record<string, Response> = {}) {
  return vi.fn((url: RequestInfo | URL) => {
    const u = String(url);
    for (const [k, v] of Object.entries(overrides)) if (u.includes(k)) return Promise.resolve(v.clone());
    if (u.includes("/admin/overview")) return Promise.resolve(jsonResponse(OVERVIEW));
    if (u.includes("/analytics/traffic")) return Promise.resolve(jsonResponse(TRAFFIC));
    if (u.includes("/analytics/resources")) return Promise.resolve(jsonResponse(RESOURCES));
    if (u.includes("/analytics/flow")) return Promise.resolve(jsonResponse(FLOW));
    if (u.includes("/analytics/errors")) return Promise.resolve(jsonResponse(ERRORS));
    if (u.includes("/analytics/heatmap")) return Promise.resolve(jsonResponse(HEATMAP));
    return Promise.resolve(jsonResponse({}, 404));
  });
}

function callsTo(fetchMock: ReturnType<typeof routeFetch>, endpoint: string): URL[] {
  return fetchMock.mock.calls.map((c) => new URL(String(c[0]))).filter((u) => u.pathname.endsWith(endpoint));
}

describe("Analytics", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("shows the window's totals, the failing routes and each application's use", async () => {
    vi.stubGlobal("fetch", routeFetch());
    renderWithProviders(<Analytics />, { route: "/analytics" });

    const totals = await screen.findByRole("region", { name: "Totals for the window" });
    expect(within(totals).getByText("120")).toBeInTheDocument(); // actions
    expect(within(totals).getByText("40 page views")).toBeInTheDocument();
    expect(within(totals).getByText("9 visitors")).toBeInTheDocument();
    expect(within(totals).getByText("1,500")).toBeInTheDocument(); // hits
    expect(within(totals).getByText("3 without a visitor")).toBeInTheDocument();
    expect(within(totals).getByText("1.4 s")).toBeInTheDocument(); // p95
    expect(screen.getByText("POST /api/orders/:id")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "packing" }).length).toBeGreaterThanOrEqual(2);
  });

  it("raises a concern from a failing route, filled in from it", async () => {
    const posted: { url: string; body: Record<string, string> }[] = [];
    const base = routeFetch();
    vi.stubGlobal(
      "fetch",
      vi.fn((url: RequestInfo | URL, options?: RequestInit) => {
        if (options?.method === "POST") {
          const body = JSON.parse(String(options.body));
          posted.push({ url: String(url), body });
          return Promise.resolve(jsonResponse({ id: "c1", application_id: "a1", ...body }, 201));
        }
        return base(url);
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<Analytics />, { route: "/analytics" });

    await user.click(await screen.findByRole("button", { name: "Raise a concern about POST /api/orders/:id on packing" }));
    const form = screen.getByRole("form", { name: "Raise a concern on packing" });
    expect(within(form).getByLabelText("Title")).toHaveValue("7 server errors on POST /api/orders/:id");
    expect(within(form).getByLabelText("Route")).toHaveValue("/orders/:id");
    expect((within(form).getByLabelText("Evidence") as HTMLTextAreaElement).value).toMatch(/^7 5xx and 0 4xx of 30 requests between .*; last 500 at /);
    await user.click(within(form).getByLabelText(/^Blocking/));
    await user.click(within(form).getByRole("button", { name: "Raise concern" }));

    expect(await screen.findByRole("link", { name: "Concern raised" })).toHaveAttribute("href", "/applications/a1");
    expect(posted).toHaveLength(1);
    expect(posted[0].url).toMatch(/\/admin\/applications\/a1\/concerns$/);
    expect(posted[0].body).toMatchObject({
      severity: "blocking",
      environment: "production",
      service: "api",
      method: "POST",
      route: "/orders/:id",
    });
  });

  it("asks every endpoint for the same window and filters, and fills the gaps in a series", async () => {
    const fetchMock = routeFetch();
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Analytics />, { route: "/analytics" });
    await screen.findByRole("region", { name: "Totals for the window" });

    const [t] = callsTo(fetchMock, "/traffic");
    for (const ep of ["/resources", "/flow", "/errors", "/heatmap"]) {
      const [u] = callsTo(fetchMock, ep);
      expect(u.searchParams.get("from")).toBe(t.searchParams.get("from"));
      expect(u.searchParams.get("to")).toBe(t.searchParams.get("to"));
    }
    // The default is the last 24 hours.
    const span = Date.parse(t.searchParams.get("to")!) - Date.parse(t.searchParams.get("from")!);
    expect(Math.round(span / 3_600_000)).toBe(24);

    // Three hourly buckets in the window; the 01:00 one had no traffic and
    // is drawn as a zero, not skipped.
    const series = within(screen.getByTestId("chart:actions over time")).getByText(/\[/);
    expect(JSON.parse(series.textContent!)).toEqual([100, 0, 20]);
  });

  it("narrows everything to one application, and draws its resources rather than the host's", async () => {
    const fetchMock = routeFetch();
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Analytics />, { route: "/analytics" });
    await screen.findByRole("region", { name: "Totals for the window" });

    const select = screen.getByRole("combobox", { name: /Application/ });
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["All applications", "packing", "zeta"]);
    await userEvent.selectOptions(select, "a1");

    await vi.waitFor(() => expect(callsTo(fetchMock, "/traffic").some((u) => u.searchParams.get("application") === "a1")).toBe(true));
    for (const ep of ["/resources", "/flow", "/errors"]) {
      expect(callsTo(fetchMock, ep).some((u) => u.searchParams.get("application") === "a1")).toBe(true);
    }
    expect(await screen.findByText(/Of packing, both as a share of the server/)).toBeInTheDocument();
  });

  it("draws CPU and memory on one 0-100% scale: an application's CPU over the cores, memory over the server's", async () => {
    const overview = { ...OVERVIEW, host: { available: true, cpu_count: 4, cpu_percent: 0, memory_used_bytes: 0,
      memory_total_bytes: 8000, load_1: 0, load_5: 0, load_15: 0, uptime_seconds: 0, sampled_at: "2026-12-12T03:00:00Z" } };
    const resources = { ...RESOURCES, application: [{ at: "2026-12-12T00:00:00Z", cpu_percent_avg: 200, cpu_percent_max: 400,
      memory_bytes_avg: 2000, memory_bytes_max: 3000, memory_bytes_total: 512 }] };
    vi.stubGlobal("fetch", routeFetch({ "/admin/overview": jsonResponse(overview), "/analytics/resources": jsonResponse(resources) }));
    renderWithProviders(<Analytics />, { route: "/analytics" });
    await screen.findByRole("region", { name: "Totals for the window" });

    // The host: CPU is already a share of the server; memory 1000 of 8000.
    const host = screen.getByTestId("chart:CPU and memory over time");
    expect(JSON.parse(within(host).getByText((_, el) => el?.getAttribute("data-series") === "CPU")!.textContent!)).toEqual([42, null, null]);
    expect(JSON.parse(within(host).getByText((_, el) => el?.getAttribute("data-series") === "Memory")!.textContent!)).toEqual([12.5, null, null]);

    // An application: 200% (two cores) of 4 cores is 50%; its memory is
    // over the server's 8000, not its own 512 limit.
    await userEvent.selectOptions(screen.getByRole("combobox", { name: /Application/ }), "a1");
    await screen.findByText(/Of packing/);
    const app = screen.getByTestId("chart:CPU and memory over time");
    await vi.waitFor(() =>
      expect(JSON.parse(within(app).getByText((_, el) => el?.getAttribute("data-series") === "CPU")!.textContent!)).toEqual([50, null, null]));
    expect(JSON.parse(within(app).getByText((_, el) => el?.getAttribute("data-series") === "CPU peak")!.textContent!)).toEqual([100, null, null]);
    expect(JSON.parse(within(app).getByText((_, el) => el?.getAttribute("data-series") === "Memory")!.textContent!)).toEqual([25, null, null]);
  });

  it("switches the traffic chart between actions, visits and hits", async () => {
    vi.stubGlobal("fetch", routeFetch());
    renderWithProviders(<Analytics />, { route: "/analytics" });
    await screen.findByRole("region", { name: "Totals for the window" });

    await userEvent.click(screen.getByRole("button", { name: "Hits" }));
    const series = within(screen.getByTestId("chart:hits over time")).getByText(/\[/);
    expect(JSON.parse(series.textContent!)).toEqual([1000, 0, 500]);
  });

  it("re-reads the charts on its own while the window ends now, and stops when paused", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const fetchMock = routeFetch();
      vi.stubGlobal("fetch", fetchMock);
      renderWithProviders(<Analytics />, { route: "/analytics" });
      await screen.findByRole("region", { name: "Totals for the window" });
      const traffic = () => callsTo(fetchMock, "/traffic").length;

      // The last 24 hours (the default) are re-read every 30 seconds.
      const before = traffic();
      await vi.advanceTimersByTimeAsync(30_000);
      await vi.waitFor(() => expect(traffic()).toBe(before + 1));
      expect(screen.getByText(/^Live · updated/)).toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", { name: "Pause" }));
      const paused = traffic();
      await vi.advanceTimersByTimeAsync(90_000);
      expect(traffic()).toBe(paused);
      expect(screen.getByText(/^Paused · updated/)).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("re-reads one hour every 15 seconds, and never a custom range", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const fetchMock = routeFetch();
      vi.stubGlobal("fetch", fetchMock);
      renderWithProviders(<Analytics />, { route: "/analytics" });
      await screen.findByRole("region", { name: "Totals for the window" });
      const traffic = () => callsTo(fetchMock, "/traffic").length;

      await userEvent.click(screen.getByRole("button", { name: "1 hour" }));
      await vi.waitFor(() => expect(callsTo(fetchMock, "/traffic").some((u) => {
        const span = Date.parse(u.searchParams.get("to")!) - Date.parse(u.searchParams.get("from")!);
        return span === 3_600_000;
      })).toBe(true));
      const hour = traffic();
      await vi.advanceTimersByTimeAsync(15_000);
      await vi.waitFor(() => expect(traffic()).toBe(hour + 1));

      await userEvent.click(screen.getByRole("button", { name: "Custom" }));
      const custom = traffic();
      await vi.advanceTimersByTimeAsync(120_000);
      expect(traffic()).toBe(custom);
    } finally {
      vi.useRealTimers();
    }
  });

  it("has no live dashboard parts: no host tiles, no applications-now table", async () => {
    vi.stubGlobal("fetch", routeFetch());
    renderWithProviders(<Analytics />, { route: "/analytics" });
    await screen.findByRole("region", { name: "Totals for the window" });
    expect(screen.queryByRole("region", { name: "Right now" })).toBeNull();
    expect(screen.queryByRole("table", { name: "Applications now" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Suspend/ })).toBeNull();
  });

  it("tells someone who isn't an administrator so", async () => {
    vi.stubGlobal("fetch", routeFetch({ "/analytics/": jsonResponse({ error: { code: "forbidden", message: "no" } }, 403) }));
    renderWithProviders(<Analytics />, { route: "/analytics" });
    expect(await screen.findByText("Only platform administrators can see analytics.")).toBeInTheDocument();
  });
});

describe("rangeWindow", () => {
  const now = new Date("2026-12-12T10:30:00");

  it("reaches back one hour for the shortest range", () => {
    const w = rangeWindow("1h", now, { from: "", to: "" })!;
    expect(Date.parse(w.to) - Date.parse(w.from)).toBe(3_600_000);
  });

  it("starts today at local midnight", () => {
    const w = rangeWindow("today", now, { from: "", to: "" })!;
    expect(new Date(w.from).getHours()).toBe(0);
    expect(new Date(w.from).getDate()).toBe(12);
    expect(w.to).toBe(now.toISOString());
  });

  it("includes the custom range's last day, and refuses one that ends before it starts", () => {
    const w = rangeWindow("custom", now, { from: "2026-12-01", to: "2026-12-03" })!;
    expect(new Date(w.to).getDate()).toBe(4);
    expect(rangeWindow("custom", now, { from: "2026-12-03", to: "2026-12-01" })).toBeNull();
    expect(rangeWindow("custom", now, { from: "", to: "2026-12-01" })).toBeNull();
  });
});

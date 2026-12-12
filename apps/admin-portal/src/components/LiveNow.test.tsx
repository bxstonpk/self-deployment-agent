import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { formatBytes } from "../format";
import { renderWithProviders, signInAs } from "../test/utils";

// The live part of the Analytics page (the old Dashboard), tested where it
// lives. The history endpoints answer empty; the charts can't draw in jsdom.
vi.mock("./EChart", () => ({ EChart: () => null }));

import { Analytics } from "../pages/Analytics";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const EMPTY_WINDOW = { from: "2026-10-23T08:00:00Z", to: "2026-10-23T09:00:00Z", step_seconds: 60, time_zone: "UTC" };
const EMPTY_HISTORY = {
  window: EMPTY_WINDOW,
  totals: { hits: 0, actions: 0, page_views: 0, visits: 0, visitors: 0, client_errors: 0, server_errors: 0,
    unidentified_requests: 0, latency_ms_avg: 0, latency_ms_p95: 0 },
  points: [], host: [], tier: "minute", applications: [], links: [], routes: [], cells: [], metric: "actions",
};

// Every call: the overview from `overview`, or `extra` for the URLs it knows.
function liveFetch(overview: () => unknown, extra?: (url: string, init?: RequestInit) => Response | undefined) {
  return vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    const u = String(url);
    const special = extra?.(u, init);
    if (special) return Promise.resolve(special);
    if (u.includes("/admin/overview")) return Promise.resolve(jsonResponse(overview()));
    if (u.includes("/admin/analytics/")) return Promise.resolve(jsonResponse(EMPTY_HISTORY));
    return Promise.resolve(jsonResponse({}, 404));
  });
}

function renderPage() {
  return renderWithProviders(<Analytics />, { route: "/analytics" });
}

const GB = 1024 ** 3;

const OVERVIEW = {
  generated_at: "2026-10-23T09:00:00Z",
  host: {
    available: true, cpu_count: 4, cpu_percent: 37.5, memory_used_bytes: 1.5 * GB, memory_total_bytes: 3 * GB,
    load_1: 2.31, load_5: 2.1, load_15: 1.9, uptime_seconds: 90_000, sampled_at: "2026-10-23T09:00:00Z",
  },
  host_history: [
    { at: "2026-10-23T08:59:50Z", cpu_percent: 20, memory_used_bytes: 1.4 * GB, memory_total_bytes: 3 * GB },
    { at: "2026-10-23T08:59:55Z", cpu_percent: 37.5, memory_used_bytes: 1.5 * GB, memory_total_bytes: 3 * GB },
  ],
  disk_used_percent: 14.2,
  traffic: [
    { minute: "2026-10-23T08:58:00Z", requests: 12, errors: 0 },
    { minute: "2026-10-23T08:59:00Z", requests: 40, errors: 3 },
  ],
  traffic_window_seconds: 300,
  applications: [
    { id: "a1", name: "leave-tracker", status: "running", department: "HR", owner_email: "somchai@sti-th.com",
      environments: "dev", instances: 2, cpu_percent: 3.2, memory_bytes: 210 * 1024 ** 2, requests: 120, errors: 0,
      latency_ms_avg: 18.4, url: "http://192.168.10.25/leave-tracker/", hold: null },
    { id: "a2", name: "overtime", status: "running", department: "Finance", owner_email: "malee@sti-th.com",
      environments: "dev, production", instances: 2, cpu_percent: 41, memory_bytes: 600 * 1024 ** 2, requests: 900,
      errors: 90, latency_ms_avg: 250, url: "http://192.168.10.25/overtime/", hold: null as null | object },
    { id: "a3", name: "draft-app", status: "draft", department: "IT", owner_email: "it@sti-th.com",
      environments: "", instances: 0, cpu_percent: 0, memory_bytes: 0, requests: 0, errors: 0, latency_ms_avg: 0, url: "", hold: null },
  ],
};

function appNamesInOrder(): string[] {
  const table = screen.getByRole("table", { name: "Applications now" });
  return within(table)
    .getAllByRole("link")
    .map((a) => a.textContent ?? "");
}

describe("Analytics, right now", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("shows the host's CPU, memory, disk and traffic, and every application", async () => {
    const fetchMock = liveFetch(() => OVERVIEW);
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    expect(await screen.findByRole("link", { name: "leave-tracker" })).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([u]) => /\/admin\/overview$/.test(String(u)))).toBe(true);
    const now = screen.getByRole("region", { name: "Right now" });
    expect(within(now).getByText("38%")).toBeInTheDocument(); // CPU 37.5 -> 38%
    expect(within(now).getByText("4 cores · load 2.31")).toBeInTheDocument();
    expect(within(now).getByText("1.5 GB of 3.0 GB used")).toBeInTheDocument();
    expect(within(now).getByText("14%")).toBeInTheDocument(); // disk
    expect(within(now).getByText(/in the latest minute · 3 errors/)).toBeInTheDocument();
    expect(within(now).getByText("running of 3 · 4 instances")).toBeInTheDocument();
    expect(screen.getByText("somchai@sti-th.com · HR · dev")).toBeInTheDocument();
  });

  it("sorts by CPU, busiest first, and re-sorts when a column is clicked", async () => {
    vi.stubGlobal("fetch", liveFetch(() => OVERVIEW));
    renderPage();
    await screen.findByRole("link", { name: "leave-tracker" });

    expect(appNamesInOrder()).toEqual(["overtime", "leave-tracker", "draft-app"]);

    await userEvent.click(screen.getByRole("button", { name: /^Application/ }));
    expect(appNamesInOrder()).toEqual(["draft-app", "leave-tracker", "overtime"]);
    const table = screen.getByRole("table", { name: "Applications now" });
    expect(within(table).getByRole("columnheader", { name: /Application/ })).toHaveAttribute("aria-sort", "ascending");
  });

  it("filters by name, owner or department", async () => {
    vi.stubGlobal("fetch", liveFetch(() => OVERVIEW));
    renderPage();
    await screen.findByRole("link", { name: "leave-tracker" });

    await userEvent.type(screen.getByRole("searchbox", { name: "Filter applications" }), "finance");
    expect(appNamesInOrder()).toEqual(["overtime"]);
  });

  it("shows no traffic now when the last busy minute was a while ago", async () => {
    const quiet = { ...OVERVIEW, traffic: [{ minute: "2026-10-23T08:40:00Z", requests: 99, errors: 0 }] };
    vi.stubGlobal("fetch", liveFetch(() => quiet));
    renderPage();
    await screen.findByRole("link", { name: "leave-tracker" });
    expect(within(screen.getByRole("region", { name: "Right now" })).queryByText("99")).not.toBeInTheDocument();
  });

  it("marks a running application with no instance as idle (scaled to zero)", async () => {
    const idle = { ...OVERVIEW, applications: [{ ...OVERVIEW.applications[0], instances: 0 }] };
    vi.stubGlobal("fetch", liveFetch(() => idle));
    renderPage();
    expect(await screen.findByText("0 · idle")).toBeInTheDocument();
  });

  it("tells a non-administrator the page isn't for them", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(jsonResponse({ error: { code: "forbidden", message: "only platform administrators" } }, 403))),
    );
    renderPage();

    expect(await screen.findByRole("alert")).toHaveTextContent("Only platform administrators can see analytics.");
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("re-reads what's happening now every few seconds, and stops when paused", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const fetchMock = liveFetch(() => OVERVIEW);
      vi.stubGlobal("fetch", fetchMock);
      renderPage();
      await screen.findByRole("link", { name: "leave-tracker" });
      const overviews = () => fetchMock.mock.calls.filter(([u]) => String(u).endsWith("/admin/overview")).length;

      const before = overviews();
      await vi.advanceTimersByTimeAsync(5_000);
      await vi.waitFor(() => expect(overviews()).toBe(before + 1));
      expect(screen.getByText(/^Live · updated/)).toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", { name: "Pause" }));
      const paused = overviews();
      await vi.advanceTimersByTimeAsync(20_000);
      expect(overviews()).toBe(paused);
      expect(screen.getByText(/^Paused · updated/)).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("re-reads the history on its own while the window ends now", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const fetchMock = liveFetch(() => OVERVIEW);
      vi.stubGlobal("fetch", fetchMock);
      renderPage();
      await screen.findByRole("link", { name: "leave-tracker" });
      const traffic = () => fetchMock.mock.calls.filter(([u]) => String(u).includes("/admin/analytics/traffic")).length;

      // The last 24 hours (the default) are re-read every 30 seconds...
      const before = traffic();
      await vi.advanceTimersByTimeAsync(30_000);
      await vi.waitFor(() => expect(traffic()).toBe(before + 1));

      // ...and a custom range, which is in the past, isn't.
      await userEvent.click(screen.getByRole("button", { name: "Custom" }));
      const custom = traffic();
      await vi.advanceTimersByTimeAsync(60_000);
      expect(traffic()).toBe(custom);
    } finally {
      vi.useRealTimers();
    }
  });

  it("suspends an application with a reason, and shows the hold", async () => {
    const held = {
      ...OVERVIEW,
      applications: OVERVIEW.applications.map((a) =>
        a.id === "a2"
          ? { ...a, status: "suspended", instances: 0, hold: { reason: "leaks data", held_by_email: "admin@sti-th.com", held_at: "2026-10-26T02:00:00Z" } }
          : a,
      ),
    };
    let suspended = false;
    const fetchMock = liveFetch(
      () => (suspended ? held : OVERVIEW),
      (url) => {
        if (!url.endsWith("/admin/applications/a2/suspend")) return undefined;
        suspended = true;
        return jsonResponse({ reason: "leaks data", held_by_email: "admin@sti-th.com", held_at: "2026-10-26T02:00:00Z" });
      },
    );
    vi.stubGlobal("fetch", fetchMock);
    renderPage();
    await screen.findByRole("link", { name: "overtime" });

    const row = screen.getByRole("link", { name: "overtime" }).closest("tr")!;
    await userEvent.click(within(row).getByRole("button", { name: "Suspend" }));
    const submit = within(row).getByRole("button", { name: "Suspend" });
    expect(submit).toBeDisabled(); // a reason is required
    await userEvent.type(within(row).getByRole("textbox", { name: "Why suspend overtime" }), "leaks data");
    await userEvent.click(submit);

    const call = fetchMock.mock.calls.find(([u]) => String(u).endsWith("/admin/applications/a2/suspend"))!;
    expect(call[1]?.method).toBe("POST");
    expect(JSON.parse(String(call[1]?.body))).toEqual({ reason: "leaks data" });
    expect(await screen.findByText("Held by an administrator: leaks data")).toBeInTheDocument();
    const heldRow = screen.getByRole("link", { name: "overtime" }).closest("tr")!;
    expect(within(heldRow).getByRole("button", { name: "Resume" })).toBeInTheDocument();
    // Nothing to suspend on a draft.
    const draftRow = screen.getByRole("link", { name: "draft-app" }).closest("tr")!;
    expect(within(draftRow).queryByRole("button")).not.toBeInTheDocument();
  });

  it("resumes a held application", async () => {
    const held = {
      ...OVERVIEW,
      applications: [{ ...OVERVIEW.applications[1], status: "suspended", instances: 0,
        hold: { reason: "leaks data", held_by_email: "admin@sti-th.com", held_at: "2026-10-26T02:00:00Z" } }],
    };
    const fetchMock = liveFetch(
      () => held,
      (url) => (url.endsWith("/admin/applications/a2/resume") ? jsonResponse({ id: "a2", name: "overtime", lifecycle_status: "running" }) : undefined),
    );
    vi.stubGlobal("fetch", fetchMock);
    renderPage();
    await screen.findByText("Held by an administrator: leaks data");

    await userEvent.click(screen.getByRole("button", { name: "Resume" }));
    expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith("/admin/applications/a2/resume"))).toBe(true);
  });

  it("says when the host's readings aren't available", async () => {
    const noHost = { ...OVERVIEW, host: { ...OVERVIEW.host, available: false }, host_history: [] };
    vi.stubGlobal("fetch", liveFetch(() => noHost));
    renderPage();

    await screen.findByRole("link", { name: "leave-tracker" });
    expect(screen.getAllByText("Host readings unavailable")).toHaveLength(2);
  });
});

describe("formatBytes", () => {
  it("uses MB below a gigabyte and GB above", () => {
    expect(formatBytes(0)).toBe("0 MB");
    expect(formatBytes(210 * 1024 ** 2)).toBe("210 MB");
    expect(formatBytes(1.5 * GB)).toBe("1.5 GB");
    expect(formatBytes(16 * GB)).toBe("16 GB");
  });
});

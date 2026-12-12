import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ConcernsCard } from "./ConcernsCard";
import { renderWithProviders, signInAs } from "../test/utils";
import type { AdminConcern } from "../api/client";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const IDENTITY = { email: "owner@example.com", token: "cps_test" };

function concern(over: Partial<AdminConcern> = {}): AdminConcern {
  return {
    id: "c1",
    application_id: "app-1",
    application_name: "packing",
    severity: "blocking",
    status: "open",
    blocks_production: true,
    title: "ออเดอร์ล้มเหลวบ่อย",
    detail: "Validate the order id before the query.",
    where: "POST /api/orders/:id (production)",
    environment: "production",
    service: "api",
    method: "POST",
    route: "/orders/:id",
    evidence: "7 5xx of 30 requests",
    raised_by_email: "admin@example.com",
    raised_at: "2026-12-12T01:00:00Z",
    updated_at: "2026-12-12T01:00:00Z",
    ...over,
  };
}

// A fake Platform API holding one concern, moved by the requests it gets.
function fakeApi(start: AdminConcern) {
  let current = start;
  const posts: { url: string; body: unknown }[] = [];
  const fetchMock = vi.fn((url: RequestInfo | URL, options?: RequestInit) => {
    const u = String(url);
    if (options?.method === "POST") {
      const body = options.body ? JSON.parse(String(options.body)) : undefined;
      posts.push({ url: u, body });
      if (u.endsWith("/acknowledge")) current = { ...current, status: "acknowledged", acknowledged_by_email: "owner@example.com", acknowledged_at: "2026-12-12T02:00:00Z" };
      else if (u.endsWith("/fixed")) current = { ...current, status: "fixed", blocks_production: false, fixed_by_email: "owner@example.com", fixed_at: "2026-12-12T03:00:00Z", fix_note: body.note };
      else if (u.endsWith("/close")) current = { ...current, status: "closed", blocks_production: false, closed_by_email: "admin@example.com", closed_at: "2026-12-12T04:00:00Z", close_note: body.note };
      else if (u.endsWith("/concerns")) return Promise.resolve(jsonResponse(concern({ id: "c2", ...body }), 201));
      return Promise.resolve(jsonResponse(current));
    }
    const all = u.includes("all=true");
    const active = current.status === "open" || current.status === "acknowledged";
    return Promise.resolve(jsonResponse({ concerns: all || active ? [current] : [] }));
  });
  return { fetchMock, posts };
}

describe("ConcernsCard", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs("owner@example.com");
  });
  afterEach(() => vi.unstubAllGlobals());

  it("lets an owner acknowledge a blocking concern and mark it fixed with a note", async () => {
    const { fetchMock, posts } = fakeApi(concern());
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderWithProviders(
      <ConcernsCard identity={IDENTITY} applicationId="app-1" applicationName="packing" isAdmin={false} isOwner />,
    );

    expect(await screen.findByText("ออเดอร์ล้มเหลวบ่อย")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Production deployments are blocked by 1 concern");
    expect(screen.getByText("POST /api/orders/:id (production)")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Close/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Raise a concern/ })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Acknowledge" }));
    expect(await screen.findByText(/Acknowledged by owner@example.com/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Acknowledge" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Mark fixed…" }));
    const submit = screen.getByRole("button", { name: "Mark fixed" });
    expect(submit).toBeDisabled(); // a note is required
    await user.type(screen.getByLabelText("What was fixed (required)"), "checked the id first");
    await user.click(submit);

    // Fixed is no longer active: it leaves the default list, and the block lifts.
    await waitFor(() => expect(screen.queryByText("ออเดอร์ล้มเหลวบ่อย")).not.toBeInTheDocument());
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(posts.map((p) => p.url.replace(/^.*\/applications/, ""))).toEqual([
      "/app-1/concerns/c1/acknowledge",
      "/app-1/concerns/c1/fixed",
    ]);
    expect(posts[1].body).toEqual({ note: "checked the id first" });

    await user.click(screen.getByLabelText("Show fixed and closed"));
    expect(await screen.findByText(/Fixed by owner@example.com.*checked the id first/)).toBeInTheDocument();
  });

  it("lets an administrator raise a concern and close one, but not answer for the owners", async () => {
    const { fetchMock, posts } = fakeApi(concern({ severity: "advisory", blocks_production: false }));
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderWithProviders(
      <ConcernsCard identity={IDENTITY} applicationId="app-1" applicationName="packing" isAdmin isOwner={false} />,
    );

    await screen.findByText("ออเดอร์ล้มเหลวบ่อย");
    expect(screen.queryByRole("button", { name: "Acknowledge" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Mark fixed…" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Raise a concern…" }));
    const form = screen.getByRole("form", { name: "Raise a concern on packing" });
    await user.type(within(form).getByLabelText("Title"), "Slow report page");
    await user.click(within(form).getByRole("button", { name: "Raise concern" }));
    await waitFor(() => expect(screen.queryByRole("form")).not.toBeInTheDocument());
    expect(posts[0].url).toMatch(/\/admin\/applications\/app-1\/concerns$/);
    expect(posts[0].body).toMatchObject({ severity: "advisory", title: "Slow report page" });

    await user.click(screen.getByRole("button", { name: "Close…" }));
    await user.type(screen.getByLabelText("Why close it (optional)"), "not needed");
    await user.click(screen.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByText("ออเดอร์ล้มเหลวบ่อย")).not.toBeInTheDocument());
    expect(posts[1].url).toMatch(/\/admin\/concerns\/c1\/close$/);
    expect(posts[1].body).toEqual({ note: "not needed" });
  });

  it("shows nothing to someone who is neither an owner nor an administrator", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ error: { code: "forbidden", message: "no" } }, 403)));
    const { container } = renderWithProviders(
      <ConcernsCard identity={IDENTITY} applicationId="app-1" applicationName="packing" isAdmin={false} isOwner={false} />,
    );
    await waitFor(() => expect(vi.mocked(fetch)).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});

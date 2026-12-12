import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Concerns } from "./Concerns";
import { renderWithProviders, signInAs } from "../test/utils";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const base = {
  severity: "blocking",
  detail: "",
  environment: "production",
  service: "api",
  method: "POST",
  route: "/orders",
  evidence: "",
  raised_by_email: "admin@example.com",
  raised_at: "2026-12-12T01:00:00Z",
  updated_at: "2026-12-12T01:00:00Z",
};

const CONCERNS = [
  { ...base, id: "c1", application_id: "a1", application_name: "packing", status: "open", blocks_production: true, title: "Orders fail", where: "POST /api/orders (production)" },
  { ...base, id: "c2", application_id: "a2", application_name: "report", status: "fixed", blocks_production: false, title: "Report is slow", where: "", fixed_by_email: "owner@example.com", fixed_at: "2026-12-12T02:00:00Z", fix_note: "added an index" },
  { ...base, id: "c3", application_id: "a2", application_name: "report", status: "closed", blocks_production: false, title: "Old one", where: "", closed_by_email: "admin@example.com", closed_at: "2026-12-11T02:00:00Z" },
];

describe("Concerns", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs("admin@example.com");
  });
  afterEach(() => vi.unstubAllGlobals());

  it("lists the active concerns, filters by status, and reopens a fixed one", async () => {
    const posts: { url: string; body: unknown }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((url: RequestInfo | URL, options?: RequestInit) => {
        if (options?.method === "POST") {
          const body = JSON.parse(String(options.body));
          posts.push({ url: String(url), body });
          return Promise.resolve(
            jsonResponse({ ...CONCERNS[1], status: "open", blocks_production: true, fixed_at: undefined, fix_note: undefined, close_note: body.note }),
          );
        }
        return Promise.resolve(jsonResponse({ concerns: CONCERNS }));
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<Concerns />, { route: "/concerns" });

    expect(await screen.findByText("Orders fail")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "packing" })).toHaveAttribute("href", "/applications/a1");
    expect(screen.queryByText("Report is slow")).not.toBeInTheDocument();
    expect(screen.getByText(/1 blocking production · 1 marked fixed/)).toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText(/Show/), "fixed");
    expect(screen.getByText("Report is slow")).toBeInTheDocument();
    expect(screen.getByText(/added an index/)).toBeInTheDocument();
    expect(screen.queryByText("Orders fail")).not.toBeInTheDocument();
    // An administrator here answers for nobody's application.
    expect(screen.queryByRole("button", { name: "Acknowledge" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Reopen…" }));
    await user.type(screen.getByLabelText("Why reopen it (optional)"), "still failing");
    await user.click(screen.getByRole("button", { name: "Reopen" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].url).toMatch(/\/admin\/concerns\/c2\/reopen$/);
    expect(posts[0].body).toEqual({ note: "still failing" });
    // Reopened, it is no longer "fixed": it leaves this filter.
    await waitFor(() => expect(screen.queryByText("Report is slow")).not.toBeInTheDocument());
  });

  it("tells someone who isn't an administrator", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ error: { code: "forbidden", message: "no" } }, 403)));
    renderWithProviders(<Concerns />, { route: "/concerns" });
    expect(await screen.findByText(/Only platform administrators/)).toBeInTheDocument();
  });
});

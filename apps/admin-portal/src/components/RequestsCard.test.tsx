import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { RequestsCard } from "./RequestsCard";
import { renderWithProviders, signInAs } from "../test/utils";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const HEAD = {
  application_id: "app-1",
  application_name: "leave",
  your_role: "primary",
  head: { build_id: "b-2", application_name: "leave-dev", dev_copy: true, by: "somchai@sti-th.com", at: "2026-12-26T08:00:00Z" },
  mine: null,
  building: [],
  coworkers: [
    { email: "employee@example.com", role: "primary" },
    { email: "somchai@sti-th.com", role: "technical" },
  ],
};

const OPEN = {
  id: "r-1",
  application_id: "app-1",
  application_name: "leave",
  status: "open",
  title: "Dashboard legend overlaps",
  detail: "On a small screen",
  page: "/leave/dashboard",
  raised_by_email: "somchai@sti-th.com",
  raised_at: "2026-12-26T08:10:00Z",
  assignee_email: "",
  updated_at: "2026-12-26T08:10:00Z",
};

describe("RequestsCard", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs();
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("shows nothing to someone who doesn't work on the application", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ error: { code: "not_a_coworker", message: "no" } }, 403));
    vi.stubGlobal("fetch", fetchMock);
    const { container } = renderWithProviders(<RequestsCard applicationId="app-1" />);
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it("lists requests, raises one for a co-worker, and marks one done with a note", async () => {
    const posts: { url: string; body: unknown }[] = [];
    const fetchMock = vi.fn().mockImplementation((url: string, opts?: RequestInit) => {
      if (opts?.method === "POST") {
        posts.push({ url, body: JSON.parse(String(opts.body)) });
        return Promise.resolve(jsonResponse({ ...OPEN, status: "done" }));
      }
      if (url.includes("/head")) return Promise.resolve(jsonResponse(HEAD));
      return Promise.resolve(jsonResponse({ requests: [OPEN] }));
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderWithProviders(<RequestsCard applicationId="app-1" />);

    expect(await screen.findByText("Dashboard legend overlaps")).toBeInTheDocument();
    expect(screen.getByText(/Newest version: somchai@sti-th.com/)).toBeInTheDocument();
    expect(screen.getByText(/somchai@sti-th.com \(contributor\)/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "New request…" }));
    await user.type(screen.getByLabelText("What should change"), "Bigger buttons");
    await user.selectOptions(screen.getByLabelText("For"), "somchai@sti-th.com");
    await user.click(screen.getByRole("button", { name: "Send request" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0].url).toContain("/applications/app-1/requests");
    expect(posts[0].body).toMatchObject({ title: "Bigger buttons", assignee_email: "somchai@sti-th.com" });

    await user.click(screen.getByRole("button", { name: "Mark done…" }));
    const save = screen.getByRole("button", { name: "Save" });
    expect(save).toBeDisabled(); // a note is required
    await user.type(screen.getByLabelText(/What was done/), "Moved the legend below the chart");
    await user.click(save);
    await waitFor(() => expect(posts).toHaveLength(2));
    expect(posts[1].url).toContain("/applications/app-1/requests/r-1/status");
    expect(posts[1].body).toEqual({ status: "done", note: "Moved the legend below the chart" });
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Users } from "./Users";
import { renderWithProviders, signInAs } from "../test/utils";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const base = {
  department: "IT",
  status: "active",
  has_password: true,
  password_must_change: false,
  created_at: "2026-10-01T00:00:00Z",
};

// The administrators' user access control (DEC-038): who is an
// administrator, and the approver keys, set without editing .env.
describe("Users: user access control (DEC-038)", () => {
  let accounts: Array<Record<string, unknown>>;
  let access: { admins: Array<Record<string, unknown>>; keys: Array<Record<string, unknown>>; signed_approvals: boolean };
  let calls: Array<{ method: string; url: string; body?: unknown }>;

  beforeEach(() => {
    localStorage.clear();
    signInAs("root@example.com");
    accounts = [
      { ...base, id: "u-root", email: "root@example.com", full_name: "Root", is_admin: true, is_approver: true },
      { ...base, id: "u-it", email: "it@example.com", full_name: "IT", is_admin: false, is_approver: false },
    ];
    access = {
      admins: [{ email: "root@example.com", source: "settings" }],
      keys: [{ email: "root@example.com", fingerprint: "SHA256:root", source: "settings" }],
      signed_approvals: true,
    };
    calls = [];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string, options?: RequestInit) => {
        const method = options?.method ?? "GET";
        const body = options?.body ? JSON.parse(options.body as string) : undefined;
        calls.push({ method, url, body });
        if (method === "PUT" && url.endsWith("/admin/access/admins/u-it")) {
          accounts[1] = { ...accounts[1], is_admin: true };
          access.admins.push({ user_id: "u-it", email: "it@example.com", source: "portal", granted_by: "root@example.com" });
          return Promise.resolve(jsonResponse({ user: { id: "u-it", email: "it@example.com" } }));
        }
        if (method === "DELETE" && url.endsWith("/admin/access/admins/u-it")) {
          accounts[1] = { ...accounts[1], is_admin: false };
          access.admins = access.admins.filter((a) => a.email !== "it@example.com");
          return Promise.resolve(jsonResponse({ user: { id: "u-it", email: "it@example.com" } }));
        }
        if (method === "POST" && url.endsWith("/admin/access/keys")) {
          if (!(body.key as string).includes("=ed25519:")) {
            return Promise.resolve(
              jsonResponse({ error: { code: "bad_approver_key", message: "paste the line keygen printed" } }, 400),
            );
          }
          const key = { id: "k-1", email: "it@example.com", fingerprint: "SHA256:it", label: body.label, source: "portal", added_by: "root@example.com", added_at: "2026-12-26T00:00:00Z" };
          access.keys.push(key);
          accounts[1] = { ...accounts[1], is_approver: true };
          return Promise.resolve(jsonResponse({ key }, 201));
        }
        if (method === "DELETE" && url.endsWith("/admin/access/keys/k-1")) {
          access.keys = access.keys.filter((k) => k.id !== "k-1");
          accounts[1] = { ...accounts[1], is_approver: false };
          return Promise.resolve(jsonResponse({ key: { id: "k-1" } }));
        }
        if (url.endsWith("/admin/access")) return Promise.resolve(jsonResponse(access));
        return Promise.resolve(jsonResponse({ users: accounts }));
      }),
    );
    vi.stubGlobal("confirm", () => true);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("makes an account an administrator and removes it again; a .env administrator can't be removed", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Users />, { route: "/users" });

    const root = (await screen.findAllByRole("row", { name: /root@example\.com/ }))[0];
    expect(within(root).getByText(".env")).toBeInTheDocument();
    expect(within(root).queryByRole("button", { name: /administrator/i })).toBeNull();

    const it = screen.getByRole("row", { name: /it@example\.com/ });
    await user.click(within(it).getByRole("button", { name: "Make administrator" }));
    await screen.findByText("it@example.com is now an administrator.");
    expect(calls.some((c) => c.method === "PUT" && c.url.endsWith("/admin/access/admins/u-it"))).toBe(true);

    const itNow = screen.getByRole("row", { name: /it@example\.com/ });
    await user.click(within(itNow).getByRole("button", { name: "Remove administrator" }));
    await screen.findByText("it@example.com is no longer an administrator.");
  });

  it("adds an approver key from the pasted keygen line, and removes it", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Users />, { route: "/users" });

    await screen.findByRole("row", { name: /SHA256:root/ });
    await user.type(screen.getByLabelText("Public key"), "it@example.com=ed25519:AAAA");
    await user.type(screen.getByLabelText("Label (optional)"), "IT notebook");
    await user.click(screen.getByRole("button", { name: "Add approver key" }));

    await screen.findByText(/Approver key added for it@example\.com/);
    const post = calls.find((c) => c.method === "POST");
    expect(post?.body).toEqual({ key: "it@example.com=ed25519:AAAA", label: "IT notebook" });
    const row = screen.getByRole("row", { name: /SHA256:it/ });
    expect(within(row).getByText("IT notebook")).toBeInTheDocument();
    // The settings key has no Remove button.
    expect(within(screen.getByRole("row", { name: /SHA256:root/ })).queryByRole("button")).toBeNull();

    await user.click(within(row).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(screen.queryByRole("row", { name: /SHA256:it/ })).toBeNull());
  });

  it("shows the API's refusal of a line that isn't a key", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Users />, { route: "/users" });

    await screen.findByRole("row", { name: /SHA256:root/ });
    await user.type(screen.getByLabelText("Public key"), "not a key");
    await user.click(screen.getByRole("button", { name: "Add approver key" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/paste the line keygen printed/);
  });

  it("says owners approve while there is no key", async () => {
    access.keys = [];
    access.signed_approvals = false;
    renderWithProviders(<Users />, { route: "/users" });
    expect(await screen.findByText(/No approver key yet/)).toBeInTheDocument();
  });
});

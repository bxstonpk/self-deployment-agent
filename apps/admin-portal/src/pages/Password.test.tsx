import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Route, Routes } from "react-router-dom";
import { Account } from "./Account";
import { Users } from "./Users";
import { SignIn } from "./SignIn";
import { renderWithProviders, signInAs } from "../test/utils";
import { loadIdentity } from "../identity";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const ACCOUNTS = [
  {
    id: "u-admin",
    email: "admin@example.com",
    full_name: "Admin",
    department: "IT",
    status: "active",
    has_password: true,
    password_must_change: false,
    created_at: "2026-10-01T00:00:00Z",
    is_admin: true,
    is_approver: true,
  },
  {
    id: "u-bob",
    email: "bob@example.com",
    full_name: "Bob",
    department: "Sales",
    status: "active",
    has_password: true,
    password_must_change: false,
    created_at: "2026-10-02T00:00:00Z",
    is_admin: false,
    is_approver: false,
  },
];

const ACCESS = {
  admins: [{ email: "admin@example.com", source: "settings" }],
  keys: [{ email: "admin@example.com", fingerprint: "SHA256:settingskey", source: "settings" }],
  signed_approvals: true,
};

async function fillPasswords(current: string, next: string, again = next) {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText(/current password|temporary password/i), current);
  await user.type(screen.getByLabelText(/^new password$/i), next);
  await user.type(screen.getByLabelText(/new password again/i), again);
  return user;
}

describe("Account: change password (DEC-037)", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs("alice@example.com");
  });
  afterEach(() => vi.unstubAllGlobals());

  it("sends the current and new password and reports the other sign-ins ended", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ changed: true, other_sessions_ended: 2 }));
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Account />, { route: "/account" });

    const user = await fillPasswords("old-password-1", "new-password-22");
    await user.click(screen.getByRole("button", { name: /change password/i }));

    await screen.findByText(/2 other sign-in\(s\) were signed out/);
    const [url, options] = fetchMock.mock.calls[0];
    expect(url as string).toMatch(/\/auth\/password$/);
    expect(JSON.parse(options.body as string)).toEqual({
      current_password: "old-password-1",
      new_password: "new-password-22",
    });
  });

  it("refuses a mismatched confirmation without calling the API", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    renderWithProviders(<Account />, { route: "/account" });

    const user = await fillPasswords("old-password-1", "new-password-22", "new-password-23");
    await user.click(screen.getByRole("button", { name: /change password/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/don't match/);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("shows the API's refusal of a wrong current password", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({ error: { code: "wrong_current_password", message: "The current password is wrong." } }, 400),
      ),
    );
    renderWithProviders(<Account />, { route: "/account" });

    const user = await fillPasswords("not-the-password", "new-password-22");
    await user.click(screen.getByRole("button", { name: /change password/i }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/current password is wrong/i);
  });

  it("after a reset, a new password clears the must-change flag", async () => {
    localStorage.setItem(
      "admin-portal.identity",
      JSON.stringify({ email: "bob@example.com", token: "cps_temp", mustChangePassword: true }),
    );
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ changed: true, other_sessions_ended: 0 })));
    renderWithProviders(
      <Routes>
        <Route path="/account" element={<Account />} />
        <Route path="/applications" element={<p>applications page</p>} />
      </Routes>,
      { route: "/account" },
    );

    expect(screen.getByRole("heading", { name: /set a new password/i })).toBeInTheDocument();
    const user = await fillPasswords("ABCD-EFGH-JKLM-NPQR", "bobs-own-password");
    await user.click(screen.getByRole("button", { name: /change password/i }));

    await screen.findByText("applications page");
    expect(loadIdentity()?.mustChangePassword).toBe(false);
  });
});

describe("SignIn with a temporary password", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.unstubAllGlobals());

  it("goes to the account page and remembers that the password must change", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        jsonResponse({
          token: "cps_temp",
          expires_at: "2099-01-01T00:00:00Z",
          user: { id: "u-bob", email: "bob@example.com", full_name: "Bob", department_id: "d1", password_must_change: true },
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <Routes>
        <Route path="/sign-in" element={<SignIn />} />
        <Route path="/account" element={<p>account page</p>} />
        <Route path="/applications" element={<p>applications page</p>} />
      </Routes>,
      { route: "/sign-in" },
    );

    await user.type(screen.getByLabelText(/email/i), "bob@example.com");
    await user.type(screen.getByLabelText(/password/i), "ABCD-EFGH-JKLM-NPQR");
    await user.click(screen.getByRole("button", { name: /sign in/i }));

    await screen.findByText("account page");
    expect(loadIdentity()?.mustChangePassword).toBe(true);
  });
});

describe("Users: administrator's password reset (DEC-037)", () => {
  beforeEach(() => {
    localStorage.clear();
    signInAs("admin@example.com");
  });
  afterEach(() => vi.unstubAllGlobals());

  it("lists accounts, offers no reset of one's own, and shows the temporary password once", async () => {
    let reset = false;
    const fetchMock = vi.fn().mockImplementation((url: string, options?: RequestInit) => {
      if (options?.method === "POST" && url.endsWith("/admin/users/u-bob/password-reset")) {
        reset = true;
        return Promise.resolve(
          jsonResponse({ user: { id: "u-bob", email: "bob@example.com" }, temporary_password: "ABCD-EFGH-JKLM-NPQR" }),
        );
      }
      if (url.endsWith("/admin/access")) return Promise.resolve(jsonResponse(ACCESS));
      const users = reset ? [ACCOUNTS[0], { ...ACCOUNTS[1], password_must_change: true }] : ACCOUNTS;
      return Promise.resolve(jsonResponse({ users }));
    });
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal("confirm", () => true);
    const user = userEvent.setup();
    renderWithProviders(<Users />, { route: "/users" });

    const own = (await screen.findAllByText("admin@example.com"))[0].closest("tr")!;
    expect(within(own).queryByRole("button", { name: /reset password/i })).toBeNull();
    expect(within(own).getByText("administrator")).toBeInTheDocument();
    expect(within(own).getByText("approver")).toBeInTheDocument();

    const bob = screen.getByText("bob@example.com").closest("tr")!;
    await user.click(within(bob).getByRole("button", { name: /reset password/i }));

    expect(await screen.findByTestId("temporary-password")).toHaveTextContent("ABCD-EFGH-JKLM-NPQR");
    await waitFor(() =>
      expect(within(screen.getByRole("row", { name: /bob@example\.com/ })).getByText("temporary")).toBeInTheDocument(),
    );
    await user.click(screen.getByRole("button", { name: /done/i }));
    expect(screen.queryByTestId("temporary-password")).toBeNull();
  });

  it("does nothing when the administrator cancels", async () => {
    const fetchMock = vi.fn().mockImplementation((url: string) =>
      Promise.resolve(jsonResponse(url.endsWith("/admin/access") ? ACCESS : { users: ACCOUNTS })),
    );
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal("confirm", () => false);
    const user = userEvent.setup();
    renderWithProviders(<Users />, { route: "/users" });

    const bob = (await screen.findByText("bob@example.com")).closest("tr")!;
    await user.click(within(bob).getByRole("button", { name: /reset password/i }));

    expect(fetchMock.mock.calls.every((c) => (c[1] as RequestInit | undefined)?.method !== "POST")).toBe(true);
  });
});

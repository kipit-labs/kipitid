import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { StepUp } from "../account/step-up.js";
import { me, mockApi, renderAccounts, state } from "../test/render.js";
import type { Account } from "../types.gen.js";
import { AdminGate } from "./admin-gate.js";
import { Invites } from "./invites.js";
import { Members } from "./members.js";

const ana: Account = { id: "ana", email: "ana@example.com", name: "Ana", groups: [], language: "en", createdAt: "2026-11-02T00:00:00Z", mfa: false };
const bob: Account = { ...ana, id: "bob", email: "bob@example.com", name: "Bob", groups: ["admin"], mfa: false };
const noFactors = { "GET /api/me/mfa": { json: { totp: false, recoveryCodes: 0, passkeys: [] } } };

describe("AdminGate", () => {
  it("asks an admin without a second factor to add one, as the server says", () => {
    mockApi(noFactors);
    renderAccounts(<AdminGate>admin</AdminGate>, { auth: state({ user: { ...me, mfa: false }, adminAccess: "mfa_setup_required" }) });
    expect(screen.getByRole("heading", { name: "Admins need a second factor" })).toBeInTheDocument();
    expect(screen.queryByText("admin")).not.toBeInTheDocument();
  });

  it("lets a home admin in without a second factor here", () => {
    renderAccounts(<AdminGate>admin</AdminGate>, { auth: state({ user: { ...me, mfa: false }, atProvider: true }) });
    expect(screen.getByText("admin")).toBeInTheDocument();
  });

  it.each([
    ["provider_mfa_required", "Your admin rights need a sign-in at kipitid with your second factor."],
    ["reauth_required", "Your admin rights need a recent sign-in at kipitid."],
  ])("sends a home admin to sign in there again when the state says %s", (adminAccess, text) => {
    renderAccounts(<AdminGate>admin</AdminGate>, {
      auth: state({ user: { ...me, mfa: false }, atProvider: true, adminAccess }),
      config: { home: { name: "kipitid", start: "/auth/kipitid" } },
    });
    expect(screen.getByText(text)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Sign in again at kipitid" }).getAttribute("href")).toMatch(/^\/auth\/kipitid\?prompt=login&next=/);
    expect(screen.queryByText("admin")).not.toBeInTheDocument();
  });

  it("asks to confirm it's you when the state says the second factor is stale", async () => {
    mockApi({ ...noFactors, "GET /api/me/identities": { json: { password: true, identities: [] } } });
    renderAccounts(<AdminGate>admin</AdminGate>, { auth: state({ user: me, adminAccess: "step_up_required" }) });
    expect(await screen.findByText("Confirm it's you")).toBeInTheDocument();
    expect(screen.queryByText("admin")).not.toBeInTheDocument();
  });

  it("asks to confirm it's you when an action asked for it", async () => {
    mockApi({ ...noFactors, "GET /api/me/identities": { json: { password: true, identities: [] } } });
    renderAccounts(<AdminGate>admin</AdminGate>, { stepUp: "step_up_required" });
    expect(await screen.findByText("Confirm it's you")).toBeInTheDocument();
    expect(screen.queryByText("admin")).not.toBeInTheDocument();
  });
});

describe("StepUp", () => {
  it("sends a home provider's admin to sign in there again", () => {
    renderAccounts(<StepUp description="" reason="reauth_required" />, { config: { home: { name: "kipitid", start: "/auth/kipitid" } } });
    expect(screen.getByText("Your admin rights need a recent sign-in at kipitid.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Sign in again at kipitid" }).getAttribute("href")).toMatch(/^\/auth\/kipitid\?prompt=login&next=/);
  });

  it("asks for the home provider's second factor", () => {
    renderAccounts(<StepUp description="" reason="provider_mfa_required" />, { config: { home: { name: "kipitid", start: "/auth/kipitid" } } });
    expect(screen.getByText("Your admin rights need a sign-in at kipitid with your second factor.")).toBeInTheDocument();
  });
});

describe("Members", () => {
  it("lists, finds and bans people", async () => {
    const calls = mockApi({
      "GET /api/admin/users": { json: [me, ana, bob] },
      "PUT /api/admin/users/ana/ban": { status: 204 },
    });
    renderAccounts(<Members />);
    expect(await screen.findByText("Bob is an admin without a second factor", { exact: false })).toBeInTheDocument();
    await userEvent.type(screen.getByRole("searchbox", { name: "Search by name or email" }), "ana");
    expect(screen.getByRole("status")).toHaveTextContent("1 person");
    await userEvent.click(screen.getAllByRole("button", { name: "Actions for Ana" })[0]);
    await userEvent.click(await screen.findByRole("menuitem", { name: "Ban" }));
    const dialog = await screen.findByRole("dialog", { name: "Ban Ana?" });
    await userEvent.type(within(dialog).getByLabelText("Reason"), "spam");
    await userEvent.click(within(dialog).getByRole("button", { name: "Ban" }));
    expect(await screen.findByText("Ana is banned.")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "PUT", url: "/api/admin/users/ana/ban", body: { reason: "spam" } });
  });

  it("names someone without a name by their email, in the lists, the details and what is done to them", async () => {
    mockApi({ "GET /api/admin/users": { json: [me, { ...ana, name: "" }] }, "GET /api/admin/groups": { json: ["admin"] } });
    renderAccounts(<Members />);
    // The table's, which hides the email column when narrow, and the phone's row.
    const names = await screen.findAllByRole("button", { name: "ana@example.com" });
    expect(names).toHaveLength(2);
    await userEvent.click(screen.getAllByRole("button", { name: "Actions for ana@example.com" })[0]);
    await userEvent.click(await screen.findByRole("menuitem", { name: "Ban" }));
    const dialog = await screen.findByRole("dialog", { name: "Ban ana@example.com?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await userEvent.click(names[0]);
    expect(await screen.findByRole("dialog", { name: "ana@example.com" })).toHaveTextContent("No name");
  });

  it("shows people's pictures where the app has them, and what it adds to their details", async () => {
    mockApi({ "GET /api/admin/users": { json: [me, ana] }, "GET /api/admin/groups": { json: ["admin"] } });
    const picture = vi.fn((u: Account) => (u.id === "ana" ? "/ana.jpg" : undefined));
    renderAccounts(<Members details={(u) => <p>{`More of ${u.name}`}</p>} />, { config: { picture } });
    await userEvent.click((await screen.findAllByRole("button", { name: "Ana" }))[0]);
    expect(await screen.findByRole("dialog", { name: "Ana" })).toHaveTextContent("More of Ana");
    expect(picture).toHaveBeenCalledWith(expect.objectContaining({ id: "ana" }));
  });

  it("doesn't warn of admins without a second factor where they need none", async () => {
    mockApi({ "GET /api/admin/users": { json: [me, ana, bob] } });
    renderAccounts(<Members />, { auth: state({ user: me, adminMfaOptional: true }) });
    expect((await screen.findAllByText("No 2FA")).length).toBeGreaterThan(0);
    expect(screen.queryByText("without a second factor", { exact: false })).not.toBeInTheDocument();
  });

  it("says a home account's second factor is at the provider", async () => {
    mockApi({ "GET /api/admin/users": { json: [{ ...bob, atProvider: true }] } });
    renderAccounts(<Members />, { config: { home: { name: "kipitid", start: "/auth/kipitid" } } });
    expect((await screen.findAllByText("At kipitid")).length).toBeGreaterThan(0);
    expect(screen.queryByText("No 2FA")).not.toBeInTheDocument();
    expect(screen.queryByText("without a second factor", { exact: false })).not.toBeInTheDocument();
  });

  it("links to the invites and the person's audit through the app's pages", async () => {
    mockApi({ "GET /api/admin/users": { json: [me, ana] }, "GET /api/admin/groups": { json: ["admin"] } });
    const { navigate } = renderAccounts(<Members />, { config: { paths: { invites: "/people/invite", audit: (email) => (email ? `/log?email=${email}` : "/log") } } });
    await userEvent.click(screen.getByRole("link", { name: "Invite someone" }));
    expect(navigate).toHaveBeenCalledWith("/people/invite");
    await userEvent.click(screen.getByRole("link", { name: "Audit log" }));
    expect(navigate).toHaveBeenCalledWith("/log");
    await userEvent.click((await screen.findAllByRole("button", { name: "Ana" }))[0]);
    expect(await screen.findByRole("link", { name: "See in the audit log" })).toHaveAttribute("href", "/log?email=ana@example.com");
  });
});

describe("Members, local login off", () => {
  it("offers no invite, password or recovery link: the server serves none", async () => {
    mockApi({ "GET /api/admin/users": { json: [me, ana] } });
    renderAccounts(<Members />, { auth: state({ user: me, localOff: true }) });
    await userEvent.click((await screen.findAllByRole("button", { name: "Actions for Ana" }))[0]);
    expect(await screen.findByRole("menuitem", { name: "Ban" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Password link" })).not.toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Recovery link" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Invite someone" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Audit log" })).not.toBeInTheDocument();
  });
});

describe("Invites", () => {
  it("says invites are off, and asks for none, when local login is off", () => {
    const calls = mockApi({});
    renderAccounts(<Invites />, { auth: state({ user: me, localOff: true }) });
    expect(screen.getByText("Invites are off: people join by signing in with the provider.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Invite" })).not.toBeInTheDocument();
    expect(calls).toEqual([]);
  });

  it("makes an invite with its link, and revokes one", async () => {
    const invite = { id: "i1", email: "new@example.com", createdBy: "me", createdAt: "2026-11-29T00:00:00Z", expiresAt: "2026-12-06T00:00:00Z", emailed: false };
    const calls = mockApi({
      "GET /api/admin/invites": { json: [invite] },
      "GET /api/admin/users": { json: [me] },
      "POST /api/admin/invites": { json: { ...invite, link: "https://id.example.com/invite#token=t", emailSent: false } },
      "DELETE /api/admin/invites/i1": { status: 204 },
    });
    renderAccounts(<Invites />, { auth: state({ user: me, emailEnabled: false }) });
    await userEvent.type(screen.getByLabelText("Email"), "new@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Invite" }));
    expect(await screen.findByText("Invite for new@example.com")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "POST", url: "/api/admin/invites", body: { email: "new@example.com", send: false } });
    const list = screen.getByRole("list", { name: "Pending invites" });
    expect(within(list).getByText("Invited by Me", { exact: false })).toBeInTheDocument();
    await userEvent.click(within(list).getByRole("button", { name: "Revoke the invite of new@example.com" }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Revoke" }));
    expect(await screen.findByText("Invite revoked.")).toBeInTheDocument();
  });
});

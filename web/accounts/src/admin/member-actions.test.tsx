import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import type { Account, SessionView } from "../types.gen.js";
import { Members } from "./members.js";

const ana: Account = { id: "ana", email: "ana@example.com", name: "Ana", groups: [], language: "en", createdAt: "2026-11-02T00:00:00Z", mfa: false };
const session = (id: string, userAgent: string, ip: string): SessionView => ({
  id,
  userAgent,
  ip,
  createdAt: "2026-11-29T00:00:00Z",
  lastUsedAt: "2026-11-29T00:00:00Z",
  expiresAt: "2026-12-29T00:00:00Z",
  current: false,
});
const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0";
const safari = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1";

const home = { name: "kipitid", start: "/auth/kipitid" };

async function act(name: string) {
  await userEvent.click((await screen.findAllByRole("button", { name: "Actions for Ana" }))[0]);
  await userEvent.click(await screen.findByRole("menuitem", { name }));
}

describe("Members, a member's sessions", () => {
  it("lists where they are signed in, and signs them out of one device or everywhere", async () => {
    const calls = mockApi({
      "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, ana] },
      "GET /api/admin/users/ana/sessions": { json: [session("s1", firefox, "192.0.2.1"), session("s2", safari, "192.0.2.2")] },
      "DELETE /api/admin/users/ana/sessions/s2": { status: 204 },
      "DELETE /api/admin/users/ana/sessions": { status: 204 },
    });
    renderAccounts(<Members />);
    await act("Signed-in devices");
    const dialog = await screen.findByRole("dialog", { name: "Where Ana is signed in" });
    const devices = await within(dialog).findByRole("list", { name: "Where Ana is signed in" });
    expect(within(devices).getAllByRole("listitem")).toHaveLength(2);
    await userEvent.click(within(devices).getAllByRole("button", { name: /^Sign out / })[1]);
    await expect.poll(() => calls).toContainEqual({ method: "DELETE", url: "/api/admin/users/ana/sessions/s2", body: undefined });
    await userEvent.click(within(dialog).getByRole("button", { name: "Sign out everywhere" }));
    expect(await screen.findByText("Ana is signed out everywhere.")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "DELETE", url: "/api/admin/users/ana/sessions", body: undefined });
  });

  it("reads the list again after a sign-out that failed", async () => {
    const calls = mockApi({
      "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, ana] },
      "GET /api/admin/users/ana/sessions": { json: [session("s1", firefox, "192.0.2.1")] },
      "DELETE /api/admin/users/ana/sessions": { status: 500, json: { error: "down", code: "internal" } },
    });
    renderAccounts(<Members />);
    await act("Signed-in devices");
    const dialog = await screen.findByRole("dialog", { name: "Where Ana is signed in" });
    await userEvent.click(await within(dialog).findByRole("button", { name: "Sign out everywhere" }));
    await expect.poll(() => calls.filter((c) => c.url === "/api/admin/users/ana/sessions" && c.method === "GET")).toHaveLength(2);
  });

  it("says when they are signed in nowhere", async () => {
    mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, ana] }, "GET /api/admin/users/ana/sessions": { json: [] } });
    renderAccounts(<Members />);
    await act("Signed-in devices");
    expect(await screen.findByText("Not signed in anywhere.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Sign out everywhere" })).not.toBeInTheDocument();
  });
});

describe("Members, deleting an account", () => {
  it("deletes it once confirmed", async () => {
    const calls = mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, ana] }, "DELETE /api/admin/users/ana": { status: 204 } });
    renderAccounts(<Members />);
    await act("Delete account");
    const dialog = await screen.findByRole("dialog", { name: "Delete Ana's account?" });
    expect(within(dialog).getByText(/everything of theirs on kipitfit go for good/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Delete account" }));
    expect(await screen.findByText("Ana's account is deleted.")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "DELETE", url: "/api/admin/users/ana", body: undefined });
  });

  it("says an account of the home provider stays there", async () => {
    mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, { ...ana, atProvider: true }] }, "DELETE /api/admin/users/ana": { status: 204 } });
    renderAccounts(<Members />, { config: { home } });
    await act("Remove from kipitfit");
    const dialog = await screen.findByRole("dialog", { name: "Remove Ana from kipitfit?" });
    expect(within(dialog).getByText(/Their kipitid account stays/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove from kipitfit" }));
    expect(await screen.findByText("Ana is removed from kipitfit.")).toBeInTheDocument();
  });

  it("says why the server refused", async () => {
    mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, ana] }, "DELETE /api/admin/users/ana": { status: 409, json: { error: "x", code: "last_admin" } } });
    renderAccounts(<Members />);
    await act("Delete account");
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete account" }));
    expect(await screen.findByText("Couldn't delete the account")).toBeInTheDocument();
  });
});

describe("Members, someone the home provider signs in", () => {
  const menu = async (user: Account, mail = true) => {
    mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, user] }, "GET /api/admin/users/ana/sessions": { json: [session("s1", firefox, "192.0.2.1")] }, "GET /api/admin/groups": { json: [] } });
    renderAccounts(<Members />, { auth: state({ user: me, emailEnabled: mail }), config: { home } });
    await userEvent.click((await screen.findAllByRole("button", { name: "Actions for Ana" }))[0]);
    return (await screen.findAllByRole("menuitem")).map((i) => i.textContent);
  };

  it.each<[string, Partial<Account>, string[]]>([
    ["a member", {}, ["Signed-in devices", "Ban from kipitfit", "Remove from kipitfit"]],
    ["an admin", { groups: ["admin"] }, ["Signed-in devices", "Remove from kipitfit"]],
    ["someone banned", { bannedAt: "2026-12-01T00:00:00Z" }, ["Signed-in devices", "Lift the ban", "Remove from kipitfit"]],
    ["someone kipitid banned", { bannedAtProvider: true }, ["Signed-in devices", "Ban from kipitfit", "Remove from kipitfit"]],
    ["someone banned at both", { bannedAt: "2026-12-01T00:00:00Z", bannedAtProvider: true }, ["Signed-in devices", "Lift the ban", "Remove from kipitfit"]],
  ])("offers what applies to this app alone: %s", async (_, user, items) => {
    expect(await menu({ ...ana, atProvider: true, ...user })).toEqual(items);
  });

  it("offers everything for an account made here", async () => {
    expect(await menu(ana)).toEqual(["Password link", "Recovery link", "Make admin", "Signed-in devices", "Ban", "Delete account"]);
  });

  it("says a ban and a sign-out stop at this app", async () => {
    await menu({ ...ana, atProvider: true });
    await userEvent.click(screen.getByRole("menuitem", { name: "Ban from kipitfit" }));
    expect(await screen.findByRole("dialog", { name: "Ban Ana from kipitfit?" })).toHaveTextContent("Their kipitid account and their other apps stay as they are.");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act("Signed-in devices");
    expect(await screen.findByRole("dialog")).toHaveTextContent("They stay signed in at kipitid");
    expect(await screen.findByRole("button", { name: "Sign out of kipitfit" })).toBeInTheDocument();
  });

  it("says where the rest is managed", async () => {
    await menu({ ...ana, atProvider: true });
    await userEvent.keyboard("{Escape}");
    await userEvent.click(screen.getAllByRole("button", { name: "Ana" })[0]);
    expect(await screen.findByText(/^They sign in with kipitid: their password/)).toBeInTheDocument();
  });
});

describe("Members, someone kipitid banned", () => {
  const eve: Account = { ...ana, atProvider: true, bannedAtProvider: true };
  const both: Account = { ...eve, bannedAt: "2026-12-01T00:00:00Z", banReason: "Spam" };
  const show = (user: Account) => {
    const calls = mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, user] }, "DELETE /api/admin/users/ana/ban": { status: 204 }, "GET /api/admin/groups": { json: [] } });
    renderAccounts(<Members />, { auth: state({ user: me }), config: { home } });
    return calls;
  };

  it("is banned there, not active, in the list, its group and the details", async () => {
    show(eve);
    expect(within(await screen.findByRole("list", { name: "Banned" })).getByText("Banned at kipitid")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Members" })).not.toBeInTheDocument();
    await userEvent.click(screen.getAllByRole("button", { name: "Ana" })[0]);
    const details = await screen.findByRole("dialog", { name: "Ana" });
    expect(within(details).getByText("Banned at kipitid")).toBeInTheDocument();
    expect(within(details).queryByText("Active")).not.toBeInTheDocument();
  });

  it("cuts a long host in the list, whole on hover and in the details", async () => {
    mockApi({ "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, both] }, "GET /api/admin/groups": { json: [] } });
    renderAccounts(<Members />, { auth: state({ user: me }), config: { home: { ...home, name: "accounts.mountain-club.example" } } });
    const text = "Banned at accounts.mountain-club.example";
    for (const badge of await screen.findAllByText(text)) {
      expect(badge).toHaveClass("truncate");
      expect(screen.getAllByTitle(text)).toContain(badge.parentElement);
    }
    await userEvent.click(screen.getAllByRole("button", { name: "Ana" })[0]);
    const details = await screen.findByRole("dialog", { name: "Ana" });
    for (const whole of [text, "At accounts.mountain-club.example", "Reason: Spam"]) expect(within(details).getByText(whole)).not.toHaveClass("truncate");
  });

  it("shows this app's ban apart, and says lifting it leaves kipitid's", async () => {
    const calls = show(both);
    expect(await screen.findByText("Banned at kipitid")).toBeInTheDocument();
    expect(screen.getByText("Reason: Spam")).toBeInTheDocument();
    await act("Lift the ban");
    expect(await screen.findByRole("dialog", { name: "Lift Ana's ban?" })).toHaveTextContent("Only the ban from kipitfit goes: they stay banned at kipitid, where that ban is lifted.");
    await userEvent.click(screen.getByRole("button", { name: "Lift the ban" }));
    expect(await screen.findByText("Ana is no longer banned from kipitfit, but still is at kipitid.")).toBeInTheDocument();
    expect(calls).toContainEqual({ method: "DELETE", url: "/api/admin/users/ana/ban", body: undefined });
  });
});

describe("Members, someone with no way in yet", () => {
  const eve: Account = { ...ana, id: "eve", email: "", name: "Eve", pending: true };

  it("is pending, with a link to hand out even on a server sending email", async () => {
    mockApi({
      "GET /api/admin/invites": { json: [] }, "GET /api/admin/users": { json: [me, { ...ana, pending: true }, eve] },
      "POST /api/admin/users/eve/password-link": { json: { link: "https://app.example/reset-password#token=t", emailSent: false } },
    });
    renderAccounts(<Members />);
    expect(await screen.findAllByText("Pending")).toHaveLength(2);
    expect(screen.getByText("No email yet")).toBeInTheDocument();
    await userEvent.click(screen.getAllByRole("button", { name: "Actions for Eve" })[0]);
    expect((await screen.findAllByRole("menuitem")).map((i) => i.textContent)).toEqual(["Password link", "Ban", "Delete account"]);
    await userEvent.click(screen.getByRole("menuitem", { name: "Password link" }));
    await userEvent.click(await screen.findByRole("button", { name: "Make the link" }));
    expect(await screen.findByText("https://app.example/reset-password#token=t")).toBeInTheDocument();
  });
});
